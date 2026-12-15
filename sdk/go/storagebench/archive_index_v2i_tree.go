package storagebench

import (
	"bytes"
	"errors"
	"sort"
)

var ErrArchiveIndexV2ITree = errors.New("invalid content-addressed archive index V2I tree")

type ArchiveIndexV2ITree struct {
	Root ArchiveIndexV2IPageID
	Pages map[ArchiveIndexV2IPageID][]byte
	// ReachablePageIDs is populated by disk-backed validation; in-memory
	// builders keep the encoded page map in Pages instead.
	ReachablePageIDs map[ArchiveIndexV2IPageID]struct{}
	EntryCount uint64
	LeafPageCount uint64
	InternalPageCount uint64
	Depth uint8
	ReusedPageCount uint64
}

type archiveIndexV2INode struct {
	FirstID ChunkID
	PageID ArchiveIndexV2IPageID
	Level uint8
}

// BuildArchiveIndexV2ITree deterministically builds immutable content-addressed
// pages. Input order is normalized by ChunkID; duplicate IDs and invalid pack
// dictionary references are rejected. An empty tree has the distinguished zero root.
func BuildArchiveIndexV2ITree(records []ArchiveIndexV2ILeaf, packCount uint32, previous ...map[ArchiveIndexV2IPageID][]byte) (ArchiveIndexV2ITree, error) {
	if len(previous) > 1 { return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree }
	var prior map[ArchiveIndexV2IPageID][]byte
	if len(previous) == 1 { prior = previous[0] }
	return buildArchiveIndexV2ITreeWithLeafTarget(records, packCount, prior, ArchiveIndexV2ILeafCapacity)
}

// buildArchiveIndexV2ITreeWithLeafTarget is an experiment hook for measuring
// the persistence/reuse trade-off of underfilled 4 KiB leaf pages. Production
// callers continue to use the full-capacity default until replay supports a change.
func buildArchiveIndexV2ITreeWithLeafTarget(records []ArchiveIndexV2ILeaf, packCount uint32, prior map[ArchiveIndexV2IPageID][]byte, leafTarget int) (ArchiveIndexV2ITree, error) {
	tree := ArchiveIndexV2ITree{Pages:make(map[ArchiveIndexV2IPageID][]byte)}
	if leafTarget <= 0 || leafTarget > ArchiveIndexV2ILeafCapacity { return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree }
	if len(records) == 0 { return tree, nil }
	ordered := append([]ArchiveIndexV2ILeaf(nil), records...)
	sort.Slice(ordered, func(i,j int) bool { return bytes.Compare(ordered[i].ID[:], ordered[j].ID[:]) < 0 })
	for i, record := range ordered {
		if record.PackIndex >= packCount || record.StoredLength == 0 || record.PlainLength == 0 ||
			uint64(record.StoredLength) > ^uint64(0)-record.Offset ||
			(i > 0 && ordered[i-1].ID == record.ID) {
			return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
		}
	}
	nodes := make([]archiveIndexV2INode, 0, (len(ordered)+ArchiveIndexV2ILeafCapacity-1)/ArchiveIndexV2ILeafCapacity)
	appendLeafPages := func(start, end int) error {
		for pageStart := start; pageStart < end; pageStart += leafTarget {
			pageEnd := pageStart + leafTarget
			if pageEnd > end { pageEnd = end }
			page := ArchiveIndexV2IPage{Level:0, Leaves:append([]ArchiveIndexV2ILeaf(nil), ordered[pageStart:pageEnd]...)}
			encoded, id, err := EncodeArchiveIndexV2IPage(page)
			if err != nil { return err }
			if old, ok := prior[id]; ok {
				if !bytes.Equal(old, encoded) { return ErrArchiveIndexV2ITree }
				tree.ReusedPageCount++
			}
			tree.Pages[id] = encoded
			nodes = append(nodes, archiveIndexV2INode{FirstID:page.Leaves[0].ID, PageID:id})
			tree.LeafPageCount++
		}
		return nil
	}
	// For larger indexes, group leaves by the high nibble of ChunkID before
	// filling pages. This keeps insertions/deletions local to one of 16 stable
	// key ranges instead of shifting every later fixed-capacity leaf page.
	// Small trees retain dense global packing to avoid one mostly-empty page
	// per bucket overwhelming their metadata footprint.
	if len(ordered) < ArchiveIndexV2ILeafCapacity*4 {
		if err := appendLeafPages(0, len(ordered)); err != nil { return ArchiveIndexV2ITree{}, err }
	} else {
		for start := 0; start < len(ordered); {
			bucket := ordered[start].ID[0] >> 4
			end := start + 1
			for end < len(ordered) && ordered[end].ID[0]>>4 == bucket { end++ }
			if err := appendLeafPages(start, end); err != nil { return ArchiveIndexV2ITree{}, err }
			start = end
		}
	}
	for len(nodes) > 1 {
		if nodes[0].Level == 255 { return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree }
		level := nodes[0].Level+1
		next := make([]archiveIndexV2INode, 0, (len(nodes)+ArchiveIndexV2IInternalCapacity-1)/ArchiveIndexV2IInternalCapacity)
		for start := 0; start < len(nodes); start += ArchiveIndexV2IInternalCapacity {
			end := start+ArchiveIndexV2IInternalCapacity
			if end > len(nodes) { end = len(nodes) }
			children := make([]ArchiveIndexV2IChild, 0, end-start)
			for _, node := range nodes[start:end] {
				if node.Level+1 != level { return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree }
				children = append(children, ArchiveIndexV2IChild{FirstID:node.FirstID, PageID:node.PageID})
			}
			page := ArchiveIndexV2IPage{Level:level, Children:children}
			encoded, id, err := EncodeArchiveIndexV2IPage(page)
			if err != nil { return ArchiveIndexV2ITree{}, err }
			if old, ok := prior[id]; ok {
				if !bytes.Equal(old, encoded) { return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree }
				tree.ReusedPageCount++
			}
			tree.Pages[id] = encoded
			next = append(next, archiveIndexV2INode{FirstID:children[0].FirstID, PageID:id, Level:level})
			tree.InternalPageCount++
		}
		nodes = next
	}
	tree.Root = nodes[0].PageID
	tree.EntryCount = uint64(len(ordered))
	tree.Depth = nodes[0].Level+1
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil { return ArchiveIndexV2ITree{}, err }
	return tree, nil
}

