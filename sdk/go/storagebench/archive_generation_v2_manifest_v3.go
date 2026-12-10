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
	"sort"
)

var ErrArchiveGenerationV2ManifestV3 = errors.New("invalid V2 manifest v3")

const archiveV2ManifestV3Size = 160

// ArchiveGenerationV2ManifestV3 makes the V2I root and dictionary authoritative.
// Version 2 manifests remain decoded by DecodeArchiveGenerationV2Manifest.
type ArchiveGenerationV2ManifestV3 struct {
	Previous [32]byte
	Root ArchiveIndexV2IPageID
	DictionaryHash [32]byte
	DictionarySize uint64
	EntryCount uint64
	PageCount uint64
	Depth uint8
}

// EncodeArchiveGenerationV2ManifestV3 encodes the V2 v3 manifest. The generation
// ID commits the exact canonical manifest bytes and therefore the V2I root,
// dictionary, dimensions, and predecessor in one identity.
func EncodeArchiveGenerationV2ManifestV3(m ArchiveGenerationV2ManifestV3) ([]byte, [32]byte, error) {
	var zero [32]byte
	if m.DictionaryHash == zero || m.DictionarySize < 48 {
		return nil, zero, ErrArchiveGenerationV2ManifestV3
	}
	if m.Root == (ArchiveIndexV2IPageID{}) {
		if m.EntryCount != 0 || m.PageCount != 0 || m.Depth != 0 {
			return nil, zero, ErrArchiveGenerationV2ManifestV3
		}
	} else if m.EntryCount == 0 || m.PageCount == 0 || m.Depth == 0 {
		return nil, zero, ErrArchiveGenerationV2ManifestV3
	}
	data := make([]byte, archiveV2ManifestV3Size)
	copy(data[:4], "SLGM")
	data[4] = 3
	data[5] = m.Depth
	binary.BigEndian.PutUint64(data[8:16], m.DictionarySize)
	binary.BigEndian.PutUint64(data[16:24], m.EntryCount)
	binary.BigEndian.PutUint64(data[24:32], m.PageCount)
	copy(data[32:64], m.Previous[:])
	copy(data[64:96], m.Root[:])
	copy(data[96:128], m.DictionaryHash[:])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-GENERATION-MANIFEST/V2/V3\x00"), data[:128]...))
	copy(data[128:160], sum[:])
	id := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-GENERATION/V2/V3\x00"), data...))
	return data, id, nil
}

func DecodeArchiveGenerationV2ManifestV3(data []byte) (ArchiveGenerationV2ManifestV3, [32]byte, error) {
	var m ArchiveGenerationV2ManifestV3
	var zero [32]byte
	if len(data) != archiveV2ManifestV3Size || !bytes.Equal(data[:4], []byte("SLGM")) ||
		data[4] != 3 || data[6] != 0 || data[7] != 0 {
		return m, zero, ErrArchiveGenerationV2ManifestV3
	}
	m.Depth = data[5]
	m.DictionarySize = binary.BigEndian.Uint64(data[8:16])
	m.EntryCount = binary.BigEndian.Uint64(data[16:24])
	m.PageCount = binary.BigEndian.Uint64(data[24:32])
	copy(m.Previous[:], data[32:64])
	copy(m.Root[:], data[64:96])
	copy(m.DictionaryHash[:], data[96:128])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-GENERATION-MANIFEST/V2/V3\x00"), data[:128]...))
	if !bytes.Equal(data[128:], sum[:]) {
		return ArchiveGenerationV2ManifestV3{}, zero, ErrArchiveGenerationV2ManifestV3
	}
	encoded, id, err := EncodeArchiveGenerationV2ManifestV3(m)
	if err != nil || !bytes.Equal(encoded, data) {
		return ArchiveGenerationV2ManifestV3{}, zero, ErrArchiveGenerationV2ManifestV3
	}
	return m, id, nil
}


