package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

var ErrArchiveIndexV2IConflict = errors.New("V2I generation parent or archive head changed")

const (
	archiveIndexV2IDictionaryDirectory = "index-v2i-dictionaries"
	archiveIndexV2IGenerationDirectory = "index-v2i-generations"
	archiveIndexV2IHeadName = "ARCHIVE_INDEX_HEAD_V2I"
)

func archiveIndexV2IDictionaryPath(baseDir string, hash [32]byte) string {
	return filepath.Join(baseDir, archiveIndexV2IDictionaryDirectory, hex.EncodeToString(hash[:])+".dict")
}

func archiveIndexV2IGenerationPath(baseDir string, id [32]byte) string {
	return filepath.Join(baseDir, archiveIndexV2IGenerationDirectory, hex.EncodeToString(id[:]))
}

func readArchiveIndexV2IHead(baseDir string) (ArchiveIndexV2IGenerationHead, error) {
	data, err := readArchiveV2RegularFile(filepath.Join(baseDir, archiveIndexV2IHeadName))
	if err != nil {
		return ArchiveIndexV2IGenerationHead{}, err
	}
	return DecodeArchiveIndexV2IGenerationHead(data)
}

func writeArchiveIndexV2IImmutableObject(baseDir, directory, name string, data []byte) (string, error) {
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", err
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return writeArchiveIndexV2IImmutableObjectLocked(baseDir, directory, name, data)
}

func writeArchiveIndexV2IImmutableObjectLocked(baseDir, directory, name string, data []byte) (string, error) {
	dir := filepath.Join(baseDir, directory)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := validateArchiveV2Directory(dir); err != nil {
		return "", err
	}
	if err := syncDirectory(baseDir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if _, err := os.Lstat(path); err == nil {
		existing, readErr := readArchiveV2RegularFile(path)
		if readErr != nil {
			return "", readErr
		}
		if !bytes.Equal(existing, data) {
			return "", ErrArchiveIndexV2IPageCollision
		}
		if err := syncDirectory(dir); err != nil {
			return "", err
		}
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}
	stage, err := os.CreateTemp(dir, ".stage-object-")
	if err != nil {
		return "", err
	}
	stageName := stage.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(stageName)
		}
	}()
	n, err := stage.Write(data)
	if err != nil {
		_ = stage.Close()
		return "", err
	}
	if n != len(data) {
		_ = stage.Close()
		return "", io.ErrShortWrite
	}
	if err := stage.Sync(); err != nil {
		_ = stage.Close()
		return "", err
	}
	if err := stage.Close(); err != nil {
		return "", err
	}
	if err := os.Link(stageName, path); err != nil {
		if !os.IsExist(err) {
			return "", err
		}
		existing, readErr := readArchiveV2RegularFile(path)
		if readErr != nil || !bytes.Equal(existing, data) {
			if readErr != nil {
				return "", readErr
			}
			return "", ErrArchiveIndexV2IPageCollision
		}
	}
	if err := os.Remove(stageName); err != nil {
		return "", err
	}
	published = true
	if err := syncDirectory(dir); err != nil {
		return "", err
	}
	return path, nil
}

// PublishArchiveIndexV2IGeneration publishes V2I metadata for the already
// committed current V2 archive generation. Pages and the dictionary are made
// durable first; the immutable manifest directory is then published; finally
// the separate V2I HEAD is atomically replaced. A crash between V2 and V2I
// publication leaves a detectable generation mismatch, never a false match.
func PublishArchiveIndexV2IGeneration(baseDir, expectedParent string, archiveGeneration [32]byte, tree ArchiveIndexV2ITree, dictionary ArchiveIndexV2IPackDictionary) (string, error) {
	return publishArchiveIndexV2IGenerationWithHook(baseDir, expectedParent, archiveGeneration, tree, dictionary, nil)
}

