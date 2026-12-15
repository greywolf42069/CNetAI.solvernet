package storagebench

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// PublishArchivePackV2WithIndex is the supported combined publication path.
// V2 payload HEAD commits first; the matching V2I manifest and HEAD follow.
// A failure between those commits is recoverable by retrying with the same
// expected parents and archive input. Snapshot open remains fail-closed until
// both HEADs refer to the same V2 generation.
func PublishArchivePackV2WithIndex(baseDir, expectedV2Parent, expectedV2IParent string, archive ArchivePackV2) (string, string, error) {
	// expectedV2IParent is retained for source compatibility with the former
	// two-HEAD API. V3 lineage is anchored solely to the V2 generation parent.
	_ = expectedV2IParent
	name, err := PublishArchivePackV2GenerationV3(baseDir, expectedV2Parent, archive)
	if err != nil {
		return name, "", err
	}
	// Both return values are retained for source compatibility. V3 has one
	// generation identity and one ARCHIVE_HEAD_V2; there is no separate V2I HEAD.
	return name, name, nil
}

func publishArchivePackV2WithIndexHooks(baseDir, expectedV2Parent, expectedV2IParent string, archive ArchivePackV2, v2Hook, v2iHook func(string) error) (string, string, error) {
	refs, err := EncodeArchivePackV2Locations(archive.Locations)
	if err != nil {
		return "", "", err
	}
	var expectedPrevious [32]byte
	if expectedV2Parent != "" {
		raw, err := hex.DecodeString(expectedV2Parent)
		if err != nil || len(raw) != 32 {
			return "", "", ErrArchiveGenerationV2Conflict
		}
		copy(expectedPrevious[:], raw)
	}
	targetGeneration := archiveV2GenerationID(expectedPrevious, sha256.Sum256(refs), uint64(len(refs)))

	// Reject a stale V2I parent before allowing the V2 HEAD to advance. The
	// only mismatch accepted is an already committed exact target generation.
	currentV2IHead, headErr := readArchiveIndexV2IHead(baseDir)
	if headErr == nil {
		currentV2IName := hex.EncodeToString(currentV2IHead.Generation[:])
		if currentV2IName != expectedV2IParent {
			manifestPath := filepath.Join(archiveIndexV2IGenerationPath(baseDir, currentV2IHead.Generation), "manifest.bin")
			manifestBytes, readErr := readArchiveV2RegularFile(manifestPath)
			if readErr != nil || sha256.Sum256(manifestBytes) != currentV2IHead.ManifestHash {
				if readErr != nil {
					return "", "", readErr
				}
				return "", "", ErrArchiveIndexV2IGeneration
			}
			manifest, _, _, archiveSnapshot, verifyErr := loadArchiveIndexV2IGeneration(baseDir, currentV2IName)
			if verifyErr != nil {
				return "", "", verifyErr
			}
			if manifest.ArchiveGeneration != targetGeneration || archiveSnapshot.Generation != targetGeneration {
				return "", "", ErrArchiveIndexV2IConflict
			}
			v2Head, err := readArchiveGenerationV2Head(baseDir)
			if err != nil || v2Head.Generation != targetGeneration {
				return "", "", ErrArchiveIndexV2IConflict
			}
			return hex.EncodeToString(targetGeneration[:]), currentV2IName, nil
		} else {
			manifestPath := filepath.Join(archiveIndexV2IGenerationPath(baseDir, currentV2IHead.Generation), "manifest.bin")
			manifestBytes, readErr := readArchiveV2RegularFile(manifestPath)
			if readErr != nil || sha256.Sum256(manifestBytes) != currentV2IHead.ManifestHash {
				if readErr != nil {
					return "", "", readErr
				}
				return "", "", ErrArchiveIndexV2IGeneration
			}
			manifest, _, _, previousArchive, verifyErr := loadArchiveIndexV2IGeneration(baseDir, currentV2IName)
			if verifyErr != nil {
				return "", "", verifyErr
			}
			if manifest.ArchiveGeneration != expectedPrevious || previousArchive.Generation != expectedPrevious {
				return "", "", ErrArchiveIndexV2IConflict
			}
		}
	} else if os.IsNotExist(headErr) {
		if expectedV2IParent != "" {
			return "", "", ErrArchiveIndexV2IConflict
		}
	} else {
		return "", "", headErr
	}

	v2Name, err := publishArchivePackV2GenerationWithHook(baseDir, expectedV2Parent, archive, v2Hook)
	if err != nil {
		return v2Name, "", err
	}
	if v2Name != hex.EncodeToString(targetGeneration[:]) {
		return v2Name, "", ErrArchiveGenerationV2Conflict
	}
	v2Snapshot, err := LoadArchiveGenerationV2Snapshot(baseDir)
	if err != nil {
		return v2Name, "", err
	}
	if v2Snapshot.Generation != targetGeneration {
		return v2Name, "", ErrArchiveGenerationV2Conflict
	}

	previousDictionary := ArchiveIndexV2IPackDictionary{}
	if expectedV2IParent != "" {
		_, previousDictionary, _, _, err = loadArchiveIndexV2IGeneration(baseDir, expectedV2IParent)
		if err != nil {
			return v2Name, "", err
		}
	}
	records, dictionary, err := BuildArchiveIndexV2IRecords(v2Snapshot.Locations, previousDictionary)
	if err != nil {
		return v2Name, "", err
	}
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil {
		return v2Name, "", err
	}
	v2iName, err := publishArchiveIndexV2IGenerationWithHook(baseDir, expectedV2IParent, targetGeneration, tree, dictionary, v2iHook)
	return v2Name, v2iName, err
}
