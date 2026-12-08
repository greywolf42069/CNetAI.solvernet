package storagebench

import (
	"bytes"
	"errors"
	"sort"
)

var ErrArchiveIndexV2IMissing = errors.New("chunk ID not present in V2I archive index")

// LookupArchiveIndexV2ITree follows the greatest lower-bound fence at each
// internal page and binary-searches the terminal leaf. Every page is decoded
// and content-address verified before its fields are trusted.
func LookupArchiveIndexV2ITree(root ArchiveIndexV2IPageID, pages map[ArchiveIndexV2IPageID][]byte, id ChunkID) (ArchiveIndexV2ILeaf, error) {
	if root == (ArchiveIndexV2IPageID{}) { return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing }
	current := root
	for depth := 0; depth <= 255; depth++ {
		encoded, ok := pages[current]
		if !ok { return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree }
		page, actual, err := DecodeArchiveIndexV2IPage(encoded)
		if err != nil || actual != current { return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree }
		if page.Level == 0 {
			i := sort.Search(len(page.Leaves), func(i int) bool { return bytes.Compare(page.Leaves[i].ID[:], id[:]) >= 0 })
			if i == len(page.Leaves) || page.Leaves[i].ID != id { return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing }
			return page.Leaves[i], nil
		}
		i := sort.Search(len(page.Children), func(i int) bool { return bytes.Compare(page.Children[i].FirstID[:], id[:]) > 0 }) - 1
		if i < 0 { return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2IMissing }
		current = page.Children[i].PageID
	}
	return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ITree
}
