package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"sort"
)

var (
	ErrArchiveIndexV2I = errors.New("invalid content-addressed archive index V2I data")
	ErrArchiveIndexV2IChecksum = errors.New("archive index V2I checksum mismatch")
)

const (
	ArchiveIndexV2IPageSize = 4096
	archiveIndexV2IHeaderSize = 16
	archiveIndexV2IChecksumSize = 32
	archiveIndexV2IPayloadSize = ArchiveIndexV2IPageSize - archiveIndexV2IHeaderSize - archiveIndexV2IChecksumSize
	archiveIndexV2ILeafRecordSize = 52
	archiveIndexV2IInternalRecordSize = 64
	ArchiveIndexV2ILeafCapacity = archiveIndexV2IPayloadSize / archiveIndexV2ILeafRecordSize
	ArchiveIndexV2IInternalCapacity = archiveIndexV2IPayloadSize / archiveIndexV2IInternalRecordSize
)

type ArchiveIndexV2IPageID [32]byte

type ArchiveIndexV2ILeaf struct {
	ID ChunkID
	PackIndex uint32
	Offset uint64
	StoredLength uint32
	PlainLength uint32
}

type ArchiveIndexV2IChild struct {
	FirstID ChunkID
	PageID ArchiveIndexV2IPageID
}

type ArchiveIndexV2IPage struct {
	Level uint8
	Leaves []ArchiveIndexV2ILeaf
	Children []ArchiveIndexV2IChild
}

// ArchiveIndexV2IPackDictionary preserves predecessor indices and appends new
// pack IDs in sorted order. Indices are never silently reassigned.
type ArchiveIndexV2IPackDictionary struct {
	PackIDs []ArchivePackID
}

