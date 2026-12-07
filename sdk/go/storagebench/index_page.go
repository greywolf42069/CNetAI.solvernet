package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

var (
	ErrChunkIndexPageEncoding = errors.New("invalid chunk index page encoding")
	ErrChunkIndexPageChecksum = errors.New("chunk index page checksum mismatch")
)

const chunkIndexPageMagic = "SLIX"

// EncodeChunkIndexRoot serializes the root fence page. The root uses page ID
// zero; all child pages must have non-zero IDs.
func EncodeChunkIndexRoot(index ChunkIndex) ([]byte, error) {
	return encodeChunkIndexPage(0, ChunkIndexPage{Level: index.RootLevel, Fences: index.RootFences}, true)
}

// EncodeChunkIndexPage serializes one fixed-size leaf or internal page.
func EncodeChunkIndexPage(pageID uint32, page ChunkIndexPage) ([]byte, error) {
	return encodeChunkIndexPage(pageID, page, false)
}

func encodeChunkIndexPage(pageID uint32, page ChunkIndexPage, root bool) ([]byte, error) {
	if root != (pageID == 0) { return nil, ErrChunkIndexPageEncoding }
	count := 0
	if page.Level == 0 {
		if len(page.Fences) != 0 || len(page.Entries) > chunkIndexEntriesPerPage { return nil, ErrChunkIndexPageEncoding }
		if !root && len(page.Entries) == 0 { return nil, ErrChunkIndexPageEncoding }
		count = len(page.Entries)
	} else {
		if len(page.Entries) != 0 || len(page.Fences) > chunkIndexChildrenPerPage { return nil, ErrChunkIndexPageEncoding }
		if len(page.Fences) == 0 { return nil, ErrChunkIndexPageEncoding }
		count = len(page.Fences)
	}
	if root && page.Level == 0 && count != 0 { return nil, ErrChunkIndexPageEncoding }
	out := make([]byte, ChunkIndexPageSize)
	copy(out[:4], []byte(chunkIndexPageMagic))
	out[4] = 1
	out[5] = page.Level
	binary.BigEndian.PutUint32(out[8:12], pageID)
	binary.BigEndian.PutUint32(out[12:16], uint32(count))
	offset := chunkIndexPageHeaderSize
	if page.Level == 0 {
		for i, entry := range page.Entries {
			if entry.StoredLength == 0 || entry.PlainLength == 0 ||
				(i > 0 && bytes.Compare(page.Entries[i-1].ID[:], entry.ID[:]) >= 0) ||
				uint64(entry.StoredLength) > ^uint64(0)-entry.Offset {
				return nil, ErrChunkIndexPageEncoding
			}
			copy(out[offset:offset+32], entry.ID[:])
			binary.BigEndian.PutUint64(out[offset+32:offset+40], entry.Offset)
			binary.BigEndian.PutUint32(out[offset+40:offset+44], entry.StoredLength)
			binary.BigEndian.PutUint32(out[offset+44:offset+48], entry.PlainLength)
			offset += chunkIndexEntrySize
		}
	} else {
		for i, fence := range page.Fences {
			if fence.Page == 0 || (i > 0 && bytes.Compare(page.Fences[i-1].FirstID[:], fence.FirstID[:]) >= 0) {
				return nil, ErrChunkIndexPageEncoding
			}
			copy(out[offset:offset+32], fence.FirstID[:])
			binary.BigEndian.PutUint32(out[offset+32:offset+36], fence.Page)
			offset += chunkIndexFenceSize
		}
	}
	checksum := chunkIndexPageChecksum(out[:ChunkIndexPageSize-chunkIndexPageChecksumSize])
	copy(out[ChunkIndexPageSize-chunkIndexPageChecksumSize:], checksum[:])
	return out, nil
}

