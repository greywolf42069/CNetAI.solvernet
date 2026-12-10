package storagebench

import (
	"bytes"
	"fmt"
	"sort"
)

type archiveIndexV2ILeafPage struct {
	id ArchiveIndexV2IPageID
	page ArchiveIndexV2IPage
	raw []byte
}

// UpdateArchiveIndexV2ITree applies a complete new location set to an existing
// tree while preserving untouched leaf pages. Changed leaf ranges are replaced
// or split locally; upper levels are rebuilt from the resulting leaf fences.
// Small trees and non-bucketed legacy layouts fall back to the canonical builder.
func UpdateArchiveIndexV2ITree(previous ArchiveIndexV2ITree, records []ArchiveIndexV2ILeaf, packCount uint32) (ArchiveIndexV2ITree, error) {
	if previous.Root == (ArchiveIndexV2IPageID{}) || previous.EntryCount < ArchiveIndexV2ILeafCapacity*4 {
		return BuildArchiveIndexV2ITree(records, packCount)
	}
	if err := ValidateArchiveIndexV2ITree(previous, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate previous incremental tree: %w", err)
	}

	ordered := append([]ArchiveIndexV2ILeaf(nil), records...)
	sort.Slice(ordered, func(i, j int) bool {
		return bytes.Compare(ordered[i].ID[:], ordered[j].ID[:]) < 0
	})
	for i, record := range ordered {
		if record.PackIndex >= packCount || record.StoredLength == 0 || record.PlainLength == 0 ||
			uint64(record.StoredLength) > ^uint64(0)-record.Offset ||
			(i > 0 && ordered[i-1].ID == record.ID) {
			return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
		}
	}
	if len(ordered) == 0 {
		return ArchiveIndexV2ITree{Pages:make(map[ArchiveIndexV2IPageID][]byte)}, nil
	}

	leafPages := make([]archiveIndexV2ILeafPage, 0, previous.LeafPageCount)
	var collect func(ArchiveIndexV2IPageID) error
	collect = func(id ArchiveIndexV2IPageID) error {
		raw, ok := previous.Pages[id]
		if !ok { return ErrArchiveIndexV2ITree }
		page, decodedID, err := DecodeArchiveIndexV2IPage(raw)
		if err != nil || decodedID != id { return ErrArchiveIndexV2ITree }
		if page.Level == 0 {
			bucket := page.Leaves[0].ID[0] >> 4
			for _, leaf := range page.Leaves {
				if leaf.ID[0]>>4 != bucket { return ErrArchiveIndexV2ITree }
			}
			leafPages = append(leafPages, archiveIndexV2ILeafPage{id:id, page:page, raw:raw})
			return nil
		}
		for _, child := range page.Children {
			if err := collect(child.PageID); err != nil { return err }
		}
		return nil
	}
	if err := collect(previous.Root); err != nil { return ArchiveIndexV2ITree{}, fmt.Errorf("collect previous incremental leaves: %w", err) }

	oldByBucket := [16][]archiveIndexV2ILeafPage{}
	for _, page := range leafPages {
		bucket := page.page.Leaves[0].ID[0] >> 4
		oldByBucket[bucket] = append(oldByBucket[bucket], page)
	}

	tree := ArchiveIndexV2ITree{Pages:make(map[ArchiveIndexV2IPageID][]byte)}
	nodes := make([]archiveIndexV2INode, 0, len(leafPages)+16)
	addEncodedPage := func(page ArchiveIndexV2IPage) error {
		encoded, id, err := EncodeArchiveIndexV2IPage(page)
		if err != nil { return fmt.Errorf("encode updated leaf page: %w", err) }
		if old, ok := previous.Pages[id]; ok {
			if !bytes.Equal(old, encoded) { return fmt.Errorf("updated leaf page ID collision: %w", ErrArchiveIndexV2ITree) }
			tree.ReusedPageCount++
		}
		tree.Pages[id] = encoded
		nodes = append(nodes, archiveIndexV2INode{FirstID:page.Leaves[0].ID, PageID:id})
		tree.LeafPageCount++
		return nil
	}
	addPageSegment := func(segment []ArchiveIndexV2ILeaf) error {
		if len(segment) == 0 { return nil }
		pageCount := (len(segment)+ArchiveIndexV2ILeafCapacity-1)/ArchiveIndexV2ILeafCapacity
		perPage := (len(segment)+pageCount-1)/pageCount
		for start := 0; start < len(segment); start += perPage {
			end := start+perPage
			if end > len(segment) { end = len(segment) }
			page := ArchiveIndexV2IPage{Level:0, Leaves:append([]ArchiveIndexV2ILeaf(nil), segment[start:end]...)}
			if err := addEncodedPage(page); err != nil { return err }
		}
		return nil
	}

	recordStart := 0
	for bucket := 0; bucket < 16; bucket++ {
		recordEnd := recordStart
		for recordEnd < len(ordered) && ordered[recordEnd].ID[0]>>4 == byte(bucket) {
			recordEnd++
		}
		bucketRecords := ordered[recordStart:recordEnd]
		recordStart = recordEnd
		oldPages := oldByBucket[bucket]
		if len(oldPages) == 0 {
			if err := addPageSegment(bucketRecords); err != nil { return ArchiveIndexV2ITree{}, fmt.Errorf("add new bucket %d leaves: %w", bucket, err) }
			continue
		}

		cursor := 0
		for _, oldPage := range oldPages {
			first := oldPage.page.Leaves[0].ID
			last := oldPage.page.Leaves[len(oldPage.page.Leaves)-1].ID
			// New keys in the keyspace gap before this old page become their
			// own immutable pages, leaving both neighboring pages untouched.
			gapStart := cursor
			for cursor < len(bucketRecords) && bytes.Compare(bucketRecords[cursor].ID[:], first[:]) < 0 {
				cursor++
			}
			if err := addPageSegment(bucketRecords[gapStart:cursor]); err != nil {
				return ArchiveIndexV2ITree{}, fmt.Errorf("add gap pages in bucket %d: %w", bucket, err)
			}

			pageStart := cursor
			for cursor < len(bucketRecords) && bytes.Compare(bucketRecords[cursor].ID[:], last[:]) <= 0 {
				cursor++
			}
			current := bucketRecords[pageStart:cursor]
			if len(current) == len(oldPage.page.Leaves) {
				same := true
				for i := range current {
					if current[i] != oldPage.page.Leaves[i] { same = false; break }
				}
				if same {
					tree.Pages[oldPage.id] = oldPage.raw
					tree.ReusedPageCount++
					nodes = append(nodes, archiveIndexV2INode{
						FirstID:oldPage.page.Leaves[0].ID, PageID:oldPage.id,
					})
					tree.LeafPageCount++
					continue
				}
			}
			if err := addPageSegment(current); err != nil { return ArchiveIndexV2ITree{}, fmt.Errorf("update old leaf page in bucket %d: %w", bucket, err) }
		}
		if err := addPageSegment(bucketRecords[cursor:]); err != nil {
			return ArchiveIndexV2ITree{}, fmt.Errorf("add trailing bucket %d pages: %w", bucket, err)
		}
	}

	if recordStart != len(ordered) { return ArchiveIndexV2ITree{}, fmt.Errorf("incremental bucket scan left %d records: %w", len(ordered)-recordStart, ErrArchiveIndexV2ITree) }
	if len(nodes) == 0 {
		return ArchiveIndexV2ITree{Pages:make(map[ArchiveIndexV2IPageID][]byte)}, nil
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
				if node.Level+1 != level { return ArchiveIndexV2ITree{}, fmt.Errorf("mixed internal node levels: %w", ErrArchiveIndexV2ITree) }
				children = append(children, ArchiveIndexV2IChild{FirstID:node.FirstID, PageID:node.PageID})
			}
			page := ArchiveIndexV2IPage{Level:level, Children:children}
			encoded, id, err := EncodeArchiveIndexV2IPage(page)
			if err != nil { return ArchiveIndexV2ITree{}, fmt.Errorf("encode incremental internal page: %w", err) }
			if old, ok := previous.Pages[id]; ok {
				if !bytes.Equal(old, encoded) { return ArchiveIndexV2ITree{}, fmt.Errorf("incremental internal page ID collision: %w", ErrArchiveIndexV2ITree) }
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
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate updated incremental tree: %w", err)
	}
	return tree, nil
}
