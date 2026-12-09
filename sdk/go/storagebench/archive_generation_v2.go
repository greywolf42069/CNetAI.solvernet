package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

var (
	ErrArchiveGenerationV2 = errors.New("invalid shared archive generation v2")
	ErrArchiveGenerationV2Conflict = errors.New("shared archive generation v2 parent changed")
)

const (
	archiveV2ManifestSize = 112
	archiveV2HeadSize = 104
)

type ArchiveGenerationV2Head struct {
	Generation [32]byte
	ManifestHash [32]byte
}

type ArchiveGenerationV2Manifest struct {
	Previous [32]byte
	ReferencesHash [32]byte
	ReferencesSize uint64
}

type ArchiveGenerationV2Snapshot struct {
	Generation [32]byte
	Previous [32]byte
	Locations map[ChunkID]ArchivePackLocation
	References []byte
}

// EncodeArchiveGenerationV2Manifest returns a fixed-width, checksummed
// manifest. The generation ID is derived from the previous generation and the
// exact canonical pack-reference bytes, not from filesystem metadata.
func EncodeArchiveGenerationV2Manifest(m ArchiveGenerationV2Manifest) ([]byte, [32]byte, error) {
	var zero [32]byte
	if m.ReferencesSize == 0 { return nil, zero, ErrArchiveGenerationV2 }
	data := make([]byte, archiveV2ManifestSize)
	copy(data[:4], []byte("SLGM"))
	data[4] = 2
	copy(data[8:40], m.Previous[:])
	copy(data[40:72], m.ReferencesHash[:])
	binary.BigEndian.PutUint64(data[72:80], m.ReferencesSize)
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-GENERATION-MANIFEST/V2\x00"), data[:80]...))
	copy(data[80:112], sum[:])
	generation := archiveV2GenerationID(m.Previous, m.ReferencesHash, m.ReferencesSize)
	return data, generation, nil
}

func DecodeArchiveGenerationV2Manifest(data []byte) (ArchiveGenerationV2Manifest, [32]byte, error) {
	var m ArchiveGenerationV2Manifest
	var zero [32]byte
	if len(data) != archiveV2ManifestSize || !bytes.Equal(data[:4], []byte("SLGM")) || data[4] != 2 ||
		data[5] != 0 || data[6] != 0 || data[7] != 0 { return m, zero, ErrArchiveGenerationV2 }
	copy(m.Previous[:], data[8:40])
	copy(m.ReferencesHash[:], data[40:72])
	m.ReferencesSize = binary.BigEndian.Uint64(data[72:80])
	if m.ReferencesSize == 0 { return m, zero, ErrArchiveGenerationV2 }
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-GENERATION-MANIFEST/V2\x00"), data[:80]...))
	if !bytes.Equal(data[80:], sum[:]) { return m, zero, ErrArchiveGenerationV2 }
	return m, archiveV2GenerationID(m.Previous, m.ReferencesHash, m.ReferencesSize), nil
}

func EncodeArchiveGenerationV2Head(head ArchiveGenerationV2Head) ([]byte, error) {
	if head.Generation == ([32]byte{}) || head.ManifestHash == ([32]byte{}) { return nil, ErrArchiveGenerationV2 }
	data := make([]byte, archiveV2HeadSize)
	copy(data[:4], []byte("SLHD"))
	data[4] = 2
	copy(data[8:40], head.Generation[:])
	copy(data[40:72], head.ManifestHash[:])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-HEAD/V2\x00"), data[:72]...))
	copy(data[72:104], sum[:])
	return data, nil
}

func DecodeArchiveGenerationV2Head(data []byte) (ArchiveGenerationV2Head, error) {
	var head ArchiveGenerationV2Head
	if len(data) != archiveV2HeadSize || !bytes.Equal(data[:4], []byte("SLHD")) || data[4] != 2 ||
		data[5] != 0 || data[6] != 0 || data[7] != 0 { return head, ErrArchiveGenerationV2 }
	copy(head.Generation[:], data[8:40])
	copy(head.ManifestHash[:], data[40:72])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-HEAD/V2\x00"), data[:72]...))
	if !bytes.Equal(data[72:], sum[:]) || head.Generation == ([32]byte{}) || head.ManifestHash == ([32]byte{}) {
		return ArchiveGenerationV2Head{}, ErrArchiveGenerationV2
	}
	return head, nil
}