// DecodeChunkIndexPage validates fixed framing, page checksum, record ordering,
// reserved bytes, and zero padding before returning the page contents.
func DecodeChunkIndexPage(data []byte) (uint32, ChunkIndexPage, error) {
	if len(data) != ChunkIndexPageSize || !bytes.Equal(data[:4], []byte(chunkIndexPageMagic)) || data[4] != 1 ||
		data[6] != 0 || data[7] != 0 {
		return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding
	}
	expected := chunkIndexPageChecksum(data[:ChunkIndexPageSize-chunkIndexPageChecksumSize])
	if !bytes.Equal(data[ChunkIndexPageSize-chunkIndexPageChecksumSize:], expected[:]) {
		return 0, ChunkIndexPage{}, ErrChunkIndexPageChecksum
	}
	pageID := binary.BigEndian.Uint32(data[8:12])
	level := data[5]
	count := uint64(binary.BigEndian.Uint32(data[12:16]))
	if pageID == 0 && level == 0 && count != 0 { return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding }
	if level == 0 {
		if count > uint64(chunkIndexEntriesPerPage) || (pageID != 0 && count == 0) {
			return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding
		}
	} else if count == 0 || count > uint64(chunkIndexChildrenPerPage) {
		return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding
	}
	page := ChunkIndexPage{Level: level}
	offset := chunkIndexPageHeaderSize
	if level == 0 {
		page.Entries = make([]ChunkIndexEntry, int(count))
		for i := range page.Entries {
			entry := ChunkIndexEntry{
				StoredLength: binary.BigEndian.Uint32(data[offset+40:offset+44]),
				PlainLength: binary.BigEndian.Uint32(data[offset+44:offset+48]),
				Offset: binary.BigEndian.Uint64(data[offset+32:offset+40]),
			}
			copy(entry.ID[:], data[offset:offset+32])
			if entry.StoredLength == 0 || entry.PlainLength == 0 ||
				(i > 0 && bytes.Compare(page.Entries[i-1].ID[:], entry.ID[:]) >= 0) ||
				uint64(entry.StoredLength) > ^uint64(0)-entry.Offset {
				return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding
			}
			page.Entries[i] = entry
			offset += chunkIndexEntrySize
		}
	} else {
		page.Fences = make([]ChunkIndexFence, int(count))
		for i := range page.Fences {
			fence := ChunkIndexFence{Page: binary.BigEndian.Uint32(data[offset+32:offset+36])}
			copy(fence.FirstID[:], data[offset:offset+32])
			if fence.Page == 0 || data[offset+36] != 0 || data[offset+37] != 0 || data[offset+38] != 0 || data[offset+39] != 0 ||
				(i > 0 && bytes.Compare(page.Fences[i-1].FirstID[:], fence.FirstID[:]) >= 0) {
				return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding
			}
			page.Fences[i] = fence
			offset += chunkIndexFenceSize
		}
	}
	for _, value := range data[offset : ChunkIndexPageSize-chunkIndexPageChecksumSize] {
		if value != 0 { return 0, ChunkIndexPage{}, ErrChunkIndexPageEncoding }
	}
	return pageID, page, nil
}

func chunkIndexPageChecksum(data []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/CHUNK-INDEX-PAGE/V1\x00"))
	_, _ = h.Write(data)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func validateChunkIndexPageRoundTrip(index ChunkIndex) error {
	root, err := EncodeChunkIndexRoot(index)
	if err != nil { return err }
	id, _, err := DecodeChunkIndexPage(root)
	if err != nil || id != 0 { return fmt.Errorf("%w: root page round trip", ErrChunkIndexPageEncoding) }
	for pageID, page := range index.Pages {
		encoded, err := EncodeChunkIndexPage(pageID, page)
		if err != nil { return err }
		decodedID, _, err := DecodeChunkIndexPage(encoded)
		if err != nil || decodedID != pageID { return fmt.Errorf("%w: page %d round trip", ErrChunkIndexPageEncoding, pageID) }
	}
	return nil
}
