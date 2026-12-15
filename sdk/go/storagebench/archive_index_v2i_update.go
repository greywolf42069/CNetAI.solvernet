package storagebench

import (
	"bytes"
	"fmt"
	"sort"
)

type archiveIndexV2ILeafPage struct {
	id   ArchiveIndexV2IPageID
	page ArchiveIndexV2IPage
	raw  []byte
}

// UpdateArchiveIndexV2ITree applies a complete new location set to an existing
// tree while preserving untouched leaf pages. Changed leaf ranges are replaced
// or split locally; upper levels are rebuilt from the resulting leaf fences.
// The same range-preserving algorithm handles dense small trees and bucketed large trees.
func UpdateArchiveIndexV2ITree(previous ArchiveIndexV2ITree, records []ArchiveIndexV2ILeaf, packCount uint32) (ArchiveIndexV2ITree, error) {
	if previous.Root == (ArchiveIndexV2IPageID{}) {
		return BuildArchiveIndexV2ITree(records, packCount)
	}
	leafTree, nodes, err := updateArchiveIndexV2ILeafPages(previous, records, packCount)
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}
	if len(nodes) == 0 {
		return leafTree, nil
	}
	return buildArchiveIndexV2IInternalLevels(previous, leafTree, nodes, packCount)
}

// updateArchiveIndexV2ILeafPages performs the range-preserving leaf update
// independently of internal-page construction. Experimental internal layouts
// can reuse this exact production leaf algorithm without first rebuilding and
// discarding the global internal levels.
func updateArchiveIndexV2ILeafPages(
	previous ArchiveIndexV2ITree,
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
) (ArchiveIndexV2ITree, []archiveIndexV2INode, error) {
	if err := ValidateArchiveIndexV2ITree(previous, packCount); err != nil {
		return ArchiveIndexV2ITree{}, nil, fmt.Errorf("validate previous incremental tree: %w", err)
	}

	ordered := append([]ArchiveIndexV2ILeaf(nil), records...)
	sort.Slice(ordered, func(i, j int) bool {
		return bytes.Compare(ordered[i].ID[:], ordered[j].ID[:]) < 0
	})
	for i, record := range ordered {
		if record.PackIndex >= packCount || record.StoredLength == 0 || record.PlainLength == 0 ||
			uint64(record.StoredLength) > ^uint64(0)-record.Offset ||
			(i > 0 && ordered[i-1].ID == record.ID) {
			return ArchiveIndexV2ITree{}, nil, ErrArchiveIndexV2ITree
		}
	}
	if len(ordered) == 0 {
		return ArchiveIndexV2ITree{Pages: make(map[ArchiveIndexV2IPageID][]byte)}, nil, nil
	}

	leafPages := make([]archiveIndexV2ILeafPage, 0, previous.LeafPageCount)
	var collect func(ArchiveIndexV2IPageID) error
	collect = func(id ArchiveIndexV2IPageID) error {
		raw, ok := previous.Pages[id]
		if !ok {
			return ErrArchiveIndexV2ITree
		}
		page, decodedID, err := DecodeArchiveIndexV2IPage(raw)
		if err != nil || decodedID != id {
			return ErrArchiveIndexV2ITree
		}
		if page.Level == 0 {
			leafPages = append(leafPages, archiveIndexV2ILeafPage{id: id, page: page, raw: raw})
			return nil
		}
		for _, child := range page.Children {
			if err := collect(child.PageID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := collect(previous.Root); err != nil {
		return ArchiveIndexV2ITree{}, nil, fmt.Errorf("collect previous incremental leaves: %w", err)
	}

	tree := ArchiveIndexV2ITree{Pages: make(map[ArchiveIndexV2IPageID][]byte)}
	nodes := make([]archiveIndexV2INode, 0, len(leafPages)+1)
	addEncodedPage := func(page ArchiveIndexV2IPage) error {
		encoded, id, err := EncodeArchiveIndexV2IPage(page)
		if err != nil {
			return fmt.Errorf("encode updated leaf page: %w", err)
		}
		if old, ok := previous.Pages[id]; ok {
			if !bytes.Equal(old, encoded) {
				return fmt.Errorf("updated leaf page ID collision: %w", ErrArchiveIndexV2ITree)
			}
			tree.ReusedPageCount++
		}
		tree.Pages[id] = encoded
		nodes = append(nodes, archiveIndexV2INode{FirstID: page.Leaves[0].ID, PageID: id})
		tree.LeafPageCount++
		return nil
	}
	addPageSegment := func(segment []ArchiveIndexV2ILeaf) error {
		if len(segment) == 0 {
			return nil
		}
		pageCount := (len(segment) + ArchiveIndexV2ILeafCapacity - 1) / ArchiveIndexV2ILeafCapacity
		perPage := (len(segment) + pageCount - 1) / pageCount
		for start := 0; start < len(segment); start += perPage {
			end := start + perPage
			if end > len(segment) {
				end = len(segment)
			}
			page := ArchiveIndexV2IPage{
				Level: 0,
				Leaves: append([]ArchiveIndexV2ILeaf(nil), segment[start:end]...),
			}
			if err := addEncodedPage(page); err != nil {
				return err
			}
		}
		return nil
	}

	// Preserve any old leaf whose complete key range and records are unchanged.
	// This works for both dense legacy small trees and bucketed large trees:
	// insertions only invalidate the old leaf whose fence range they enter.
	cursor := 0
	for _, oldPage := range leafPages {
		first := oldPage.page.Leaves[0].ID
		last := oldPage.page.Leaves[len(oldPage.page.Leaves)-1].ID
		gapStart := cursor
		for cursor < len(ordered) && bytes.Compare(ordered[cursor].ID[:], first[:]) < 0 {
			cursor++
		}
		if err := addPageSegment(ordered[gapStart:cursor]); err != nil {
			return ArchiveIndexV2ITree{}, nil, fmt.Errorf("add key-gap pages: %w", err)
		}

		pageStart := cursor
		for cursor < len(ordered) && bytes.Compare(ordered[cursor].ID[:], last[:]) <= 0 {
			cursor++
		}
		current := ordered[pageStart:cursor]
		if len(current) == len(oldPage.page.Leaves) {
			same := true
			for i := range current {
				if current[i] != oldPage.page.Leaves[i] {
					same = false
					break
				}
			}
			if same {
				tree.Pages[oldPage.id] = oldPage.raw
				tree.ReusedPageCount++
				nodes = append(nodes, archiveIndexV2INode{FirstID: first, PageID: oldPage.id})
				tree.LeafPageCount++
				continue
			}
		}
		if err := addPageSegment(current); err != nil {
			return ArchiveIndexV2ITree{}, nil, fmt.Errorf("update old leaf range: %w", err)
		}
	}
	if err := addPageSegment(ordered[cursor:]); err != nil {
		return ArchiveIndexV2ITree{}, nil, fmt.Errorf("add trailing key-gap pages: %w", err)
	}

	if len(nodes) == 0 {
		return ArchiveIndexV2ITree{Pages: make(map[ArchiveIndexV2IPageID][]byte)}, nil, nil
	}
	tree.EntryCount = uint64(len(ordered))
	return tree, nodes, nil
}

func buildArchiveIndexV2IInternalLevels(
	previous ArchiveIndexV2ITree,
	tree ArchiveIndexV2ITree,
	nodes []archiveIndexV2INode,
	packCount uint32,
) (ArchiveIndexV2ITree, error) {
	for len(nodes) > 1 {
		if nodes[0].Level == 255 {
			return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
		}
		level := nodes[0].Level + 1
		next := make([]archiveIndexV2INode, 0, (len(nodes)+ArchiveIndexV2IInternalCapacity-1)/ArchiveIndexV2IInternalCapacity)
		for start := 0; start < len(nodes); start += ArchiveIndexV2IInternalCapacity {
			end := start + ArchiveIndexV2IInternalCapacity
			if end > len(nodes) {
				end = len(nodes)
			}
			children := make([]ArchiveIndexV2IChild, 0, end-start)
			for _, node := range nodes[start:end] {
				if node.Level+1 != level {
					return ArchiveIndexV2ITree{}, fmt.Errorf("mixed internal node levels: %w", ErrArchiveIndexV2ITree)
				}
				children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
			}
			page := ArchiveIndexV2IPage{Level: level, Children: children}
			encoded, id, err := EncodeArchiveIndexV2IPage(page)
			if err != nil {
				return ArchiveIndexV2ITree{}, fmt.Errorf("encode incremental internal page: %w", err)
			}
			if old, ok := previous.Pages[id]; ok {
				if !bytes.Equal(old, encoded) {
					return ArchiveIndexV2ITree{}, fmt.Errorf("incremental internal page ID collision: %w", ErrArchiveIndexV2ITree)
				}
				tree.ReusedPageCount++
			}
			tree.Pages[id] = encoded
			next = append(next, archiveIndexV2INode{FirstID: children[0].FirstID, PageID: id, Level: level})
			tree.InternalPageCount++
		}
		nodes = next
	}
	tree.Root = nodes[0].PageID
	tree.Depth = nodes[0].Level + 1
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate updated incremental tree: %w", err)
	}
	return tree, nil
}