// loadArchiveGenerationV2V3Snapshot decodes the authoritative V2I metadata
// committed by a v3 V2 manifest. It never consults the transitional V2I HEAD.
func loadArchiveGenerationV2V3Snapshot(baseDir string, expected [32]byte, manifestBytes []byte) (ArchiveGenerationV2Snapshot, []ArchivePackV2LocationEntry, error) {
	var snapshot ArchiveGenerationV2Snapshot
	manifest, generation, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
	if err != nil || generation != expected {
		return snapshot, nil, ErrArchiveGenerationV2ManifestV3
	}
	dictionaryBytes, err := readArchiveV2RegularFile(archiveIndexV2IDictionaryPath(baseDir, manifest.DictionaryHash))
	if err != nil {
		return snapshot, nil, err
	}
	if uint64(len(dictionaryBytes)) != manifest.DictionarySize || sha256.Sum256(dictionaryBytes) != manifest.DictionaryHash {
		return snapshot, nil, ErrArchiveGenerationV2ManifestV3
	}
	if len(dictionaryBytes) < 48 || (len(dictionaryBytes)-48)%32 != 0 {
		return snapshot, nil, ErrArchiveGenerationV2ManifestV3
	}
	dictionary, err := DecodeArchiveIndexV2IPackDictionary(dictionaryBytes, uint32((len(dictionaryBytes)-48)/32))
	if err != nil {
		return snapshot, nil, err
	}
	v2iManifest := ArchiveIndexV2IGenerationManifest{
		Root: manifest.Root, DictionaryHash: manifest.DictionaryHash,
		DictionarySize: manifest.DictionarySize, EntryCount: manifest.EntryCount,
		PageCount: manifest.PageCount, Depth: manifest.Depth,
	}
	entries := make([]ArchivePackV2LocationEntry, 0)
	_, _, err = validateArchiveIndexV2ITreeFromDisk(baseDir, v2iManifest, uint32(len(dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
		if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) {
			return ErrArchiveIndexV2I
		}
		entries = append(entries, ArchivePackV2LocationEntry{
			ID: leaf.ID,
			Location: ArchivePackLocation{
				PackID: dictionary.PackIDs[leaf.PackIndex], Offset: leaf.Offset,
				StoredLength: leaf.StoredLength, PlainLength: leaf.PlainLength,
			},
		})
		return nil
	})
	if err != nil || uint64(len(entries)) != manifest.EntryCount {
		if err != nil { return snapshot, nil, err }
		return snapshot, nil, ErrArchiveGenerationV2ManifestV3
	}
	locations := make(map[ChunkID]ArchivePackLocation, len(entries))
	for _, entry := range entries {
		if _, exists := locations[entry.ID]; exists {
			return snapshot, nil, ErrArchiveGenerationV2ManifestV3
		}
		locations[entry.ID] = entry.Location
	}
	snapshot = ArchiveGenerationV2Snapshot{
		Generation: generation, Previous: manifest.Previous, Locations: locations,
	}
	return snapshot, entries, nil
}


func loadArchiveGenerationV2ByNameForPublish(baseDir, name string) (ArchiveGenerationV2Snapshot, ArchiveIndexV2IPackDictionary, error) {
	var snapshot ArchiveGenerationV2Snapshot
	var dictionary ArchiveIndexV2IPackDictionary
	if len(name) != 64 {
		return snapshot, dictionary, ErrArchiveGenerationV2
	}
	raw, err := hex.DecodeString(name)
	if err != nil || len(raw) != 32 {
		return snapshot, dictionary, ErrArchiveGenerationV2
	}
	var expected [32]byte
	copy(expected[:], raw)
	dir := filepath.Join(baseDir, "generations", name)
	if err := validateArchiveV2Directory(dir); err != nil {
		return snapshot, dictionary, err
	}
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil {
		return snapshot, dictionary, err
	}
	if len(manifestBytes) > 4 && manifestBytes[4] == 3 {
		snapshot, _, err = loadArchiveGenerationV2V3Snapshot(baseDir, expected, manifestBytes)
		if err != nil { return snapshot, dictionary, err }
		manifest, _, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
		if err != nil { return snapshot, dictionary, err }
		dictionaryBytes, err := readArchiveV2RegularFile(archiveIndexV2IDictionaryPath(baseDir, manifest.DictionaryHash))
		if err != nil { return snapshot, dictionary, err }
		dictionary, err = DecodeArchiveIndexV2IPackDictionary(dictionaryBytes, uint32((len(dictionaryBytes)-48)/32))
		return snapshot, dictionary, err
	}
	manifest, generation, err := DecodeArchiveGenerationV2Manifest(manifestBytes)
	if err != nil || generation != expected {
		return snapshot, dictionary, ErrArchiveGenerationV2
	}
	refs, err := readArchiveV2RegularFile(filepath.Join(dir, "pack-refs.bin"))
	if err != nil { return snapshot, dictionary, err }
	if uint64(len(refs)) != manifest.ReferencesSize || sha256.Sum256(refs) != manifest.ReferencesHash {
		return snapshot, dictionary, ErrArchiveGenerationV2
	}
	locations, err := DecodeArchivePackV2Locations(refs, uint32(len(refs)/archivePackV2LocationSize))
	if err != nil { return snapshot, dictionary, err }
	snapshot = ArchiveGenerationV2Snapshot{Generation: expected, Previous: manifest.Previous, Locations: locations, References: refs}
	return snapshot, dictionary, nil
}

