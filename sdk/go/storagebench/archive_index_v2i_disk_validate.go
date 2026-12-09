package storagebench

import "bytes"

// validateArchiveIndexV2ITreeFromDisk performs the same whole-tree trust
// checks as ValidateArchiveIndexV2ITree, but streams one page at a time. Only
// page IDs are retained for reachability accounting; encoded pages and leaf
// slices are discarded after the callback returns.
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
	_, rootPage, err := ReadArchiveIndexV2IPage(baseDir, manifest.Root)
	if err != nil {
		return ArchiveIndexV2ITree{}, nil, err
	}
	var first *ChunkID
	if rootPage.Level == 0 {
		if len(rootPage.Leaves) == 0 {
			return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
		}
		first = &rootPage.Leaves[0].ID
	} else {
		if len(rootPage.Children) == 0 {
			return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
		}
		first = &rootPage.Children[0].FirstID
	}
	var entries, leafPages, internalPages uint64
	var previous ChunkID
	hasPrevious := false
	var walk func(ArchiveIndexV2IPageID, uint8, *ChunkID) error
	walk = func(id ArchiveIndexV2IPageID, expectedLevel uint8, expectedFirst *ChunkID) error {
		if id == (ArchiveIndexV2IPageID{}) {
			return ErrArchiveIndexV2ITree
		}
		if _, exists := visited[id]; exists {
			return ErrArchiveIndexV2ITree
		}
		if uint64(len(visited)) >= manifest.PageCount {
			return ErrArchiveIndexV2ITree
		}
		_, page, err := ReadArchiveIndexV2IPage(baseDir, id)
		if err != nil {
			return err
		}
		if page.Level != expectedLevel {
			return ErrArchiveIndexV2ITree
		}
		visited[id] = struct{}{}
		if page.Level == 0 {
			if len(page.Leaves) == 0 || (expectedFirst != nil && page.Leaves[0].ID != *expectedFirst) {
				return ErrArchiveIndexV2ITree
			}
			for _, record := range page.Leaves {
				if record.PackIndex >= packCount || (hasPrevious && bytes.Compare(previous[:], record.ID[:]) >= 0) {
					return ErrArchiveIndexV2ITree
				}
				if visitLeaf != nil {
					if err := visitLeaf(record); err != nil {
						return err
					}
				}
				previous = record.ID
				hasPrevious = true
				entries++
			}
			leafPages++
			return nil
		}
		if len(page.Children) == 0 || (expectedFirst != nil && page.Children[0].FirstID != *expectedFirst) {
			return ErrArchiveIndexV2ITree
		}
		for _, child := range page.Children {
			if err := walk(child.PageID, page.Level-1, &child.FirstID); err != nil {
				return err
			}
		}
		internalPages++
		return nil
	}
	if err := walk(manifest.Root, rootPage.Level, first); err != nil {
		return ArchiveIndexV2ITree{}, nil, err
	}
	if uint64(len(visited)) != manifest.PageCount || entries != manifest.EntryCount ||
		uint64(rootPage.Level)+1 != uint64(manifest.Depth) {
		return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
	}
	tree.LeafPageCount = leafPages
	tree.InternalPageCount = internalPages
	return tree, visited, nil
}
