package storagebench

import (
	"bytes"
	"errors"
	"sort"
)

var ErrArchiveIndexV2IMissing = errors.New("chunk ID not present in V2I archive index")

// LookupArchiveIndexV2ITree follows the greatest lower-bound fence at each
// internal page and binary-searches the terminal leaf.
func LookupArchiveIndexV2ITree(root ArchiveIndexV2IPageID, pages map[ArchiveIndexV2IPageID][]byte, id ChunkID) (ArchiveIndexV2ILeaf, error) {
	return LookupArchiveIndexV2IPageReader(root, id, func(pageID ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error) {
		encoded, ok := pages[pageID]
		if !ok {
			return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
		}
		page, actual, err := DecodeArchiveIndexV2IPage(encoded)
		if err != nil || actual != pageID {
			return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
		}
		return page, nil
	})
}

// LookupArchiveIndexV2IPageReader performs a point lookup using a page loader.
// The loader must verify each page's content address before returning it.
func LookupArchiveIndexV2IPageReader(root ArchiveIndexV2IPageID, id ChunkID, load func(ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error)) (ArchiveIndexV2ILeaf, error) {
	if root == (ArchiveIndexV2IPageID{}) {
		return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing
	}
	current := root
	expectedLevel := -1
	var expectedFirst *ChunkID
	for depth := 0; depth <= 255; depth++ {
		page, err := load(current)
		if err != nil {
			return ArchiveIndexV2ILeaf{}, err
		}
		if expectedLevel < 0 {
			expectedLevel = int(page.Level)
		}
		if int(page.Level) != expectedLevel {
			return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree
		}
		if page.Level == 0 {
			if expectedFirst != nil && (len(page.Leaves) == 0 || page.Leaves[0].ID != *expectedFirst) {
				return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree
			}
			i := sort.Search(len(page.Leaves), func(i int) bool {
				return bytes.Compare(page.Leaves[i].ID[:], id[:]) >= 0
			})
			if i == len(page.Leaves) || page.Leaves[i].ID != id {
				return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing
			}
			return page.Leaves[i], nil
		}
		if expectedFirst != nil && (len(page.Children) == 0 || page.Children[0].FirstID != *expectedFirst) {
			return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree
		}
		i := sort.Search(len(page.Children), func(i int) bool {
			return bytes.Compare(page.Children[i].FirstID[:], id[:]) > 0
		}) - 1
		if i < 0 {
			return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing
		}
		child := page.Children[i]
		current = child.PageID
		expectedFirst = &child.FirstID
		expectedLevel--
	}
	return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree
}