// loadArchiveIndexV2ITreeForV3Generation loads the actual persisted page graph
// for incremental updates. Legacy v2 manifests have no authoritative V2I root.
func loadArchiveIndexV2ITreeForV3Generation(baseDir, name string, dictionary ArchiveIndexV2IPackDictionary) (ArchiveIndexV2ITree, bool, error) {
	var empty ArchiveIndexV2ITree
	rawName, err := hex.DecodeString(name)
	if err != nil || len(rawName) != 32 { return empty, false, ErrArchiveGenerationV2 }
	var expected [32]byte
	copy(expected[:], rawName)
	dir := filepath.Join(baseDir, "generations", name)
	if err := validateArchiveV2Directory(dir); err != nil { return empty, false, err }
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil { return empty, false, err }
	if len(manifestBytes) <= 4 || manifestBytes[4] != 3 { return empty, false, nil }
	manifest, generation, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
	if err != nil || generation != expected { return empty, false, ErrArchiveGenerationV2ManifestV3 }
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil { return empty, false, err }
	if uint64(len(dictionaryBytes)) != manifest.DictionarySize || sha256.Sum256(dictionaryBytes) != manifest.DictionaryHash {
		return empty, false, ErrArchiveGenerationV2ManifestV3
	}
	indexManifest := ArchiveIndexV2IGenerationManifest{
		ArchiveGeneration:expected,
		Root:manifest.Root,
		DictionaryHash:manifest.DictionaryHash,
		DictionarySize:manifest.DictionarySize,
		EntryCount:manifest.EntryCount,
		PageCount:manifest.PageCount,
		Depth:manifest.Depth,
	}
	tree, err := loadArchiveIndexV2ITreeFromDisk(baseDir, indexManifest, uint32(len(dictionary.PackIDs)))
	if err != nil { return empty, false, err }
	tree.Pages = make(map[ArchiveIndexV2IPageID][]byte, len(tree.ReachablePageIDs))
	for id := range tree.ReachablePageIDs {
		raw := make([]byte, ArchiveIndexV2IPageSize)
		if err := readArchiveIndexV2IPageInto(baseDir, id, raw); err != nil { return empty, false, err }
		tree.Pages[id] = raw
	}
	tree.ReachablePageIDs = nil
	if err := ValidateArchiveIndexV2ITree(tree, uint32(len(dictionary.PackIDs))); err != nil {
		return empty, false, err
	}
	return tree, true, nil
}

// PublishArchivePackV2GenerationV3 commits payload and authoritative V2I metadata
// through one ARCHIVE_HEAD_V2 replacement. Legacy v2 generations remain valid
// parents; their first v3 child starts a fresh append-only pack dictionary.
func PublishArchivePackV2GenerationV3(baseDir, expectedParent string, archive ArchivePackV2) (string, error) {
	return publishArchivePackV2GenerationV3WithHook(baseDir, expectedParent, archive, nil)
}