func publishArchiveIndexV2IGenerationWithHook(baseDir, expectedParent string, archiveGeneration [32]byte, tree ArchiveIndexV2ITree, dictionary ArchiveIndexV2IPackDictionary, hook func(string) error) (string, error) {
	if uint64(len(dictionary.PackIDs)) > uint64(^uint32(0)) {
		return "", ErrArchiveIndexV2IGeneration
	}
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil {
		return "", err
	}
	dictionaryHash := sha256.Sum256(dictionaryBytes)
	if err := ValidateArchiveIndexV2ITree(tree, uint32(len(dictionary.PackIDs))); err != nil {
		return "", err
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", err
	}
	// Hold the publication lock across page/dictionary staging and V2I HEAD
	// publication so concurrent GC cannot collect not-yet-reachable objects.
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	archiveSnapshot, err := LoadArchiveGenerationV2Snapshot(baseDir)
	if err != nil {
		return "", err
	}
	if archiveSnapshot.Generation != archiveGeneration {
		return "", ErrArchiveIndexV2IConflict
	}
	currentName := ""
	var previous [32]byte
	currentHead, err := readArchiveIndexV2IHead(baseDir)
	if err == nil {
		currentName = hex.EncodeToString(currentHead.Generation[:])
		currentGenerationPath := archiveIndexV2IGenerationPath(baseDir, currentHead.Generation)
		if dirErr := validateArchiveV2Directory(currentGenerationPath); dirErr != nil {
			return "", dirErr
		}
		currentManifestPath := filepath.Join(currentGenerationPath, "manifest.bin")
		currentManifestBytes, readErr := readArchiveV2RegularFile(currentManifestPath)
		if readErr != nil {
			return "", readErr
		}
		currentManifest, currentID, decodeErr := DecodeArchiveIndexV2IGenerationManifest(currentManifestBytes)
		if decodeErr != nil || currentID != currentHead.Generation || sha256.Sum256(currentManifestBytes) != currentHead.ManifestHash {
			return "", ErrArchiveIndexV2IGeneration
		}
		previous = currentID
		if currentName != expectedParent {
			if currentManifest.ArchiveGeneration == archiveGeneration &&
				currentManifest.Root == tree.Root &&
				currentManifest.DictionaryHash == dictionaryHash &&
				currentManifest.DictionarySize == uint64(len(dictionaryBytes)) &&
				currentManifest.EntryCount == tree.EntryCount &&
				currentManifest.PageCount == uint64(len(tree.Pages)) &&
				currentManifest.Depth == tree.Depth {
				if _, _, _, _, verifyErr := loadArchiveIndexV2IGeneration(baseDir, currentName); verifyErr != nil {
					return "", verifyErr
				}
				return currentName, nil
			}
			return "", ErrArchiveIndexV2IConflict
		}
		if currentManifest.ArchiveGeneration != archiveSnapshot.Previous {
			return "", ErrArchiveIndexV2IConflict
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if currentName != expectedParent {
		return "", ErrArchiveIndexV2IConflict
	}
	// Only stage immutable pages and dictionary after both V2 and V2I parent
	// checks pass. The publication lock prevents GC from racing this staging.
	if err := persistArchiveIndexV2ITreeLocked(baseDir, tree); err != nil {
		return "", err
	}
	if err := runChunkArchiveHook(hook, "v2i_pages_persisted"); err != nil {
		return "", err
	}
	if _, err := writeArchiveIndexV2IImmutableObjectLocked(baseDir, archiveIndexV2IDictionaryDirectory, hex.EncodeToString(dictionaryHash[:])+".dict", dictionaryBytes); err != nil {
		return "", err
	}
	if err := runChunkArchiveHook(hook, "v2i_dictionary_persisted"); err != nil {
		return "", err
	}

	manifest, generation, err := EncodeArchiveIndexV2IGenerationManifest(ArchiveIndexV2IGenerationManifest{
		Previous: previous,
		ArchiveGeneration: archiveGeneration,
		Root: tree.Root,
		DictionaryHash: dictionaryHash,
		DictionarySize: uint64(len(dictionaryBytes)),
		EntryCount: tree.EntryCount,
		PageCount: uint64(len(tree.Pages)),
		Depth: tree.Depth,
	})
	if err != nil {
		return "", err
	}
	gensDir := filepath.Join(baseDir, archiveIndexV2IGenerationDirectory)
	if err := os.MkdirAll(gensDir, 0o700); err != nil {
		return "", err
	}
	if err := validateArchiveV2Directory(gensDir); err != nil {
		return "", err
	}
	if err := syncDirectory(baseDir); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(gensDir, ".stage-generation-")
	if err != nil {
		return "", err
	}
	stageName := stage
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(stageName)
		}
	}()
	if err := writeSyncedFile(filepath.Join(stage, "manifest.bin"), manifest); err != nil {
		return "", err
	}
	if err := syncDirectory(stage); err != nil {
		return "", err
	}
	final := archiveIndexV2IGenerationPath(baseDir, generation)
	if _, statErr := os.Lstat(final); statErr == nil {
		if dirErr := validateArchiveV2Directory(final); dirErr != nil {
			return "", dirErr
		}
		existing, readErr := readArchiveV2RegularFile(filepath.Join(final, "manifest.bin"))
		if readErr != nil || !bytes.Equal(existing, manifest) {
			if readErr != nil {
				return "", readErr
			}
			return "", ErrArchiveIndexV2IGeneration
		}
		if err := os.RemoveAll(stage); err != nil {
			return "", err
		}
		keep = true
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	} else {
		if err := os.Rename(stage, final); err != nil {
			return "", err
		}
		keep = true
	}
	if err := syncDirectory(gensDir); err != nil {
		return "", err
	}
	if err := runChunkArchiveHook(hook, "v2i_generation_published"); err != nil {
		return "", err
	}
	headBytes, err := EncodeArchiveIndexV2IGenerationHead(ArchiveIndexV2IGenerationHead{
		Generation: generation,
		ManifestHash: sha256.Sum256(manifest),
	})
	if err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(baseDir, ".ARCHIVE_INDEX_HEAD_V2I-")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(tmpName)
		}
	}()
	n, err := tmp.Write(headBytes)
	if err != nil {
		_ = tmp.Close()
		return "", err
	}
	if n != len(headBytes) {
		_ = tmp.Close()
		return "", errors.New("short V2I HEAD write")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := runChunkArchiveHook(hook, "v2i_head_temp_synced"); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, filepath.Join(baseDir, archiveIndexV2IHeadName)); err != nil {
		return "", err
	}
	published = true
	if err := syncDirectory(baseDir); err != nil {
		return hex.EncodeToString(generation[:]), err
	}
	name := hex.EncodeToString(generation[:])
	if err := runChunkArchiveHook(hook, "v2i_head_published"); err != nil {
		return name, err
	}
	return name, nil
}