func archiveV2GenerationID(previous, refsHash [32]byte, refsSize uint64) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/ARCHIVE-GENERATION/V2\x00"))
	_, _ = h.Write(previous[:])
	_, _ = h.Write(refsHash[:])
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], refsSize)
	_, _ = h.Write(size[:])
	var id [32]byte
	copy(id[:], h.Sum(nil))
	return id
}

// PublishArchivePackV2Generation publishes one immutable generation after its
// pack is durable. expectedParent is the V2 HEAD observed when the caller built
// the predecessor map (empty for the first generation); a mismatch rejects a
// stale writer rather than publishing references against the wrong parent.
// PublishArchivePackV2Generation publishes a new V2 generation using the
// authoritative V2I index in an SLGM v3 manifest and one ARCHIVE_HEAD_V2 commit.
func PublishArchivePackV2Generation(baseDir, expectedParent string, archive ArchivePackV2) (string, error) {
	return PublishArchivePackV2GenerationV3(baseDir, expectedParent, archive)
}

// PublishArchivePackV2GenerationLegacy writes the historical flat-reference
// SLGM v2 format. It exists for legacy fixture construction and compatibility
// tooling only; new archive generations must use PublishArchivePackV2Generation.
func PublishArchivePackV2GenerationLegacy(baseDir, expectedParent string, archive ArchivePackV2) (string, error) {
	return publishArchivePackV2GenerationWithHook(baseDir, expectedParent, archive, nil)
}