func publishArchivePackV2GenerationV3WithHook(baseDir, expectedParent string, archive ArchivePackV2, hook func(string) error) (string, error) {
	if _, err := EncodeArchivePackV2Locations(archive.Locations); err != nil { return "", err }
	if archive.ID == (ArchivePackID{}) && len(archive.NewPack) != 0 { return "", ErrArchiveGenerationV2 }
	if err := os.MkdirAll(baseDir, 0o700); err != nil { return "", err }
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil { return "", err }
	defer unlock()

	var parentID [32]byte
	if expectedParent != "" {
		raw, decodeErr := hex.DecodeString(expectedParent)
		if decodeErr != nil || len(raw) != 32 { return "", ErrArchiveGenerationV2Conflict }
		copy(parentID[:], raw)
	}
	var parent ArchiveGenerationV2Snapshot
	var previousDictionary ArchiveIndexV2IPackDictionary
	if expectedParent != "" {
		parent, previousDictionary, err = loadArchiveGenerationV2ByNameForPublish(baseDir, expectedParent)
		if err != nil { return "", err }
	}
	currentHead, headErr := readArchiveGenerationV2Head(baseDir)
	currentName := ""
	if headErr == nil {
		currentName = hex.EncodeToString(currentHead.Generation[:])
	} else if !os.IsNotExist(headErr) {
		return "", headErr
	}
	// Reuse is restricted to exact locations in the immediate parent.
	packIDs := make(map[ArchivePackID]struct{})
	for id, location := range archive.Locations {
		if archive.ID != (ArchivePackID{}) && location.PackID == archive.ID {
			continue
		}
		if old, ok := parent.Locations[id]; !ok || old != location {
			return "", ErrArchiveGenerationV2
		}
		packIDs[location.PackID] = struct{}{}
	}
	if archive.ID != (ArchivePackID{}) {
		packLocations := archivePackV2LocationsForPack(archive.ID, archive.Locations)
		if len(packLocations) == 0 { return "", ErrArchiveGenerationV2 }
		if _, err := writeArchivePackV2FileLocked(baseDir, archive.ID, archive.NewPack, packLocations); err != nil {
			return "", err
		}
		packIDs[archive.ID] = struct{}{}
	} else if len(archive.NewPack) != 0 {
		return "", ErrArchiveGenerationV2
	}
	if err := runChunkArchiveHook(hook, "v2_v3_pack_published"); err != nil { return "", err }
	for packID := range packIDs {
		if _, err := ReadArchivePackV2File(baseDir, packID, archive.Locations); err != nil { return "", err }
	}

	records, dictionary, err := BuildArchiveIndexV2IRecords(archive.Locations, previousDictionary)
	if err != nil { return "", err }
	var tree ArchiveIndexV2ITree
	if expectedParent != "" {
		previousTree, hasV3Index, loadErr := loadArchiveIndexV2ITreeForV3Generation(baseDir, expectedParent, previousDictionary)
		if loadErr != nil { return "", loadErr }
		if hasV3Index {
			tree, err = UpdateArchiveIndexV2ITree(previousTree, records, uint32(len(dictionary.PackIDs)))
		} else {
			tree, err = BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
		}
	} else {
		tree, err = BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	}
	if err != nil { return "", err }
	if err := ValidateArchiveIndexV2ITree(tree, uint32(len(dictionary.PackIDs))); err != nil { return "", err }
	if err := persistArchiveIndexV2ITreeLocked(baseDir, tree); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_v3_pages_persisted"); err != nil { return "", err }
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil { return "", err }
	dictionaryHash := sha256.Sum256(dictionaryBytes)
	if _, err := writeArchiveIndexV2IImmutableObjectLocked(baseDir, archiveIndexV2IDictionaryDirectory, hex.EncodeToString(dictionaryHash[:])+".dict", dictionaryBytes); err != nil {
		return "", err
	}
	if err := runChunkArchiveHook(hook, "v2_v3_dictionary_persisted"); err != nil { return "", err }

	manifestBytes, generation, err := EncodeArchiveGenerationV2ManifestV3(ArchiveGenerationV2ManifestV3{
		Previous: parentID, Root: tree.Root, DictionaryHash: dictionaryHash,
		DictionarySize: uint64(len(dictionaryBytes)), EntryCount: tree.EntryCount,
		PageCount: uint64(len(tree.Pages)), Depth: tree.Depth,
	})
	if err != nil { return "", err }
	name := hex.EncodeToString(generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := os.MkdirAll(gensDir, 0o700); err != nil { return "", err }
	if err := validateArchiveV2Directory(gensDir); err != nil { return "", err }
	stage, err := os.MkdirTemp(gensDir, ".stage-v3-")
	if err != nil { return "", err }
	stageName := stage
	keep := false
	defer func() { if !keep { _ = os.RemoveAll(stageName) } }()
	if err := writeSyncedFile(filepath.Join(stage, "manifest.bin"), manifestBytes); err != nil { return "", err }
	if err := syncDirectory(stage); err != nil { return "", err }
	final := filepath.Join(gensDir, name)
	if _, statErr := os.Lstat(final); statErr == nil {
		existing, readErr := readArchiveV2RegularFile(filepath.Join(final, "manifest.bin"))
		if readErr != nil || !bytes.Equal(existing, manifestBytes) {
			if readErr != nil { return "", readErr }
			return "", ErrArchiveGenerationV2
		}
		if err := os.RemoveAll(stage); err != nil { return "", err }
		keep = true
	} else if !os.IsNotExist(statErr) { return "", statErr
	} else {
		if err := os.Rename(stage, final); err != nil { return "", err }
		keep = true
	}
	if err := syncDirectory(gensDir); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "v2_v3_generation_published"); err != nil { return "", err }

	// A retry after HEAD rename is accepted only when it names the exact same
	// content-derived generation. Any other intervening writer is stale.
	if currentName != expectedParent {
		if currentName == name {
			if currentHead.ManifestHash != sha256.Sum256(manifestBytes) { return "", ErrArchiveGenerationV2 }
			return name, nil
		}
		return "", ErrArchiveGenerationV2Conflict
	}
	headBytes, err := EncodeArchiveGenerationV2Head(ArchiveGenerationV2Head{Generation: generation, ManifestHash: sha256.Sum256(manifestBytes)})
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
	if err := runChunkArchiveHook(hook, "v2_v3_head_temp_synced"); err != nil { return "", err }
	if err := os.Rename(tmpName, filepath.Join(baseDir, "ARCHIVE_HEAD_V2")); err != nil { return "", err }
	published = true
	if err := syncDirectory(baseDir); err != nil { return name, err }
	if err := runChunkArchiveHook(hook, "v2_v3_head_published"); err != nil { return name, err }
	return name, nil
}