func EncodeArchiveIndexV2IPage(page ArchiveIndexV2IPage) ([]byte, ArchiveIndexV2IPageID, error) {
	var zero ArchiveIndexV2IPageID
	count := 0
	if page.Level == 0 {
		if len(page.Children) != 0 || len(page.Leaves) == 0 || len(page.Leaves) > ArchiveIndexV2ILeafCapacity { return nil, zero, ErrArchiveIndexV2I }
		count = len(page.Leaves)
	} else {
		if len(page.Leaves) != 0 || len(page.Children) == 0 || len(page.Children) > ArchiveIndexV2IInternalCapacity { return nil, zero, ErrArchiveIndexV2I }
		count = len(page.Children)
	}
	out := make([]byte, ArchiveIndexV2IPageSize)
	copy(out[:4], "SLIP")
	out[4] = 1
	out[5] = page.Level
	binary.BigEndian.PutUint32(out[8:12], uint32(count))
	offset := archiveIndexV2IHeaderSize
	if page.Level == 0 {
		for i, record := range page.Leaves {
			if record.StoredLength == 0 || record.PlainLength == 0 ||
				uint64(record.StoredLength) > math.MaxUint64-record.Offset ||
				(i > 0 && bytes.Compare(page.Leaves[i-1].ID[:], record.ID[:]) >= 0) {
				return nil, zero, ErrArchiveIndexV2I
			}
			copy(out[offset:offset+32], record.ID[:])
			binary.BigEndian.PutUint32(out[offset+32:offset+36], record.PackIndex)
			binary.BigEndian.PutUint64(out[offset+36:offset+44], record.Offset)
			binary.BigEndian.PutUint32(out[offset+44:offset+48], record.StoredLength)
			binary.BigEndian.PutUint32(out[offset+48:offset+52], record.PlainLength)
			offset += archiveIndexV2ILeafRecordSize
		}
	} else {
		for i, child := range page.Children {
			if child.PageID == zero || (i > 0 && bytes.Compare(page.Children[i-1].FirstID[:], child.FirstID[:]) >= 0) {
				return nil, zero, ErrArchiveIndexV2I
			}
			copy(out[offset:offset+32], child.FirstID[:])
			copy(out[offset+32:offset+64], child.PageID[:])
			offset += archiveIndexV2IInternalRecordSize
		}
	}
	checksum := archiveIndexV2IPageChecksum(out[:ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize])
	copy(out[ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize:], checksum[:])
	id := ArchiveIndexV2IPageID(sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\x00"), out...)))
	return out, id, nil
}

func DecodeArchiveIndexV2IPage(data []byte) (ArchiveIndexV2IPage, ArchiveIndexV2IPageID, error) {
	var zero ArchiveIndexV2IPageID
	if len(data) != ArchiveIndexV2IPageSize || !bytes.Equal(data[:4], []byte("SLIP")) ||
		data[4] != 1 || data[6] != 0 || data[7] != 0 || binary.BigEndian.Uint32(data[12:16]) != 0 {
		return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I
	}
	checksumAt := ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize
	checksum := archiveIndexV2IPageChecksum(data[:checksumAt])
	if !bytes.Equal(data[checksumAt:], checksum[:]) { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2IChecksum }
	level := data[5]
	count := binary.BigEndian.Uint32(data[8:12])
	page := ArchiveIndexV2IPage{Level:level}
	recordSize, capacity := archiveIndexV2ILeafRecordSize, uint32(ArchiveIndexV2ILeafCapacity)
	if level != 0 { recordSize, capacity = archiveIndexV2IInternalRecordSize, uint32(ArchiveIndexV2IInternalCapacity) }
	if count == 0 || count > capacity { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I }
	offset := archiveIndexV2IHeaderSize
	if level == 0 {
		page.Leaves = make([]ArchiveIndexV2ILeaf, int(count))
		for i := range page.Leaves {
			record := ArchiveIndexV2ILeaf{
				PackIndex:binary.BigEndian.Uint32(data[offset+32:offset+36]),
				Offset:binary.BigEndian.Uint64(data[offset+36:offset+44]),
				StoredLength:binary.BigEndian.Uint32(data[offset+44:offset+48]),
				PlainLength:binary.BigEndian.Uint32(data[offset+48:offset+52]),
			}
			copy(record.ID[:], data[offset:offset+32])
			if record.StoredLength == 0 || record.PlainLength == 0 ||
				uint64(record.StoredLength) > math.MaxUint64-record.Offset ||
				(i > 0 && bytes.Compare(page.Leaves[i-1].ID[:], record.ID[:]) >= 0) {
				return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I
			}
			page.Leaves[i] = record
			offset += recordSize
		}
	} else {
		page.Children = make([]ArchiveIndexV2IChild, int(count))
		for i := range page.Children {
			child := ArchiveIndexV2IChild{}
			copy(child.FirstID[:], data[offset:offset+32])
			copy(child.PageID[:], data[offset+32:offset+64])
			if child.PageID == zero || (i > 0 && bytes.Compare(page.Children[i-1].FirstID[:], child.FirstID[:]) >= 0) {
				return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I
			}
			page.Children[i] = child
			offset += recordSize
		}
	}
	for _, b := range data[offset:checksumAt] { if b != 0 { return ArchiveIndexV2IPage{}, zero, ErrArchiveIndexV2I } }
	pageHash := sha256.New()
	_, _ = pageHash.Write([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\x00"))
	_, _ = pageHash.Write(data)
	var pageID ArchiveIndexV2IPageID
	copy(pageID[:], pageHash.Sum(nil))
	return page, pageID, nil
}

func archiveIndexV2IPageChecksum(data []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE-CHECKSUM/V2I\x00"))
	_, _ = h.Write(data)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func EncodeArchiveIndexV2IPackDictionary(dictionary ArchiveIndexV2IPackDictionary) ([]byte, error) {
	if uint64(len(dictionary.PackIDs)) > math.MaxUint32 || uint64(len(dictionary.PackIDs)) > (uint64(math.MaxInt)-48)/32 { return nil, ErrArchiveIndexV2I }
	out := make([]byte, 16+len(dictionary.PackIDs)*32+32)
	copy(out[:4], "SLID")
	out[4] = 1
	binary.BigEndian.PutUint32(out[8:12], uint32(len(dictionary.PackIDs)))
	seen := make(map[ArchivePackID]struct{}, len(dictionary.PackIDs))
	for i, id := range dictionary.PackIDs {
		if id == (ArchivePackID{}) { return nil, ErrArchiveIndexV2I }
		if _, ok := seen[id]; ok { return nil, ErrArchiveIndexV2I }
		seen[id] = struct{}{}
		copy(out[16+i*32:16+(i+1)*32], id[:])
	}
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PACK-DICTIONARY/V2I\x00"), out[:len(out)-32]...))
	copy(out[len(out)-32:], sum[:])
	return out, nil
}

func DecodeArchiveIndexV2IPackDictionary(data []byte, maxPacks uint32) (ArchiveIndexV2IPackDictionary, error) {
	if len(data) < 48 || !bytes.Equal(data[:4], []byte("SLID")) || data[4] != 1 ||
		data[5] != 0 || data[6] != 0 || data[7] != 0 || binary.BigEndian.Uint32(data[12:16]) != 0 {
		return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I
	}
	count := binary.BigEndian.Uint32(data[8:12])
	if count > maxPacks || uint64(len(data)) != 16+uint64(count)*32+32 { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
	sumAt := len(data)-32
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-INDEX-PACK-DICTIONARY/V2I\x00"), data[:sumAt]...))
	if !bytes.Equal(data[sumAt:], sum[:]) { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2IChecksum }
	d := ArchiveIndexV2IPackDictionary{PackIDs:make([]ArchivePackID, int(count))}
	seen := make(map[ArchivePackID]struct{}, count)
	for i := range d.PackIDs {
		copy(d.PackIDs[i][:], data[16+i*32:16+(i+1)*32])
		if d.PackIDs[i] == (ArchivePackID{}) { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		if _, ok := seen[d.PackIDs[i]]; ok { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		seen[d.PackIDs[i]] = struct{}{}
	}
	return d, nil
}

// ExtendArchiveIndexV2IPackDictionary preserves every predecessor index and
// appends previously unseen pack IDs in bytewise-sorted order.
func ExtendArchiveIndexV2IPackDictionary(previous ArchiveIndexV2IPackDictionary, additions []ArchivePackID) (ArchiveIndexV2IPackDictionary, error) {
	seen := make(map[ArchivePackID]struct{}, len(previous.PackIDs)+len(additions))
	result := ArchiveIndexV2IPackDictionary{PackIDs:append([]ArchivePackID(nil), previous.PackIDs...)}
	for _, id := range previous.PackIDs {
		if id == (ArchivePackID{}) { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		if _, ok := seen[id]; ok { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		seen[id] = struct{}{}
	}
	newIDs := append([]ArchivePackID(nil), additions...)
	sort.Slice(newIDs, func(i,j int) bool { return bytes.Compare(newIDs[i][:], newIDs[j][:]) < 0 })
	for _, id := range newIDs {
		if id == (ArchivePackID{}) { return ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		if _, ok := seen[id]; ok { continue }
		seen[id] = struct{}{}
		result.PackIDs = append(result.PackIDs, id)
	}
	return result, nil
}
