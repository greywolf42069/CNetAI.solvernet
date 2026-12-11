package storagebench

import (
	"bytes"
	"errors"
	"fmt"
)

var ErrChunkIndexTree = errors.New("invalid chunk index page tree")

// ValidateChunkIndex checks root/child levels, sorted fences, page reachability,
// unique page ownership, leaf ordering, offsets, and the global entry array.
func ValidateChunkIndex(index ChunkIndex) error {
	entries, err := collectChunkIndexEntries(index)
	if err != nil { return err }
	if len(entries) != len(index.Entries) { return ErrChunkIndexTree }
	for i := range entries {
		if entries[i] != index.Entries[i] { return ErrChunkIndexTree }
	}
	return nil
}

// EncodeChunkIndex serializes a complete index as one root page and a map of
// page-ID to fixed-size page bytes. The map ordering is not semantically relevant.
func EncodeChunkIndex(index ChunkIndex) ([]byte, map[uint32][]byte, error) {
	if err := ValidateChunkIndex(index); err != nil { return nil, nil, err }
	root, err := EncodeChunkIndexRoot(index)
	if err != nil { return nil, nil, err }
	pages := make(map[uint32][]byte, len(index.Pages))
	for pageID, page := range index.Pages {
		encoded, err := EncodeChunkIndexPage(pageID, page)
		if err != nil { return nil, nil, err }
		pages[pageID] = encoded
	}
	return root, pages, nil
}

// DecodeChunkIndex decodes every page, verifies page IDs, then validates the
// complete tree before exposing the reconstructed sorted entry list.
func DecodeChunkIndex(rootBytes []byte, pageBytes map[uint32][]byte) (ChunkIndex, error) {
	rootID, rootPage, err := DecodeChunkIndexPage(rootBytes)
	if err != nil { return ChunkIndex{}, err }
	if rootID != 0 { return ChunkIndex{}, ErrChunkIndexTree }
	index := ChunkIndex{
		RootFences: rootPage.Fences,
		RootLevel: rootPage.Level,
		Pages: make(map[uint32]ChunkIndexPage, len(pageBytes)),
	}
	for expectedID, encoded := range pageBytes {
		pageID, page, err := DecodeChunkIndexPage(encoded)
		if err != nil { return ChunkIndex{}, err }
		if pageID == 0 || pageID != expectedID { return ChunkIndex{}, ErrChunkIndexTree }
		index.Pages[pageID] = page
	}
	entries, err := collectChunkIndexEntries(index)
	if err != nil { return ChunkIndex{}, err }
	index.Entries = entries
	if err := ValidateChunkIndex(index); err != nil { return ChunkIndex{}, err }
	return index, nil
}

func collectChunkIndexEntries(index ChunkIndex) ([]ChunkIndexEntry, error) {
	if len(index.RootFences) == 0 {
		if index.RootLevel != 0 || len(index.Pages) != 0 || len(index.Entries) != 0 { return nil, ErrChunkIndexTree }
		return nil, nil
	}
	if index.RootLevel == 0 || len(index.RootFences) > chunkIndexChildrenPerPage || len(index.Pages) == 0 {
		return nil, ErrChunkIndexTree
	}
	if err := validateChunkIndexFences(index.RootFences, 0); err != nil { return nil, err }
	visited := make(map[uint32]struct{}, len(index.Pages))
	entries := make([]ChunkIndexEntry, 0, len(index.Entries))
	var walk func(ChunkIndexFence, uint8, uint32) error
	walk = func(fence ChunkIndexFence, expectedLevel uint8, parentID uint32) error {
		if fence.Page == 0 || (parentID != 0 && fence.Page == parentID) { return ErrChunkIndexTree }
		if _, ok := visited[fence.Page]; ok { return ErrChunkIndexTree }
		page, ok := index.Pages[fence.Page]
		if !ok || page.Level != expectedLevel { return ErrChunkIndexTree }
		visited[fence.Page] = struct{}{}
		if page.Level == 0 {
			if len(page.Entries) == 0 || len(page.Entries) > chunkIndexEntriesPerPage || len(page.Fences) != 0 ||
				page.Entries[0].ID != fence.FirstID {
				return ErrChunkIndexTree
			}
			for i, entry := range page.Entries {
				if entry.StoredLength == 0 || entry.PlainLength == 0 ||
					uint64(entry.StoredLength) > ^uint64(0)-entry.Offset ||
					(i > 0 && (bytes.Compare(page.Entries[i-1].ID[:], entry.ID[:]) >= 0 ||
						entry.Offset < page.Entries[i-1].Offset+uint64(page.Entries[i-1].StoredLength))) {
					return ErrChunkIndexTree
				}
				entries = append(entries, entry)
			}
			return nil
		}
		if len(page.Fences) == 0 || len(page.Fences) > chunkIndexChildrenPerPage || len(page.Entries) != 0 ||
			page.Fences[0].FirstID != fence.FirstID {
			return ErrChunkIndexTree
		}
		if err := validateChunkIndexFences(page.Fences, fence.Page); err != nil { return err }
		for _, child := range page.Fences {
			if err := walk(child, page.Level-1, fence.Page); err != nil { return err }
		}
		return nil
	}
	for _, fence := range index.RootFences {
		if err := walk(fence, index.RootLevel-1, 0); err != nil { return nil, err }
	}
	if len(visited) != len(index.Pages) { return nil, ErrChunkIndexTree }
	for i := 1; i < len(entries); i++ {
		if bytes.Compare(entries[i-1].ID[:], entries[i].ID[:]) >= 0 ||
			entries[i].Offset < entries[i-1].Offset+uint64(entries[i-1].StoredLength) {
			return nil, ErrChunkIndexTree
		}
	}
	return entries, nil
}

func validateChunkIndexFences(fences []ChunkIndexFence, parentID uint32) error {
	for i, fence := range fences {
		if fence.Page == 0 || (parentID != 0 && fence.Page == parentID) ||
			(i > 0 && bytes.Compare(fences[i-1].FirstID[:], fence.FirstID[:]) >= 0) {
			return fmt.Errorf("%w: invalid child fence", ErrChunkIndexTree)
		}
	}
	return nil
}
