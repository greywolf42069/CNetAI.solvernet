package storagebench

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"sort"
	"testing"
)

// buildArchiveIndexV2IBucketedInternalExperiment keeps the production leaf
// update algorithm but groups internal pages independently by the first ChunkID
// nibble. It is an experiment only: the extra internal-page footprint is measured
// against the current globally packed internal levels before any adoption.
func buildArchiveIndexV2IBucketedInternalExperiment(
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
	previous *ArchiveIndexV2ITree,
) (ArchiveIndexV2ITree, error) {
	var leafSource ArchiveIndexV2ITree
	var err error
	if previous == nil {
		leafSource, err = BuildArchiveIndexV2ITree(records, packCount)
	} else {
		leafSource, err = UpdateArchiveIndexV2ITree(*previous, records, packCount)
	}
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}

	tree := ArchiveIndexV2ITree{Pages: make(map[ArchiveIndexV2IPageID][]byte)}
	var buckets [16][]archiveIndexV2INode
	for id, raw := range leafSource.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			return ArchiveIndexV2ITree{}, fmt.Errorf("decode experiment source page: %w", ErrArchiveIndexV2ITree)
		}
		if page.Level != 0 {
			continue
		}
		bucket := int(page.Leaves[0].ID[0] >> 4)
		if int(page.Leaves[len(page.Leaves)-1].ID[0]>>4) != bucket {
			return ArchiveIndexV2ITree{}, fmt.Errorf("leaf crosses prefix bucket: %w", ErrArchiveIndexV2ITree)
		}
		if previous != nil {
			if old, ok := previous.Pages[id]; ok {
				if !bytes.Equal(old, raw) {
					return ArchiveIndexV2ITree{}, fmt.Errorf("leaf page ID collision: %w", ErrArchiveIndexV2ITree)
				}
				tree.ReusedPageCount++
			}
		}
		tree.Pages[id] = raw
		tree.LeafPageCount++
		buckets[bucket] = append(buckets[bucket], archiveIndexV2INode{
			FirstID: page.Leaves[0].ID, PageID: id, Level: 0,
		})
	}
	if tree.LeafPageCount == 0 {
		return ArchiveIndexV2ITree{Pages: make(map[ArchiveIndexV2IPageID][]byte)}, nil
	}

	bucketRoots := make([]archiveIndexV2INode, 0, len(buckets))
	var bucketRootLevel uint8
	for bucket := range buckets {
		nodes := buckets[bucket]
		if len(nodes) == 0 {
			return ArchiveIndexV2ITree{}, fmt.Errorf("empty prefix bucket %d: %w", bucket, ErrArchiveIndexV2ITree)
		}
		sort.Slice(nodes, func(i, j int) bool {
			return bytes.Compare(nodes[i].FirstID[:], nodes[j].FirstID[:]) < 0
		})
		for len(nodes) > 1 {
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
						return ArchiveIndexV2ITree{}, fmt.Errorf("mixed bucket node levels: %w", ErrArchiveIndexV2ITree)
					}
					children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
				}
				page := ArchiveIndexV2IPage{Level: level, Children: children}
				encoded, id, encodeErr := EncodeArchiveIndexV2IPage(page)
				if encodeErr != nil {
					return ArchiveIndexV2ITree{}, encodeErr
				}
				if previous != nil {
					if old, ok := previous.Pages[id]; ok {
						if !bytes.Equal(old, encoded) {
							return ArchiveIndexV2ITree{}, fmt.Errorf("internal page ID collision: %w", ErrArchiveIndexV2ITree)
						}
						tree.ReusedPageCount++
					}
				}
				tree.Pages[id] = encoded
				tree.InternalPageCount++
				next = append(next, archiveIndexV2INode{FirstID: children[0].FirstID, PageID: id, Level: level})
			}
			nodes = next
		}
		if len(nodes) != 1 {
			return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
		}
		if len(bucketRoots) == 0 {
			bucketRootLevel = nodes[0].Level
		} else if nodes[0].Level != bucketRootLevel {
			return ArchiveIndexV2ITree{}, fmt.Errorf("unequal prefix subtree depths: %w", ErrArchiveIndexV2ITree)
		}
		bucketRoots = append(bucketRoots, nodes[0])
	}

	children := make([]ArchiveIndexV2IChild, 0, len(bucketRoots))
	for _, node := range bucketRoots {
		children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
	}
	rootPage := ArchiveIndexV2IPage{Level: bucketRootLevel + 1, Children: children}
	encodedRoot, rootID, err := EncodeArchiveIndexV2IPage(rootPage)
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}
	if previous != nil {
		if old, ok := previous.Pages[rootID]; ok {
			if !bytes.Equal(old, encodedRoot) {
				return ArchiveIndexV2ITree{}, fmt.Errorf("root page ID collision: %w", ErrArchiveIndexV2ITree)
			}
			tree.ReusedPageCount++
		}
	}
	tree.Pages[rootID] = encodedRoot
	tree.InternalPageCount++
	tree.Root = rootID
	tree.EntryCount = leafSource.EntryCount
	tree.Depth = rootPage.Level + 1
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate bucketed internal experiment: %w", err)
	}
	return tree, nil
}

func archiveIndexV2IInternalExperimentFixture(entries int) []ArchiveIndexV2ILeaf {
	records := make([]ArchiveIndexV2ILeaf, entries)
	for i := range records {
		records[i] = ArchiveIndexV2ILeaf{
			ID: ChunkID(sha256.Sum256([]byte(fmt.Sprintf("solvernet-v2i-internal-experiment-base-%08d", i)))),
			PackIndex: uint32(i % 8), Offset: uint64(i) * 128,
			StoredLength: 96, PlainLength: 96,
		}
	}
	return records
}

