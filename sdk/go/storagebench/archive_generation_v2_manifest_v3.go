package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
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
