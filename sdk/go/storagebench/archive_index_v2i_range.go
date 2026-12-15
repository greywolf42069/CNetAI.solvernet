package storagebench

import (
	"bytes"
	"errors"
	"sort"
)

var (
	ErrArchiveIndexV2IRange = errors.New("invalid V2I range bounds")
	errArchiveIndexV2IRangeComplete = errors.New("V2I range complete")
)

// Range returns inclusive, ChunkID-sorted leaf records in [start, end].
// A zero limit means unbounded; a negative limit is invalid. The scan starts
// at the greatest lower-bound fence and visits only intersecting leaf pages.
func (s *ArchiveIndexV2ISnapshot) Range(start, end ChunkID, limit int) ([]ArchiveIndexV2ILeaf, error) {
	if s == nil {
		return nil, ErrArchiveIndexV2ISnapshotClosed
	}
	if bytes.Compare(start[:], end[:]) > 0 || limit < 0 {
		return nil, ErrArchiveIndexV2IRange
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, ErrArchiveIndexV2ISnapshotClosed
	}
	if s.tree.Root == (ArchiveIndexV2IPageID{}) {
		return nil, nil
	}
	result := make([]ArchiveIndexV2ILeaf, 0)
	var walk func(ArchiveIndexV2IPageID, int, *ChunkID) error
	walk = func(id ArchiveIndexV2IPageID, expectedLevel int, expectedFirst *ChunkID) error {
		page, err := s.loadPage(id)
		if err != nil {
			return err
		}
		if expectedLevel >= 0 && int(page.Level) != expectedLevel {
			return ErrArchiveIndexV2ITree
		}
		if page.Level == 0 {
			if len(page.Leaves) == 0 || (expectedFirst != nil && page.Leaves[0].ID != *expectedFirst) {
				return ErrArchiveIndexV2ITree
			}
			for _, leaf := range page.Leaves {
				if bytes.Compare(leaf.ID[:], start[:]) < 0 {
					continue
				}
				if bytes.Compare(leaf.ID[:], end[:]) > 0 {
					return errArchiveIndexV2IRangeComplete
				}
				result = append(result, leaf)
				if limit > 0 && len(result) >= limit {
					return errArchiveIndexV2IRangeComplete
				}
			}
			return nil
		}
		if len(page.Children) == 0 || (expectedFirst != nil && page.Children[0].FirstID != *expectedFirst) {
			return ErrArchiveIndexV2ITree
		}
		firstChild := sort.Search(len(page.Children), func(i int) bool {
			return bytes.Compare(page.Children[i].FirstID[:], start[:]) > 0
		}) - 1
		if firstChild < 0 {
			firstChild = 0
		}
		for i := firstChild; i < len(page.Children); i++ {
			child := page.Children[i]
			if bytes.Compare(child.FirstID[:], end[:]) > 0 {
				break
			}
			if err := walk(child.PageID, int(page.Level)-1, &child.FirstID); err != nil {
				if errors.Is(err, errArchiveIndexV2IRangeComplete) {
					return err
				}
				return err
			}
		}
		return nil
	}
	err := walk(s.tree.Root, -1, nil)
	if errors.Is(err, errArchiveIndexV2IRangeComplete) {
		return result, nil
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ReadRange resolves an inclusive V2I key range and reads the corresponding
// payload chunks through the pinned V2 snapshot.
func (s *ArchiveIndexV2ISnapshot) ReadRange(start, end ChunkID, limit int) (map[ChunkID][]byte, uint64, error) {
	leaves, err := s.Range(start, end, limit)
	if err != nil {
		return nil, 0, err
	}
	ids := make([]ChunkID, len(leaves))
	for i, leaf := range leaves {
		ids[i] = leaf.ID
	}
	return s.ReadChunks(ids)
}