// ValidateArchiveIndexV2ITree verifies every content address, level transition,
// exact child fence, global key ordering, dictionary bound, and page reachability.
func ValidateArchiveIndexV2ITree(tree ArchiveIndexV2ITree, packCount uint32) error {
	if tree.Root == (ArchiveIndexV2IPageID{}) {
		if len(tree.Pages) != 0 || tree.EntryCount != 0 || tree.LeafPageCount != 0 || tree.InternalPageCount != 0 || tree.Depth != 0 {
			return ErrArchiveIndexV2ITree
		}
		return nil
	}
	visited := make(map[ArchiveIndexV2IPageID]struct{}, len(tree.Pages))
	var entries, leaves, internals uint64
	var previous ChunkID
	hasPrevious := false
	var walk func(ArchiveIndexV2IPageID, uint8, *ChunkID) error
	walk = func(id ArchiveIndexV2IPageID, expectedLevel uint8, expectedFirst *ChunkID) error {
		if id == (ArchiveIndexV2IPageID{}) { return ErrArchiveIndexV2ITree }
		if _, exists := visited[id]; exists { return ErrArchiveIndexV2ITree }
		encoded, ok := tree.Pages[id]
		if !ok { return ErrArchiveIndexV2ITree }
		page, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
		if err != nil || decodedID != id || page.Level != expectedLevel { return ErrArchiveIndexV2ITree }
		visited[id] = struct{}{}
		if page.Level == 0 {
			if len(page.Leaves) == 0 || (expectedFirst != nil && page.Leaves[0].ID != *expectedFirst) { return ErrArchiveIndexV2ITree }
			for _, record := range page.Leaves {
				if record.PackIndex >= packCount || (hasPrevious && bytes.Compare(previous[:], record.ID[:]) >= 0) { return ErrArchiveIndexV2ITree }
				previous = record.ID
				hasPrevious = true
				entries++
			}
			leaves++
			return nil
		}
		if len(page.Children) == 0 || (expectedFirst != nil && page.Children[0].FirstID != *expectedFirst) { return ErrArchiveIndexV2ITree }
		for _, child := range page.Children {
			if err := walk(child.PageID, page.Level-1, &child.FirstID); err != nil { return err }
		}
		internals++
		return nil
	}
	rootBytes := tree.Pages[tree.Root]
	root, rootID, err := DecodeArchiveIndexV2IPage(rootBytes)
	if err != nil || rootID != tree.Root { return ErrArchiveIndexV2ITree }
	var first *ChunkID
	if root.Level == 0 {
		if len(root.Leaves) == 0 { return ErrArchiveIndexV2ITree }
		first = &root.Leaves[0].ID
	} else {
		if len(root.Children) == 0 { return ErrArchiveIndexV2ITree }
		first = &root.Children[0].FirstID
	}
	if err := walk(tree.Root, root.Level, first); err != nil { return err }
	if len(visited) != len(tree.Pages) || entries != tree.EntryCount || leaves != tree.LeafPageCount ||
		internals != tree.InternalPageCount || uint64(root.Level)+1 != uint64(tree.Depth) {
		return ErrArchiveIndexV2ITree
	}
	return nil
}