// loadArchiveGenerationV2V3CompactSnapshot validates the full V3 tree without
// materializing one location record per chunk. It retains only the dictionary
// and distinct referenced pack IDs needed to open the immutable payload files.
func loadArchiveGenerationV2V3CompactSnapshot(baseDir string, expected [32]byte, manifestBytes []byte) (archiveGenerationV2CompactSnapshot, error) {
	var snapshot archiveGenerationV2CompactSnapshot
	manifest, generation, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
	if err != nil || generation != expected {
		return snapshot, ErrArchiveGenerationV2ManifestV3
	}
	dictionaryBytes, err := readArchiveV2RegularFile(archiveIndexV2IDictionaryPath(baseDir, manifest.DictionaryHash))
	if err != nil { return snapshot, err }
	if uint64(len(dictionaryBytes)) != manifest.DictionarySize || sha256.Sum256(dictionaryBytes) != manifest.DictionaryHash ||
		len(dictionaryBytes) < 48 || (len(dictionaryBytes)-48)%32 != 0 {
		return snapshot, ErrArchiveGenerationV2ManifestV3
	}
	dictionary, err := DecodeArchiveIndexV2IPackDictionary(dictionaryBytes, uint32((len(dictionaryBytes)-48)/32))
	if err != nil { return snapshot, err }

	packSizes := make(map[ArchivePackID]uint64)
	lastEnds := make(map[ArchivePackID]uint64)
	usedPacks := make(map[ArchivePackID]struct{})
	v2iManifest := ArchiveIndexV2IGenerationManifest{
		Root: manifest.Root, DictionaryHash: manifest.DictionaryHash,
		DictionarySize: manifest.DictionarySize, EntryCount: manifest.EntryCount,
		PageCount: manifest.PageCount, Depth: manifest.Depth,
	}
	_, _, err = validateArchiveIndexV2ITreeFromDisk(baseDir, v2iManifest, uint32(len(dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
		if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) || leaf.StoredLength == 0 ||
			leaf.StoredLength != leaf.PlainLength || uint64(leaf.StoredLength) > ^uint64(0)-leaf.Offset {
			return ErrArchivePackV2
		}
		packID := dictionary.PackIDs[leaf.PackIndex]
		packSize, ok := packSizes[packID]
		if !ok {
			path := filepath.Join(baseDir, "packs", hex.EncodeToString(packID[:])+".dat")
			file, openErr := openChunkArchiveRegularFile(path)
			if openErr != nil { return openErr }
			info, statErr := file.Stat()
			closeErr := file.Close()
			if statErr != nil { return statErr }
			if closeErr != nil { return closeErr }
			if !info.Mode().IsRegular() { return ErrArchivePackV2 }
			packSize = uint64(info.Size())
			packSizes[packID] = packSize
		}
		if leaf.Offset < lastEnds[packID] || leaf.Offset > packSize ||
			uint64(leaf.StoredLength) > packSize-leaf.Offset {
			return ErrArchivePackV2
		}
		lastEnds[packID] = leaf.Offset + uint64(leaf.StoredLength)
		usedPacks[packID] = struct{}{}
		return nil
	})
	if err != nil { return snapshot, err }
	packIDs := make([]ArchivePackID, 0, len(usedPacks))
	for id := range usedPacks { packIDs = append(packIDs, id) }
	sort.Slice(packIDs, func(i, j int) bool { return bytes.Compare(packIDs[i][:], packIDs[j][:]) < 0 })
	snapshot = archiveGenerationV2CompactSnapshot{
		Generation: generation, Previous: manifest.Previous,
		V3Manifest: &manifest, Dictionary: dictionary, PackIDs: packIDs,
	}
	return snapshot, nil
}
