package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

var (
	ErrArchiveIndexV2IGeneration = errors.New("invalid V2I generation metadata")
	ErrArchiveIndexV2IGenerationChecksum = errors.New("V2I generation metadata checksum mismatch")
)

const (
	archiveIndexV2IManifestSize = 192
	archiveIndexV2IHeadSize = 104
)

type ArchiveIndexV2IGenerationManifest struct {
	Previous [32]byte
	ArchiveGeneration [32]byte
	Root ArchiveIndexV2IPageID
	DictionaryHash [32]byte
	DictionarySize uint64
	EntryCount uint64
	PageCount uint64
	Depth uint8
}

type ArchiveIndexV2IGenerationHead struct {
	Generation [32]byte
	ManifestHash [32]byte
}

// EncodeArchiveIndexV2IGenerationManifest produces a canonical fixed-width
// commitment to the V2 archive generation, V2I root, append-only dictionary,
// and tree dimensions. The returned generation ID is content-derived.
func EncodeArchiveIndexV2IGenerationManifest(m ArchiveIndexV2IGenerationManifest) ([]byte, [32]byte, error) {
	var zero [32]byte
	if m.ArchiveGeneration == zero || m.DictionaryHash == zero || m.DictionarySize < 48 {
		return nil, zero, ErrArchiveIndexV2IGeneration
	}
	if m.Root == (ArchiveIndexV2IPageID{}) {
		if m.EntryCount != 0 || m.PageCount != 0 || m.Depth != 0 {
			return nil, zero, ErrArchiveIndexV2IGeneration
		}
	} else if m.EntryCount == 0 || m.PageCount == 0 || m.Depth == 0 {
		return nil, zero, ErrArchiveIndexV2IGeneration
	}
	data := make([]byte, archiveIndexV2IManifestSize)
	copy(data[:4], "SLIM")
	data[4] = 1
	data[5] = m.Depth
	binary.BigEndian.PutUint64(data[8:16], m.DictionarySize)
	binary.BigEndian.PutUint64(data[16:24], m.EntryCount)
	binary.BigEndian.PutUint64(data[24:32], m.PageCount)
	copy(data[32:64], m.Previous[:])
	copy(data[64:96], m.ArchiveGeneration[:])
	copy(data[96:128], m.Root[:])
	copy(data[128:160], m.DictionaryHash[:])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-GENERATION-MANIFEST/V2I\x00"), data[:160]...))
	copy(data[160:192], sum[:])
	id := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-GENERATION/V2I\x00"), data...))
	return data, id, nil
}

func DecodeArchiveIndexV2IGenerationManifest(data []byte) (ArchiveIndexV2IGenerationManifest, [32]byte, error) {
	var m ArchiveIndexV2IGenerationManifest
	var zero [32]byte
	if len(data) != archiveIndexV2IManifestSize || !bytes.Equal(data[:4], []byte("SLIM")) ||
		data[4] != 1 || data[6] != 0 || data[7] != 0 {
		return m, zero, ErrArchiveIndexV2IGeneration
	}
	m.Depth = data[5]
	m.DictionarySize = binary.BigEndian.Uint64(data[8:16])
	m.EntryCount = binary.BigEndian.Uint64(data[16:24])
	m.PageCount = binary.BigEndian.Uint64(data[24:32])
	copy(m.Previous[:], data[32:64])
	copy(m.ArchiveGeneration[:], data[64:96])
	copy(m.Root[:], data[96:128])
	copy(m.DictionaryHash[:], data[128:160])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-GENERATION-MANIFEST/V2I\x00"), data[:160]...))
	if !bytes.Equal(data[160:], sum[:]) {
		return ArchiveIndexV2IGenerationManifest{}, zero, ErrArchiveIndexV2IGenerationChecksum
	}
	encoded, id, err := EncodeArchiveIndexV2IGenerationManifest(m)
	if err != nil || !bytes.Equal(encoded, data) {
		return ArchiveIndexV2IGenerationManifest{}, zero, ErrArchiveIndexV2IGeneration
	}
	return m, id, nil
}

func EncodeArchiveIndexV2IGenerationHead(head ArchiveIndexV2IGenerationHead) ([]byte, error) {
	if head.Generation == ([32]byte{}) || head.ManifestHash == ([32]byte{}) {
		return nil, ErrArchiveIndexV2IGeneration
	}
	data := make([]byte, archiveIndexV2IHeadSize)
	copy(data[:4], "SLIH")
	data[4] = 1
	copy(data[8:40], head.Generation[:])
	copy(data[40:72], head.ManifestHash[:])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-HEAD/V2I\x00"), data[:72]...))
	copy(data[72:104], sum[:])
	return data, nil
}

func DecodeArchiveIndexV2IGenerationHead(data []byte) (ArchiveIndexV2IGenerationHead, error) {
	var head ArchiveIndexV2IGenerationHead
	if len(data) != archiveIndexV2IHeadSize || !bytes.Equal(data[:4], []byte("SLIH")) ||
		data[4] != 1 || data[5] != 0 || data[6] != 0 || data[7] != 0 {
		return head, ErrArchiveIndexV2IGeneration
	}
	copy(head.Generation[:], data[8:40])
	copy(head.ManifestHash[:], data[40:72])
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-HEAD/V2I\x00"), data[:72]...))
	if !bytes.Equal(data[72:], sum[:]) {
		return ArchiveIndexV2IGenerationHead{}, ErrArchiveIndexV2IGenerationChecksum
	}
	if head.Generation == ([32]byte{}) || head.ManifestHash == ([32]byte{}) {
		return ArchiveIndexV2IGenerationHead{}, ErrArchiveIndexV2IGeneration
	}
	return head, nil
}
