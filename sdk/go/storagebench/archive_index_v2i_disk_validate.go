package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
)

// validateArchiveIndexV2ITreeFromDisk performs whole-tree validation directly
// from fixed-size page buffers. It does not allocate decoded leaf/child slices
// or retain encoded pages; only the visited page-ID set survives the walk.
func validateArchiveIndexV2ITreeFromDisk(baseDir string, manifest ArchiveIndexV2IGenerationManifest, packCount uint32, visitLeaf func(ArchiveIndexV2ILeaf) error) (ArchiveIndexV2ITree, map[ArchiveIndexV2IPageID]struct{}, error) {
	tree := ArchiveIndexV2ITree{
		Root: manifest.Root,
		EntryCount: manifest.EntryCount,
		Depth: manifest.Depth,
	}
	visited := make(map[ArchiveIndexV2IPageID]struct{})
	if manifest.Root == (ArchiveIndexV2IPageID{}) {
		if manifest.PageCount != 0 || manifest.EntryCount != 0 || manifest.Depth != 0 {
			return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
		}
		return tree, visited, nil
	}
	if manifest.PageCount == 0 || manifest.EntryCount == 0 || manifest.Depth == 0 {
		return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
	}

	var entries, leafPages, internalPages uint64
	var previous ChunkID
	hasPrevious := false
	var rootLevel uint8
	var walk func(ArchiveIndexV2IPageID, int, ChunkID, bool) error
	walk = func(id ArchiveIndexV2IPageID, expectedLevel int, expectedFirst ChunkID, hasExpectedFirst bool) error {
		if id == (ArchiveIndexV2IPageID{}) {
			return ErrArchiveIndexV2ITree
		}
		if _, exists := visited[id]; exists {
			return ErrArchiveIndexV2ITree
		}
		if uint64(len(visited)) >= manifest.PageCount {
			return ErrArchiveIndexV2ITree
		}
		var data [ArchiveIndexV2IPageSize]byte
		if err := readArchiveIndexV2IPageInto(baseDir, id, data[:]); err != nil {
			return err
		}
		checksumAt := ArchiveIndexV2IPageSize - archiveIndexV2IChecksumSize
		if !bytes.Equal(data[:4], []byte("SLIP")) || data[4] != 1 ||
			data[6] != 0 || data[7] != 0 || binary.BigEndian.Uint32(data[12:16]) != 0 {
			return ErrArchiveIndexV2ITree
		}
		checksum := archiveIndexV2IPageChecksum(data[:checksumAt])
		if !bytes.Equal(data[checksumAt:], checksum[:]) {
			return ErrArchiveIndexV2IChecksum
		}
		pageHash := sha256.New()
		_, _ = pageHash.Write([]byte("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\x00"))
		_, _ = pageHash.Write(data[:])
		var actualID ArchiveIndexV2IPageID
		copy(actualID[:], pageHash.Sum(nil))
		if actualID != id {
			return ErrArchiveIndexV2IPageStore
		}
		level := data[5]
		if expectedLevel >= 0 && int(level) != expectedLevel {
			return ErrArchiveIndexV2ITree
		}
		if expectedLevel < 0 {
			rootLevel = level
		}
		count := binary.BigEndian.Uint32(data[8:12])
		visited[id] = struct{}{}
		offset := archiveIndexV2IHeaderSize

		if level == 0 {
			if count == 0 || count > uint32(ArchiveIndexV2ILeafCapacity) {
				return ErrArchiveIndexV2ITree
			}
			var pagePrevious ChunkID
			for i := uint32(0); i < count; i++ {
				var leaf ArchiveIndexV2ILeaf
				copy(leaf.ID[:], data[offset:offset+32])
				leaf.PackIndex = binary.BigEndian.Uint32(data[offset+32:offset+36])
				leaf.Offset = binary.BigEndian.Uint64(data[offset+36:offset+44])
				leaf.StoredLength = binary.BigEndian.Uint32(data[offset+44:offset+48])
				leaf.PlainLength = binary.BigEndian.Uint32(data[offset+48:offset+52])
				if leaf.PackIndex >= packCount || leaf.StoredLength == 0 || leaf.PlainLength == 0 ||
					uint64(leaf.StoredLength) > math.MaxUint64-leaf.Offset ||
					(i > 0 && bytes.Compare(pagePrevious[:], leaf.ID[:]) >= 0) ||
					(hasPrevious && bytes.Compare(previous[:], leaf.ID[:]) >= 0) {
					return ErrArchiveIndexV2ITree
				}
				if i == 0 && hasExpectedFirst && leaf.ID != expectedFirst {
					return ErrArchiveIndexV2ITree
				}
				if visitLeaf != nil {
					if err := visitLeaf(leaf); err != nil {
						return err
					}
				}
				pagePrevious = leaf.ID
				previous = leaf.ID
				hasPrevious = true
				entries++
				offset += archiveIndexV2ILeafRecordSize
			}
			for _, b := range data[offset:checksumAt] {
				if b != 0 {
					return ErrArchiveIndexV2ITree
				}
			}
			leafPages++
			return nil
		}

		if count == 0 || count > uint32(ArchiveIndexV2IInternalCapacity) {
			return ErrArchiveIndexV2ITree
		}
		var children [ArchiveIndexV2IInternalCapacity]ArchiveIndexV2IChild
		for i := uint32(0); i < count; i++ {
			child := ArchiveIndexV2IChild{}
			copy(child.FirstID[:], data[offset:offset+32])
			copy(child.PageID[:], data[offset+32:offset+64])
			if child.PageID == (ArchiveIndexV2IPageID{}) ||
				(i > 0 && bytes.Compare(children[i-1].FirstID[:], child.FirstID[:]) >= 0) {
				return ErrArchiveIndexV2ITree
			}
			if i == 0 && hasExpectedFirst && child.FirstID != expectedFirst {
				return ErrArchiveIndexV2ITree
			}
			children[i] = child
			offset += archiveIndexV2IInternalRecordSize
		}
		for _, b := range data[offset:checksumAt] {
			if b != 0 {
				return ErrArchiveIndexV2ITree
			}
		}
		for i := uint32(0); i < count; i++ {
			child := children[i]
			if err := walk(child.PageID, int(level)-1, child.FirstID, true); err != nil {
				return err
			}
		}
		internalPages++
		return nil
	}
	if err := walk(manifest.Root, -1, ChunkID{}, false); err != nil {
		return ArchiveIndexV2ITree{}, nil, err
	}
	if uint64(len(visited)) != manifest.PageCount || entries != manifest.EntryCount ||
		uint64(rootLevel)+1 != uint64(manifest.Depth) {
		return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
	}
	tree.LeafPageCount = leafPages
	tree.InternalPageCount = internalPages
	return tree, visited, nil
}
