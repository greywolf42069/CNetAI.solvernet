package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
)

var (
	ErrArchiveIndexV2I = errors.New("invalid V2I archive index data")
	ErrArchiveIndexV2IChecksum = errors.New("V2I archive index checksum mismatch")
)

const (
	archiveIndexV2IPageSize = 4096
	archiveIndexV2IHeaderSize = 16
	archiveIndexV2IChecksumSize = 32
	archiveIndexV2ILeafRecordSize = 52
	archiveIndexV2IInternalRecordSize = 64
	archiveIndexV2ILeafCapacity = (archiveIndexV2IPageSize-archiveIndexV2IHeaderSize-archiveIndexV2IChecksumSize)/archiveIndexV2ILeafRecordSize
	archiveIndexV2IInternalCapacity = (archiveIndexV2IPageSize-archiveIndexV2IHeaderSize-archiveIndexV2IChecksumSize)/archiveIndexV2IInternalRecordSize
)

type ArchiveIndexV2IPageID [32]byte

type ArchiveIndexV2ILeaf struct {
	ChunkID ChunkID
	PackIndex uint32
	Offset uint64
	StoredLength uint32
	PlainLength uint32
}

type ArchiveIndexV2IFence struct {
	FirstID ChunkID
	Child ArchiveIndexV2IPageID
}

type ArchiveIndexV2IPage struct {
	Level uint8
	Leaves []ArchiveIndexV2ILeaf
	Fences []ArchiveIndexV2IFence
}

// ArchiveIndexV2IDictionary is append-only within one generation lineage.
// Existing indices are never reassigned or reused.
type ArchiveIndexV2IDictionary struct {
	Packs []ArchivePackID
}

func (d ArchiveIndexV2IDictionary) ValidateAppendOf(previous ArchiveIndexV2IDictionary) error {
	if len(d.Packs) < len(previous.Packs) { return ErrArchiveIndexV2I }
	for i := range previous.Packs {
		if d.Packs[i] != previous.Packs[i] { return ErrArchiveIndexV2I }
	}
	seen := make(map[ArchivePackID]struct{}, len(d.Packs))
	for _, id := range d.Packs {
		if id == (ArchivePackID{}) { return ErrArchiveIndexV2I }
		if _, ok := seen[id]; ok { return ErrArchiveIndexV2I }
		seen[id] = struct{}{}
	}
	return nil
}

func (d ArchiveIndexV2IDictionary) Encode() ([]byte, error) {
	if uint64(len(d.Packs)) > math.MaxUint32 || uint64(len(d.Packs)) > (uint64(math.MaxInt)-48)/32 { return nil, ErrArchiveIndexV2I }
	seen := make(map[ArchivePackID]struct{}, len(d.Packs))
	out := make([]byte, 16+len(d.Packs)*32+32)
	copy(out[:4], "SLID")
	out[4] = 1
	binary.BigEndian.PutUint32(out[8:12], uint32(len(d.Packs)))
	for i, id := range d.Packs {
		if id == (ArchivePackID{}) { return nil, ErrArchiveIndexV2I }
		if _, ok := seen[id]; ok { return nil, ErrArchiveIndexV2I }
		seen[id] = struct{}{}
		copy(out[16+i*32:16+(i+1)*32], id[:])
	}
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-DICTIONARY/V2I\x00"), out[:len(out)-32]...))
	copy(out[len(out)-32:], sum[:])
	return out, nil
}