func archiveIndexV2IInternalExperimentUpdates(base []ArchiveIndexV2ILeaf, buckets []int, perBucket int) []ArchiveIndexV2ILeaf {
	updated := append([]ArchiveIndexV2ILeaf(nil), base...)
	seen := make(map[ChunkID]struct{}, len(base)+len(buckets)*perBucket)
	for _, record := range base {
		seen[record.ID] = struct{}{}
	}
	for _, bucket := range buckets {
		for ordinal := 0; ordinal < perBucket; ordinal++ {
			for nonce := 0; ; nonce++ {
				id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf(
					"solvernet-v2i-internal-experiment-insert-%02x-%02d-%08d", bucket, ordinal, nonce,
				))))
				if int(id[0]>>4) != bucket {
					continue
				}
				if _, exists := seen[id]; exists {
					continue
				}
				seen[id] = struct{}{}
				updated = append(updated, ArchiveIndexV2ILeaf{
					ID: id, PackIndex: 8,
					Offset: uint64(len(base)+bucket*perBucket+ordinal) * 128,
					StoredLength: 96, PlainLength: 96,
				})
				break
			}
		}
	}
	return updated
}

func TestArchiveIndexV2IBucketedInternalExperimentLocalizesOneBucketUpdate(t *testing.T) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	base, err := buildArchiveIndexV2IBucketedInternalExperiment(baseRecords, 8, nil)
	if err != nil {
		t.Fatal(err)
	}
	if base.InternalPageCount != 49 || base.Depth != 4 {
		t.Fatalf("unexpected bucketed base shape: internal=%d depth=%d", base.InternalPageCount, base.Depth)
	}
	updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, []int{0}, 32)
	updated, err := buildArchiveIndexV2IBucketedInternalExperiment(updatedRecords, 9, &base)
	if err != nil {
		t.Fatal(err)
	}
	var newByLevel [8]int
	for id, raw := range updated.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			t.Fatalf("decode updated page: %v", decodeErr)
		}
		if _, reused := base.Pages[id]; !reused {
			newByLevel[page.Level]++
		}
	}
	if newByLevel[1] != 2 || newByLevel[2] != 1 || newByLevel[3] != 1 {
		t.Fatalf("single-bucket update escaped its subtree: new pages by level=%v", newByLevel)
	}
	var newPageCount int
	for _, count := range newByLevel {
		newPageCount += count
	}
	if updated.ReusedPageCount != uint64(len(updated.Pages)-newPageCount) {
		t.Fatalf("reused-page accounting mismatch: reused=%d total=%d new=%d", updated.ReusedPageCount, len(updated.Pages), newPageCount)
	}
}

func BenchmarkArchiveIndexV2IBucketedInternalReuse100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	type scenario struct {
		name string
		buckets []int
		perBucket int
	}
	scenarios := []scenario{
		{name: "one-bucket-first", buckets: []int{0}, perBucket: 32},
		{name: "one-bucket-last", buckets: []int{15}, perBucket: 32},
		{name: "four-bucket-spread", buckets: []int{0, 5, 10, 15}, perBucket: 8},
		{name: "all-buckets-spread", buckets: []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}, perBucket: 2},
	}
	base, err := buildArchiveIndexV2IBucketedInternalExperiment(baseRecords, 8, nil)
	if err != nil {
		b.Fatal(err)
	}
	baseByLevel := [8]uint64{}
	for _, raw := range base.Pages {
		page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || int(page.Level) >= len(baseByLevel) {
			b.Fatalf("decode base page: %v", decodeErr)
		}
		baseByLevel[page.Level]++
	}
	for _, tc := range scenarios {
		b.Run(tc.name, func(b *testing.B) {
			updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, tc.buckets, tc.perBucket)
			b.ReportAllocs()
			b.ResetTimer()
			var newByLevel, reusedByLevel [8]uint64
			var totalPages uint64
			for i := 0; i < b.N; i++ {
				next, updateErr := buildArchiveIndexV2IBucketedInternalExperiment(updatedRecords, 9, &base)
				if updateErr != nil {
					b.Fatal(updateErr)
				}
				newByLevel = [8]uint64{}
				reusedByLevel = [8]uint64{}
				totalPages = uint64(len(next.Pages))
				for id, raw := range next.Pages {
					page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
					if decodeErr != nil || decodedID != id || int(page.Level) >= len(newByLevel) {
						b.Fatalf("decode updated page: %v", decodeErr)
					}
					if _, reused := base.Pages[id]; reused {
						reusedByLevel[page.Level]++
					} else {
						newByLevel[page.Level]++
					}
				}
			}
			var newPages, reusedPages uint64
			for level := range newByLevel {
				newPages += newByLevel[level]
				reusedPages += reusedByLevel[level]
				if baseByLevel[level] != 0 {
					b.ReportMetric(float64(baseByLevel[level]), fmt.Sprintf("base-level-%d-pages", level))
				}
				if newByLevel[level] != 0 {
					b.ReportMetric(float64(newByLevel[level]), fmt.Sprintf("new-level-%d-pages/op", level))
				}
				if reusedByLevel[level] != 0 {
					b.ReportMetric(float64(reusedByLevel[level]), fmt.Sprintf("reused-level-%d-pages/op", level))
				}
			}
			b.ReportMetric(float64(totalPages), "total-pages/op")
			b.ReportMetric(float64(newPages), "new-pages/op")
			b.ReportMetric(float64(reusedPages), "reused-pages/op")
		})
	}
}