func loadArchiveIndexV2ITreeFromDisk(baseDir string, manifest ArchiveIndexV2IGenerationManifest) (ArchiveIndexV2ITree, error) {
	tree := ArchiveIndexV2ITree{
		Root: manifest.Root,
		EntryCount: manifest.EntryCount,
		Depth: manifest.Depth,
		Pages: make(map[ArchiveIndexV2IPageID][]byte),
	}
	visiting := make(map[ArchiveIndexV2IPageID]bool)
	var walk func(ArchiveIndexV2IPageID) error
	walk = func(id ArchiveIndexV2IPageID) error {
		if visiting[id] {
			return ErrArchiveIndexV2ITree
		}
		if _, exists := tree.Pages[id]; exists {
			return ErrArchiveIndexV2ITree
		}
		if uint64(len(tree.Pages)) >= manifest.PageCount {
			return ErrArchiveIndexV2ITree
		}
		visiting[id] = true
		encoded, page, err := ReadArchiveIndexV2IPage(baseDir, id)
		if err != nil {
			return err
		}
		tree.Pages[id] = encoded
		if page.Level == 0 {
			tree.LeafPageCount++
		} else {
			tree.InternalPageCount++
			for _, child := range page.Children {
				if err := walk(child.PageID); err != nil {
					return err
				}
			}
		}
		delete(visiting, id)
		return nil
	}
	if manifest.Root != (ArchiveIndexV2IPageID{}) {
		if err := walk(manifest.Root); err != nil {
			return ArchiveIndexV2ITree{}, err
		}
	}
	if uint64(len(tree.Pages)) != manifest.PageCount {
		return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
	}
	return tree, nil
}