func DecodeArchiveIndexV2IDictionary(data []byte) (ArchiveIndexV2IDictionary, error) {
	if len(data) < 48 || !bytes.Equal(data[:4], []byte("SLID")) || data[4] != 1 || data[5] != 0 || data[6] != 0 || data[7] != 0 || binary.BigEndian.Uint32(data[12:16]) != 0 {
		return ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I
	}
	count := uint64(binary.BigEndian.Uint32(data[8:12]))
	if count > (uint64(math.MaxInt)-48)/32 || uint64(len(data)) != 16+count*32+32 { return ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-DICTIONARY/V2I\x00"), data[:len(data)-32]...))
	if !bytes.Equal(data[len(data)-32:], sum[:]) { return ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2IChecksum }
	d := ArchiveIndexV2IDictionary{Packs: make([]ArchivePackID, int(count))}
	seen := make(map[ArchivePackID]struct{}, len(d.Packs))
	for i := range d.Packs {
		copy(d.Packs[i][:], data[16+i*32:16+(i+1)*32])
		if d.Packs[i] == (ArchivePackID{}) { return ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		if _, ok := seen[d.Packs[i]]; ok { return ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		seen[d.Packs[i]] = struct{}{}
	}
	return d, nil
}

func EncodeArchiveIndexV2IPage(page ArchiveIndexV2IPage) ([]byte, ArchiveIndexV2IPageID, error) {
	var zero ArchiveIndexV2IPageID
	if page.Level == 0 {
		if len(page.Fences) != 0 || len(page.Leaves) == 0 || len(page.Leaves) > archiveIndexV2ILeafCapacity { return nil, zero, ErrArchiveIndexV2I }
	} else if len(page.Leaves) != 0 || len(page.Fences) == 0 || len(page.Fences) > archiveIndexV2IInternalCapacity {
		return nil, zero, ErrArchiveIndexV2I
	}
	out := make([]byte, archiveIndexV2IPageSize)
	copy(out[:4], "SLIP")
	out[4], out[5] = 1, page.Level
	if page.Level == 0 {
		binary.BigEndian.PutUint32(out[8:12], uint32(len(page.Leaves)))
		off := archiveIndexV2IHeaderSize
		for i, e := range page.Leaves {
			if e.PackIndex == math.MaxUint32 || e.StoredLength == 0 || e.PlainLength == 0 || uint64(e.StoredLength) > math.MaxUint64-e.Offset ||
				(i > 0 && bytes.Compare(page.Leaves[i-1].ChunkID[:], e.ChunkID[:]) >= 0) { return nil, zero, ErrArchiveIndexV2I }
			copy(out[off:off+32], e.ChunkID[:])
			binary.BigEndian.PutUint32(out[off+32:off+36], e.PackIndex)
			binary.BigEndian.PutUint64(out[off+36:off+44], e.Offset)
			binary.BigEndian.PutUint32(out[off+44:off+48], e.StoredLength)
			binary.BigEndian.PutUint32(out[off+48:off+52], e.PlainLength)
			off += archiveIndexV2ILeafRecordSize
		}
	} else {
		binary.BigEndian.PutUint32(out[8:12], uint32(len(page.Fences)))
		off := archiveIndexV2IHeaderSize
		for i, f := range page.Fences {
			if f.Child == zero || (i > 0 && bytes.Compare(page.Fences[i-1].FirstID[:], f.FirstID[:]) >= 0) { return nil, zero, ErrArchiveIndexV2I }
			copy(out[off:off+32], f.FirstID[:])
			copy(out[off+32:off+64], f.Child[:])
			off += archiveIndexV2IInternalRecordSize
		}
	}
	checksum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE-CHECKSUM/V2I\x00"), out[:archiveIndexV2IPageSize-archiveIndexV2IChecksumSize]...))
	copy(out[archiveIndexV2IPageSize-archiveIndexV2IChecksumSize:], checksum[:])
	id := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\x00"), out...))
	return out, ArchiveIndexV2IPageID(id), nil
}

func DecodeArchiveIndexV2IPage(data []byte) (ArchiveIndexV2IPage, ArchiveIndexV2IPageID, error) {
	var zero ArchiveIndexV2IPageID
	if len(data) != archiveIndexV2IPageSize || !bytes.Equal(data[:4], []byte("SLIP")) || data[4] != 1 ||
		data[6] != 0 || data[7] != 0 || binary.BigEndian.Uint32(data[12:16]) != 0 { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE-CHECKSUM/V2I\x00"), data[:archiveIndexV2IPageSize-archiveIndexV2IChecksumSize]...))
	if !bytes.Equal(data[archiveIndexV2IPageSize-archiveIndexV2IChecksumSize:], sum[:]) { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2IChecksum }
	level, count := data[5], uint64(binary.BigEndian.Uint32(data[8:12]))
	page := ArchiveIndexV2IPage{Level: level}
	off := archiveIndexV2IHeaderSize
	if level == 0 {
		if count == 0 || count > archiveIndexV2ILeafCapacity { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
		page.Leaves = make([]ArchiveIndexV2ILeaf, int(count))
		for i := range page.Leaves {
			e := ArchiveIndexV2ILeaf{PackIndex:binary.BigEndian.Uint32(data[off+32:off+36]), Offset:binary.BigEndian.Uint64(data[off+36:off+44]), StoredLength:binary.BigEndian.Uint32(data[off+44:off+48]), PlainLength:binary.BigEndian.Uint32(data[off+48:off+52])}
			copy(e.ChunkID[:], data[off:off+32])
			if e.PackIndex == math.MaxUint32 || e.StoredLength == 0 || e.PlainLength == 0 || uint64(e.StoredLength) > math.MaxUint64-e.Offset ||
				(i > 0 && bytes.Compare(page.Leaves[i-1].ChunkID[:], e.ChunkID[:]) >= 0) { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
			page.Leaves[i] = e
			off += archiveIndexV2ILeafRecordSize
		}
	} else {
		if count == 0 || count > archiveIndexV2IInternalCapacity { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
		page.Fences = make([]ArchiveIndexV2IFence, int(count))
		for i := range page.Fences {
			copy(page.Fences[i].FirstID[:], data[off:off+32])
			copy(page.Fences[i].Child[:], data[off+32:off+64])
			if page.Fences[i].Child == zero || (i > 0 && bytes.Compare(page.Fences[i-1].FirstID[:], page.Fences[i].FirstID[:]) >= 0) { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
			off += archiveIndexV2IInternalRecordSize
		}
	}
	for _, b := range data[off:archiveIndexV2IPageSize-archiveIndexV2IChecksumSize] { if b != 0 { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I } }
	id := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\x00"), data...))
	return page, ArchiveIndexV2IPageID(id), nil
}


 // ValidateArchiveIndexV2IPageDictionary checks every leaf's pack reference
 // against the generation dictionary. Internal pages contain no pack indices.
 func ValidateArchiveIndexV2IPageDictionary(page ArchiveIndexV2IPage, dictionary ArchiveIndexV2IDictionary) error {
 	if page.Level != 0 {
 		if len(page.Leaves) != 0 { return ErrArchiveIndexV2I }
 		return nil
 	}
 	for _, leaf := range page.Leaves {
 		if uint64(leaf.PackIndex) >= uint64(len(dictionary.Packs)) { return ErrArchiveIndexV2I }
 	}
 	return nil
 }