func publishArchivePackV2GenerationWithHook(baseDir, expectedParent string, archive ArchivePackV2, hook func(string) error) (string, error) {
	refs, err := EncodeArchivePackV2Locations(archive.Locations)
	if err != nil { return "", err }
	if archive.ID == (ArchivePackID{}) && len(archive.NewPack) != 0 {
		return "", ErrArchiveGenerationV2
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil { return "", err }
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil { return "", err }
	defer unlock()
	current, err := readArchiveGenerationV2Head(baseDir)
	if err != nil && !os.IsNotExist(err) { return "", err }
	currentName := ""
	var parentSnapshot ArchiveGenerationV2Snapshot
	if err == nil {
		currentName = hex.EncodeToString(current.Generation[:])
		parentSnapshot, err = LoadArchiveGenerationV2Snapshot(baseDir)
		if err != nil { return "", err }
	}
	if currentName != expectedParent {
		// A retry after the HEAD rename may observe the generation that this
		// exact request already committed. Accept only the same predecessor and
		// byte-identical canonical reference table; otherwise reject as stale.
		expectedPrevious := [32]byte{}
		if expectedParent != "" {
			raw, decodeErr := hex.DecodeString(expectedParent)
			if decodeErr != nil || len(raw) != 32 {
				return "", ErrArchiveGenerationV2Conflict
			}
			copy(expectedPrevious[:], raw)
		}
		if err == nil && parentSnapshot.Previous == expectedPrevious && bytes.Equal(parentSnapshot.References, refs) {
			packIDs := make(map[ArchivePackID]struct{})
			for _, location := range parentSnapshot.Locations {
				packIDs[location.PackID] = struct{}{}
			}
			for packID := range packIDs {
				if _, verifyErr := ReadArchivePackV2File(baseDir, packID, parentSnapshot.Locations); verifyErr != nil {
					return "", verifyErr
				}
			}
			return currentName, nil
		}
		return "", ErrArchiveGenerationV2Conflict
	}
	var previous [32]byte
	if currentName != "" { previous = current.Generation }
	// Every inherited location must be an exact location in the immediate
	// predecessor. This enforces predecessor-only reuse and prevents a caller
	// from smuggling an untracked historical pack into the new generation.
	packIDs := make(map[ArchivePackID]struct{})
	for id, location := range archive.Locations {
		if location.PackID == archive.ID && archive.ID != (ArchivePackID{}) {
			// Newly introduced chunks must reside in this generation's new pack.
		} else {
			parentLocation, ok := parentSnapshot.Locations[id]
			if !ok || parentLocation != location { return "", ErrArchiveGenerationV2 }
		}
		packIDs[location.PackID] = struct{}{}
	}
	if archive.ID == (ArchivePackID{}) && len(archive.NewPack) != 0 { return "", ErrArchiveGenerationV2 }
	if archive.ID != (ArchivePackID{}) {
		packLocations := archivePackV2LocationsForPack(archive.ID, archive.Locations)
		if _, err := writeArchivePackV2FileLocked(baseDir, archive.ID, archive.NewPack, packLocations); err != nil {
			return "", err
		}
	}
	if err := runChunkArchiveHook(hook, "v2_pack_published"); err != nil {
		return "", err
	}
	// Validate every referenced pack while publication is serialized. A pack
	// must be durable and byte-valid before the generation can become visible.
	for packID := range packIDs {
		if _, err := ReadArchivePackV2File(baseDir, packID, archive.Locations); err != nil { return "", err }
	}
	refsHash := sha256.Sum256(refs)
	manifest, generation, err := EncodeArchiveGenerationV2Manifest(ArchiveGenerationV2Manifest{
		Previous:previous, ReferencesHash:refsHash, ReferencesSize:uint64(len(refs)),
	})
	if err != nil { return "", err }
	name := hex.EncodeToString(generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := os.MkdirAll(gensDir, 0o700); err != nil { return "", err }
	if info, err := os.Lstat(gensDir); err != nil || !info.IsDir() { return "", ErrArchiveGenerationV2 }
	stage, err := os.MkdirTemp(gensDir, ".stage-")
	if err != nil { return "", err }
	keep := false
	defer func() { if !keep { _ = os.RemoveAll(stage) } }()
	if err := writeSyncedFile(filepath.Join(stage, "pack-refs.bin"), refs); err != nil { return "", err }
	if err := writeSyncedFile(filepath.Join(stage, "manifest.bin"), manifest); err != nil { return "", err }
	if err := syncDirectory(stage); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_generation_synced"); err != nil { return "", err }
	final := filepath.Join(gensDir, name)
	if _, statErr := os.Lstat(final); statErr == nil {
		if err := validateArchiveV2Directory(final); err != nil { return "", err }
		existingManifest, err := readArchiveV2RegularFile(filepath.Join(final, "manifest.bin"))
		if err != nil { return "", err }
		existingRefs, err := readArchiveV2RegularFile(filepath.Join(final, "pack-refs.bin"))
		if err != nil { return "", err }
		if !bytes.Equal(existingManifest, manifest) || !bytes.Equal(existingRefs, refs) { return "", ErrArchiveGenerationV2 }
		if err := os.RemoveAll(stage); err != nil { return "", err }
		keep = true
	} else if !os.IsNotExist(statErr) { return "", statErr
	} else {
		if err := os.Rename(stage, final); err != nil { return "", err }
		keep = true
	}
	// Also sync when resuming an existing generation directory: it may have
	// survived a process crash after rename but before the original directory sync.
	if err := syncDirectory(gensDir); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_generation_published"); err != nil { return "", err }
	headBytes, err := EncodeArchiveGenerationV2Head(ArchiveGenerationV2Head{
		Generation:generation, ManifestHash:sha256.Sum256(manifest),
	})
	if err != nil { return "", err }
	tmp, err := os.CreateTemp(baseDir, ".ARCHIVE_HEAD_V2-")
	if err != nil { return "", err }
	tmpName := tmp.Name()
	published := false
	defer func() { if !published { _ = os.Remove(tmpName) } }()
	n, writeErr := tmp.Write(headBytes)
	if writeErr != nil { _ = tmp.Close(); return "", writeErr }
	if n != len(headBytes) { _ = tmp.Close(); return "", io.ErrShortWrite }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return "", err }
	if err := tmp.Close(); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_head_temp_synced"); err != nil { return "", err }
	if err := os.Rename(tmpName, filepath.Join(baseDir, "ARCHIVE_HEAD_V2")); err != nil { return "", err }
	published = true
	if err := syncDirectory(baseDir); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_head_published"); err != nil { return name, err }
	return name, nil
}

func readArchiveGenerationV2Head(baseDir string) (ArchiveGenerationV2Head, error) {
	var head ArchiveGenerationV2Head
	path := filepath.Join(baseDir, "ARCHIVE_HEAD_V2")
	file, err := openChunkArchiveRegularFile(path)
	if err != nil { return head, err }
	data, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil { return head, readErr }
	if closeErr != nil { return head, closeErr }
	return DecodeArchiveGenerationV2Head(data)
}

// LoadArchiveGenerationV2Snapshot validates HEAD, generation manifest, and
// the canonical reference table. It deliberately does not open or hash packs;
// readers must acquire the generation lease before opening referenced packs.
type archiveGenerationV2CompactSnapshot struct {
	Generation [32]byte
	Previous [32]byte
	Locations []ArchivePackV2LocationEntry
}

func loadArchiveGenerationV2SnapshotEntries(baseDir string) (archiveGenerationV2CompactSnapshot, error) {
	var snapshot archiveGenerationV2CompactSnapshot
	head, err := readArchiveGenerationV2Head(baseDir)
	if err != nil {
		return snapshot, err
	}
	name := hex.EncodeToString(head.Generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := validateArchiveV2Directory(gensDir); err != nil {
		return snapshot, err
	}
	dir := filepath.Join(gensDir, name)
	if err := validateArchiveV2Directory(dir); err != nil {
		return snapshot, err
	}
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil {
		return snapshot, err
	}
	if sha256.Sum256(manifestBytes) != head.ManifestHash {
		return snapshot, ErrArchiveGenerationV2
	}
	if len(manifestBytes) > 4 && manifestBytes[4] == 3 {
		v3, entries, err := loadArchiveGenerationV2V3Snapshot(baseDir, head.Generation, manifestBytes)
		if err != nil { return snapshot, err }
		return archiveGenerationV2CompactSnapshot{Generation: v3.Generation, Previous: v3.Previous, Locations: entries}, nil
	}
	manifest, generation, err := DecodeArchiveGenerationV2Manifest(manifestBytes)
	if err != nil || generation != head.Generation {
		return snapshot, ErrArchiveGenerationV2
	}
	refs, err := readArchiveV2RegularFile(filepath.Join(dir, "pack-refs.bin"))
	if err != nil {
		return snapshot, err
	}
	if uint64(len(refs)) != manifest.ReferencesSize || sha256.Sum256(refs) != manifest.ReferencesHash {
		return snapshot, ErrArchiveGenerationV2
	}
	locations, err := DecodeArchivePackV2LocationEntries(refs, uint32(len(refs)/archivePackV2LocationSize))
	if err != nil {
		return snapshot, err
	}
	return archiveGenerationV2CompactSnapshot{
		Generation: head.Generation,
		Previous: manifest.Previous,
		Locations: locations,
	}, nil
}

func LoadArchiveGenerationV2Snapshot(baseDir string) (ArchiveGenerationV2Snapshot, error) {
	var snapshot ArchiveGenerationV2Snapshot
	head, err := readArchiveGenerationV2Head(baseDir)
	if err != nil { return snapshot, err }
	name := hex.EncodeToString(head.Generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := validateArchiveV2Directory(gensDir); err != nil { return snapshot, err }
	dir := filepath.Join(gensDir, name)
	if err := validateArchiveV2Directory(dir); err != nil { return snapshot, err }
	manifestFile, err := openChunkArchiveRegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil { return snapshot, err }
	manifestBytes, readErr := io.ReadAll(manifestFile)
	closeErr := manifestFile.Close()
	if readErr != nil { return snapshot, readErr }
	if closeErr != nil { return snapshot, closeErr }
	if sha256.Sum256(manifestBytes) != head.ManifestHash { return snapshot, ErrArchiveGenerationV2 }
	if len(manifestBytes) > 4 && manifestBytes[4] == 3 {
		v3, _, err := loadArchiveGenerationV2V3Snapshot(baseDir, head.Generation, manifestBytes)
		if err != nil { return snapshot, err }
		return v3, nil
	}
	manifest, generation, err := DecodeArchiveGenerationV2Manifest(manifestBytes)
	if err != nil || generation != head.Generation { return snapshot, ErrArchiveGenerationV2 }
	refsFile, err := openChunkArchiveRegularFile(filepath.Join(dir, "pack-refs.bin"))
	if err != nil { return snapshot, err }
	refs, readErr := io.ReadAll(refsFile)
	closeErr = refsFile.Close()
	if readErr != nil { return snapshot, readErr }
	if closeErr != nil { return snapshot, closeErr }
	if uint64(len(refs)) != manifest.ReferencesSize || sha256.Sum256(refs) != manifest.ReferencesHash {
		return snapshot, ErrArchiveGenerationV2
	}
	locations, err := DecodeArchivePackV2Locations(refs, uint32(len(refs)/archivePackV2LocationSize))
	if err != nil { return snapshot, err }
	snapshot = ArchiveGenerationV2Snapshot{
		Generation:head.Generation, Previous:manifest.Previous,
		Locations:locations, References:refs,
	}
	return snapshot, nil
}

func readArchiveV2RegularFile(path string) ([]byte, error) {
	file, err := openChunkArchiveRegularFile(path)
	if err != nil { return nil, err }
	data, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil { return nil, readErr }
	if closeErr != nil { return nil, closeErr }
	return data, nil
}
