package storagebench

import (
	"bytes"
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"testing"
)

// buildArchiveIndexV2IBucketedInternalExperiment keeps the production leaf
// update algorithm but groups internal pages independently by a stable high-bit
// ChunkID prefix. It is an experiment only: the extra internal-page footprint is
// measured against globally packed internal levels before any adoption.
func buildArchiveIndexV2IBucketedInternalExperiment(
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
	previous *ArchiveIndexV2ITree,
	prefixBits uint8,
) (ArchiveIndexV2ITree, error) {
	if prefixBits < 2 || prefixBits > 4 {
		return ArchiveIndexV2ITree{}, fmt.Errorf("unsupported internal prefix width %d", prefixBits)
	}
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
	buckets := make([][]archiveIndexV2INode, 1<<prefixBits)
	for id, raw := range leafSource.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			return ArchiveIndexV2ITree{}, fmt.Errorf("decode experiment source page: %w", ErrArchiveIndexV2ITree)
		}
		if page.Level != 0 {
			continue
		}
		bucket := int(page.Leaves[0].ID[0] >> (8 - prefixBits))
		if int(page.Leaves[len(page.Leaves)-1].ID[0]>>(8-prefixBits)) != bucket {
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
			ID: ChunkID(sha256.Sum256([]byte(fmt.Sprintf("solvernet-v2i-internal-reuse-base-%08d", i)))),
			PackIndex: uint32(i % 8), Offset: uint64(i) * 128,
			StoredLength: 96, PlainLength: 96,
		}
	}
	return records
}

func archiveIndexV2IInternalExperimentUpdates(base []ArchiveIndexV2ILeaf, buckets []int, perBucket int, prefixBits uint8) []ArchiveIndexV2ILeaf {
	updated := append([]ArchiveIndexV2ILeaf(nil), base...)
	seen := make(map[ChunkID]struct{}, len(base)+len(buckets)*perBucket)
	for _, record := range base {
		seen[record.ID] = struct{}{}
	}
	for _, bucket := range buckets {
		for ordinal := 0; ordinal < perBucket; ordinal++ {
			for nonce := 0; ; nonce++ {
				id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf(
					"solvernet-v2i-internal-reuse-insert-%02x-%02d-%08d", bucket, ordinal, nonce,
				))))
				if int(id[0]>>(8-prefixBits)) != bucket {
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
	for _, prefixBits := range []uint8{2, 3, 4} {
		base, err := buildArchiveIndexV2IBucketedInternalExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			t.Fatalf("prefix-%d base: %v", prefixBits, err)
		}
		root, _, err := DecodeArchiveIndexV2IPage(base.Pages[base.Root])
		if err != nil || len(root.Children) != 1<<prefixBits {
			t.Fatalf("prefix-%d root shape: children=%d err=%v", prefixBits, len(root.Children), err)
		}
		updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, []int{0}, 32, prefixBits)
		updated, err := buildArchiveIndexV2IBucketedInternalExperiment(updatedRecords, 9, &base, prefixBits)
		if err != nil {
			t.Fatalf("prefix-%d update: %v", prefixBits, err)
		}
		updatedRoot, _, err := DecodeArchiveIndexV2IPage(updated.Pages[updated.Root])
		if err != nil || len(updatedRoot.Children) != len(root.Children) {
			t.Fatalf("prefix-%d updated root shape: children=%d err=%v", prefixBits, len(updatedRoot.Children), err)
		}
		var newByLevel [8]int
		for id, raw := range updated.Pages {
			page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil || decodedID != id {
				t.Fatalf("prefix-%d decode updated page: %v", prefixBits, decodeErr)
			}
			if _, reused := base.Pages[id]; !reused {
				newByLevel[page.Level]++
			}
		}
		var newInternal int
		var newPageCount int
		for level, count := range newByLevel {
			newPageCount += count
			if level > 0 {
				newInternal += count
			}
		}
		if newInternal >= 23 {
			t.Fatalf("prefix-%d failed to localize internal pages: new-by-level=%v", prefixBits, newByLevel)
		}
		if updated.ReusedPageCount != uint64(len(updated.Pages)-newPageCount) {
			t.Fatalf("prefix-%d reused-page accounting mismatch: reused=%d total=%d new=%d",
				prefixBits, updated.ReusedPageCount, len(updated.Pages), newPageCount)
		}
		for bucket := 1; bucket < len(root.Children); bucket++ {
			if root.Children[bucket].PageID != updatedRoot.Children[bucket].PageID {
				t.Fatalf("prefix-%d update changed untouched bucket %d", prefixBits, bucket)
			}
		}
	}
}

func BenchmarkArchiveIndexV2IBucketedInternalReuse100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	for _, prefixBits := range []uint8{2, 3, 4} {
		bucketCount := 1 << prefixBits
		base, err := buildArchiveIndexV2IBucketedInternalExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			b.Fatal(err)
		}
		baseByLevel := [8]uint64{}
		for _, raw := range base.Pages {
			page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil || int(page.Level) >= len(baseByLevel) {
				b.Fatalf("prefix-%d decode base page: %v", prefixBits, decodeErr)
			}
			baseByLevel[page.Level]++
		}
		spreadCount := bucketCount
		if spreadCount > 4 {
			spreadCount = 4
		}
		spreadBuckets := make([]int, 0, spreadCount)
		for i := 0; i < spreadCount; i++ {
			bucket := 0
			if spreadCount > 1 {
				bucket = i * (bucketCount - 1) / (spreadCount - 1)
			}
			spreadBuckets = append(spreadBuckets, bucket)
		}
		allBuckets := make([]int, bucketCount)
		for i := range allBuckets {
			allBuckets[i] = i
		}
		type scenario struct {
			name string
			buckets []int
			perBucket int
		}
		scenarios := []scenario{
			{name: "one-prefix-first", buckets: []int{0}, perBucket: 32},
			{name: "one-prefix-last", buckets: []int{bucketCount - 1}, perBucket: 32},
			{name: "spread-four-prefixes", buckets: spreadBuckets, perBucket: 32 / spreadCount},
		}
		if bucketCount > 4 {
			scenarios = append(scenarios, scenario{
				name: "all-prefixes", buckets: allBuckets, perBucket: 32 / bucketCount,
			})
		}
		for _, tc := range scenarios {
			b.Run(fmt.Sprintf("prefix-%d/%s", prefixBits, tc.name), func(b *testing.B) {
				updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, tc.buckets, tc.perBucket, prefixBits)
				b.ReportAllocs()
				b.ResetTimer()
				var newByLevel, reusedByLevel [8]uint64
				var totalPages uint64
				for i := 0; i < b.N; i++ {
					next, updateErr := buildArchiveIndexV2IBucketedInternalExperiment(updatedRecords, 9, &base, prefixBits)
					if updateErr != nil {
						b.Fatal(updateErr)
					}
					newByLevel = [8]uint64{}
					reusedByLevel = [8]uint64{}
					totalPages = uint64(len(next.Pages))
					for id, raw := range next.Pages {
						page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
						if decodeErr != nil || decodedID != id || int(page.Level) >= len(newByLevel) {
							b.Fatalf("prefix-%d decode updated page: %v", prefixBits, decodeErr)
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
}

func archiveIndexV2IInternalExperimentUpdatesGeneration(
	base []ArchiveIndexV2ILeaf,
	buckets []int,
	perBucket int,
	prefixBits uint8,
	generation int,
) []ArchiveIndexV2ILeaf {
	updated := append([]ArchiveIndexV2ILeaf(nil), base...)
	seen := make(map[ChunkID]struct{}, len(base)+len(buckets)*perBucket)
	for _, record := range base {
		seen[record.ID] = struct{}{}
	}
	for _, bucket := range buckets {
		for ordinal := 0; ordinal < perBucket; ordinal++ {
			for nonce := 0; ; nonce++ {
				id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf(
					"solvernet-v2i-internal-reuse-generation-%02d-%02x-%02d-%08d",
					generation, bucket, ordinal, nonce,
				))))
				if int(id[0]>>(8-prefixBits)) != bucket {
					continue
				}
				if _, exists := seen[id]; exists {
					continue
				}
				seen[id] = struct{}{}
				updated = append(updated, ArchiveIndexV2ILeaf{
					ID: id, PackIndex: 8,
					Offset: uint64(len(base)+generation*bucket*perBucket+ordinal) * 128,
					StoredLength: 96, PlainLength: 96,
				})
				break
			}
		}
	}
	return updated
}

// BenchmarkArchiveIndexV2IInternalReuseRepeated5Generations100k measures the
// cumulative immutable page-store writes, not just predecessor-tree reuse. A
// page ID written by any earlier generation is counted once, even if it later
// leaves the reachable tree. This exposes the amortization cost of extra prefix
// roots across realistic multi-generation update sequences.
func BenchmarkArchiveIndexV2IInternalReuseRepeated5Generations100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	for _, prefixBits := range []uint8{2, 3, 4} {
		bucketCount := 1 << prefixBits
		type scenario struct {
			name string
			bucketsForGeneration func(int) []int
			perBucket int
		}
		spreadCount := bucketCount
		if spreadCount > 4 {
			spreadCount = 4
		}
		spreadBuckets := make([]int, spreadCount)
		for i := range spreadBuckets {
			spreadBuckets[i] = i * (bucketCount - 1) / max(1, spreadCount-1)
		}
		allBuckets := make([]int, bucketCount)
		for i := range allBuckets {
			allBuckets[i] = i
		}
		scenarios := []scenario{
			{
				name: "rotating-one-prefix",
				bucketsForGeneration: func(generation int) []int { return []int{(generation - 1) % bucketCount} },
				perBucket: 32,
			},
			{
				name: "spread-four-prefixes",
				bucketsForGeneration: func(generation int) []int {
					out := make([]int, len(spreadBuckets))
					for i, bucket := range spreadBuckets {
						out[i] = (bucket + generation - 1) % bucketCount
					}
					return out
				},
				perBucket: 32 / spreadCount,
			},
		}
		if bucketCount > 4 {
			scenarios = append(scenarios, scenario{
				name: "all-prefixes",
				bucketsForGeneration: func(int) []int { return allBuckets },
				perBucket: 32 / bucketCount,
			})
		}

		globalBase, err := BuildArchiveIndexV2ITree(baseRecords, 8)
		if err != nil {
			b.Fatal(err)
		}
		prefixBase, err := buildArchiveIndexV2IBucketedInternalExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			b.Fatal(err)
		}
		flatRootBase, err := buildArchiveIndexV2IStableInternalFlatRootExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			b.Fatal(err)
		}
		globalBasePageBytes, prefixBasePageBytes, flatRootBasePageBytes := uint64(0), uint64(0), uint64(0)
		for _, raw := range globalBase.Pages {
			stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
			if encodeErr != nil { b.Fatal(encodeErr) }
			globalBasePageBytes += uint64(len(stored))
		}
		for _, raw := range prefixBase.Pages {
			stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
			if encodeErr != nil { b.Fatal(encodeErr) }
			prefixBasePageBytes += uint64(len(stored))
		}
		for _, raw := range flatRootBase.Pages {
			stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
			if encodeErr != nil { b.Fatal(encodeErr) }
			flatRootBasePageBytes += uint64(len(stored))
		}
		for _, tc := range scenarios {
			recordsByGeneration := make([][]ArchiveIndexV2ILeaf, 5)
			records := baseRecords
			for generation := 1; generation <= 5; generation++ {
				records = archiveIndexV2IInternalExperimentUpdatesGeneration(
					records, tc.bucketsForGeneration(generation), tc.perBucket, prefixBits, generation,
				)
				recordsByGeneration[generation-1] = records
			}
			for _, layout := range []string{"global", "prefix", "flat-root"} {
				b.Run(fmt.Sprintf("prefix-%d/%s/%s", prefixBits, tc.name, layout), func(b *testing.B) {
					base := globalBase
					basePageBytes := globalBasePageBytes
					if layout == "prefix" {
						base = prefixBase
						basePageBytes = prefixBasePageBytes
					} else if layout == "flat-root" {
						base = flatRootBase
						basePageBytes = flatRootBasePageBytes
					}
					b.ReportAllocs()
					b.ResetTimer()
					var totalNewPages, totalNewBytes, totalNewInternalPages, totalNewLeafPages uint64
					var finalReachable, totalPublished uint64
					for iteration := 0; iteration < b.N; iteration++ {
						previous := base
						published := make(map[ArchiveIndexV2IPageID]struct{}, len(base.Pages)*2)
						for id := range base.Pages {
							published[id] = struct{}{}
						}
						totalNewPages, totalNewBytes = 0, 0
						totalNewInternalPages, totalNewLeafPages = 0, 0
						for generation, nextRecords := range recordsByGeneration {
							var next ArchiveIndexV2ITree
							var updateErr error
							if layout == "global" {
								next, updateErr = UpdateArchiveIndexV2ITree(previous, nextRecords, 9)
							} else if layout == "prefix" {
								next, updateErr = buildArchiveIndexV2IBucketedInternalExperiment(
									nextRecords, 9, &previous, prefixBits,
								)
							} else {
								next, updateErr = buildArchiveIndexV2IStableInternalFlatRootExperiment(
									nextRecords, 9, &previous, prefixBits,
								)
							}
							if updateErr != nil {
								b.Fatalf("generation %d: %v", generation+1, updateErr)
							}
							for id, raw := range next.Pages {
								if _, alreadyPublished := published[id]; alreadyPublished {
									continue
								}
								stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
								if encodeErr != nil {
									b.Fatal(encodeErr)
								}
								page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
								if decodeErr != nil || decodedID != id {
									b.Fatalf("generation %d invalid new page: %v", generation+1, decodeErr)
								}
								totalNewPages++
								totalNewBytes += uint64(len(stored))
								if page.Level == 0 {
									totalNewLeafPages++
								} else {
									totalNewInternalPages++
								}
								published[id] = struct{}{}
							}
							previous = next
						}
						finalReachable = uint64(len(previous.Pages))
						totalPublished = uint64(len(published))
					}
					b.ReportMetric(float64(len(base.Pages)), "base-pages/op")
					b.ReportMetric(float64(basePageBytes), "base-page-B/op")
					b.ReportMetric(float64(totalNewPages), "five-gen-new-pages/op")
					b.ReportMetric(float64(totalNewBytes), "five-gen-new-page-B/op")
					b.ReportMetric(float64(basePageBytes+totalNewBytes), "total-published-page-B/op")
					b.ReportMetric(float64(totalNewLeafPages), "five-gen-new-leaf-pages/op")
					b.ReportMetric(float64(totalNewInternalPages), "five-gen-new-internal-pages/op")
					b.ReportMetric(float64(finalReachable), "final-reachable-pages/op")
					b.ReportMetric(float64(totalPublished), "total-published-pages/op")
				})
			}
		}
	}
}

func archiveIndexV2IExperimentRangePageCount(
	tree ArchiveIndexV2ITree,
	start, end ChunkID,
) (uint64, uint64, error) {
	var pagesRead, recordsRead uint64
	var walk func(ArchiveIndexV2IPageID) error
	walk = func(id ArchiveIndexV2IPageID) error {
		raw, ok := tree.Pages[id]
		if !ok {
			return ErrArchiveIndexV2ITree
		}
		page, decodedID, err := DecodeArchiveIndexV2IPage(raw)
		if err != nil || decodedID != id {
			return ErrArchiveIndexV2ITree
		}
		pagesRead++
		if page.Level == 0 {
			for _, leaf := range page.Leaves {
				if bytes.Compare(leaf.ID[:], start[:]) >= 0 && bytes.Compare(leaf.ID[:], end[:]) <= 0 {
					recordsRead++
				}
			}
			return nil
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
			if err := walk(child.PageID); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(tree.Root); err != nil {
		return 0, 0, err
	}
	return pagesRead, recordsRead, nil
}

// BenchmarkArchiveIndexV2IInternalLayoutReadAmplification compares the page
// count touched by point lookups and bounded ranges after adding stable prefix
// subtrees. The extra tree level is measured explicitly rather than treating
// write savings as free.
func BenchmarkArchiveIndexV2IInternalLayoutReadAmplification100k(b *testing.B) {
	records := archiveIndexV2IInternalExperimentFixture(100000)
	sortedRecords := append([]ArchiveIndexV2ILeaf(nil), records...)
	sort.Slice(sortedRecords, func(i, j int) bool {
		return bytes.Compare(sortedRecords[i].ID[:], sortedRecords[j].ID[:]) < 0
	})
	globalTree, err := BuildArchiveIndexV2ITree(records, 8)
	if err != nil {
		b.Fatal(err)
	}
	type layout struct {
		name string
		tree ArchiveIndexV2ITree
	}
	layouts := []layout{{name: "global", tree: globalTree}}
	for _, prefixBits := range []uint8{2, 3, 4} {
		tree, buildErr := buildArchiveIndexV2IBucketedInternalExperiment(records, 8, nil, prefixBits)
		if buildErr != nil {
			b.Fatal(buildErr)
		}
		layouts = append(layouts, layout{
			name: fmt.Sprintf("prefix-%d", prefixBits),
			tree: tree,
		})
	}
	for _, prefixBits := range []uint8{2, 3, 4} {
		tree, buildErr := buildArchiveIndexV2IStableInternalFlatRootExperiment(records, 8, nil, prefixBits)
		if buildErr != nil {
			b.Fatal(buildErr)
		}
		layouts = append(layouts, layout{
			name: fmt.Sprintf("flat-root-prefix-%d", prefixBits),
			tree: tree,
		})
	}
	pointIDs := make([]ChunkID, 256)
	for i := range pointIDs {
		pointIDs[i] = sortedRecords[i*len(sortedRecords)/len(pointIDs)].ID
	}
	type keyRange struct {
		name string
		start ChunkID
		end ChunkID
	}
	ranges := []keyRange{
		{name: "one-key", start: sortedRecords[1000].ID, end: sortedRecords[1000].ID},
		{name: "32-keys", start: sortedRecords[1000].ID, end: sortedRecords[1031].ID},
		{name: "1024-keys", start: sortedRecords[1000].ID, end: sortedRecords[2023].ID},
		{name: "full-tree", start: sortedRecords[0].ID, end: sortedRecords[len(sortedRecords)-1].ID},
	}
	for _, current := range layouts {
		b.Run(current.name+"/point", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var totalPageReads uint64
			for i := 0; i < b.N; i++ {
				for _, id := range pointIDs {
					_, lookupErr := LookupArchiveIndexV2IPageReader(current.tree.Root, id, func(pageID ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error) {
						raw, ok := current.tree.Pages[pageID]
						if !ok {
							return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
						}
						page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
						if decodeErr != nil || decodedID != pageID {
							return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
						}
						totalPageReads++
						return page, nil
					})
					if lookupErr != nil {
						b.Fatal(lookupErr)
					}
				}
			}
			b.ReportMetric(float64(current.tree.Depth), "tree-depth")
			b.ReportMetric(float64(totalPageReads)/float64(b.N*len(pointIDs)), "pages-read/op")
		})
		for _, rg := range ranges {
			b.Run(current.name+"/range-"+rg.name, func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				var totalPageReads, totalRecords uint64
				for i := 0; i < b.N; i++ {
					pageReads, recordsRead, readErr := archiveIndexV2IExperimentRangePageCount(current.tree, rg.start, rg.end)
					if readErr != nil {
						b.Fatal(readErr)
					}
					totalPageReads += pageReads
					totalRecords += recordsRead
				}
				b.ReportMetric(float64(current.tree.Depth), "tree-depth")
				b.ReportMetric(float64(totalPageReads)/float64(b.N), "pages-read/op")
				b.ReportMetric(float64(totalRecords)/float64(b.N), "records/op")
			})
		}
	}
}

type archiveIndexV2IExperimentCacheEntry struct {
	id ArchiveIndexV2IPageID
	page ArchiveIndexV2IPage
}

func archiveIndexV2IExperimentCachedLookup(
	tree ArchiveIndexV2ITree,
	id ChunkID,
	capacity int,
	cache map[ArchiveIndexV2IPageID]*list.Element,
	lru *list.List,
) (ArchiveIndexV2ILeaf, uint64, error) {
	var misses uint64
	leaf, err := LookupArchiveIndexV2IPageReader(tree.Root, id, func(pageID ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error) {
		if element, ok := cache[pageID]; ok {
			lru.MoveToFront(element)
			return element.Value.(archiveIndexV2IExperimentCacheEntry).page, nil
		}
		raw, ok := tree.Pages[pageID]
		if !ok {
			return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
		}
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != pageID {
			return ArchiveIndexV2IPage{}, ErrArchiveIndexV2ITree
		}
		misses++
		element := lru.PushFront(archiveIndexV2IExperimentCacheEntry{id: pageID, page: page})
		cache[pageID] = element
		if lru.Len() > capacity {
			oldest := lru.Back()
			entry := oldest.Value.(archiveIndexV2IExperimentCacheEntry)
			delete(cache, entry.id)
			lru.Remove(oldest)
		}
		return page, nil
	})
	return leaf, misses, err
}

// BenchmarkArchiveIndexV2IInternalLayoutCacheBehavior models the snapshot's
// bounded 128-page LRU. Raw tree depth overstates steady-state disk reads when
// all internal pages fit in cache, so both cold and warmed query streams are
// measured independently.
func BenchmarkArchiveIndexV2IInternalLayoutCacheBehavior100k(b *testing.B) {
	records := archiveIndexV2IInternalExperimentFixture(100000)
	globalTree, err := BuildArchiveIndexV2ITree(records, 8)
	if err != nil {
		b.Fatal(err)
	}
	type layout struct {
		name string
		tree ArchiveIndexV2ITree
	}
	layouts := []layout{{name: "global", tree: globalTree}}
	for _, prefixBits := range []uint8{2, 3, 4} {
		tree, buildErr := buildArchiveIndexV2IBucketedInternalExperiment(records, 8, nil, prefixBits)
		if buildErr != nil {
			b.Fatal(buildErr)
		}
		layouts = append(layouts, layout{name: fmt.Sprintf("prefix-%d", prefixBits), tree: tree})
	}
	for _, prefixBits := range []uint8{2, 3, 4} {
		tree, buildErr := buildArchiveIndexV2IStableInternalFlatRootExperiment(records, 8, nil, prefixBits)
		if buildErr != nil {
			b.Fatal(buildErr)
		}
		layouts = append(layouts, layout{name: fmt.Sprintf("flat-root-prefix-%d", prefixBits), tree: tree})
	}
	queryIDs := make([]ChunkID, 4096)
	for i := range queryIDs {
		queryIDs[i] = records[(i*7919)%len(records)].ID
	}
	const cacheCapacity = archiveIndexV2IPageCacheCapacity
	for _, current := range layouts {
		b.Run(current.name+"/cold-256", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var totalMisses uint64
			for iteration := 0; iteration < b.N; iteration++ {
				cache := make(map[ArchiveIndexV2IPageID]*list.Element, cacheCapacity)
				lru := list.New()
				for _, id := range queryIDs[:256] {
					_, misses, lookupErr := archiveIndexV2IExperimentCachedLookup(current.tree, id, cacheCapacity, cache, lru)
					if lookupErr != nil {
						b.Fatal(lookupErr)
					}
					totalMisses += misses
				}
			}
			b.ReportMetric(float64(totalMisses)/float64(b.N*256), "cache-misses/op")
			b.ReportMetric(float64(current.tree.Depth), "tree-depth")
			b.ReportMetric(float64(len(current.tree.Pages)-int(current.tree.LeafPageCount)), "internal-pages")
		})
		b.Run(current.name+"/warm-4096", func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			var totalMisses uint64
			for iteration := 0; iteration < b.N; iteration++ {
				cache := make(map[ArchiveIndexV2IPageID]*list.Element, cacheCapacity)
				lru := list.New()
				for _, id := range queryIDs {
					_, misses, lookupErr := archiveIndexV2IExperimentCachedLookup(current.tree, id, cacheCapacity, cache, lru)
					if lookupErr != nil {
						b.Fatal(lookupErr)
					}
					totalMisses += misses
				}
			}
			b.ReportMetric(float64(totalMisses)/float64(b.N*len(queryIDs)), "cache-misses/op")
			b.ReportMetric(float64(current.tree.Depth), "tree-depth")
			b.ReportMetric(float64(len(current.tree.Pages)-int(current.tree.LeafPageCount)), "internal-pages")
		})
	}
}

// buildArchiveIndexV2IStableInternalFlatRootExperiment groups level-1 pages by
// stable key prefixes, then points one ordinary root directly at every level-1
// page. At 100k entries the root remains within the 63-child page limit, so this
// localizes updates without adding the extra tree depth of per-prefix roots.
func buildArchiveIndexV2IStableInternalFlatRootExperiment(
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
	previous *ArchiveIndexV2ITree,
	prefixBits uint8,
) (ArchiveIndexV2ITree, error) {
	if prefixBits < 2 || prefixBits > 4 {
		return ArchiveIndexV2ITree{}, fmt.Errorf("unsupported internal prefix width %d", prefixBits)
	}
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
	buckets := make([][]archiveIndexV2INode, 1<<prefixBits)
	for id, raw := range leafSource.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			return ArchiveIndexV2ITree{}, fmt.Errorf("decode flat-root source page: %w", ErrArchiveIndexV2ITree)
		}
		if page.Level != 0 {
			continue
		}
		bucket := int(page.Leaves[0].ID[0] >> (8 - prefixBits))
		if int(page.Leaves[len(page.Leaves)-1].ID[0]>>(8-prefixBits)) != bucket {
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
		return tree, nil
	}

	levelOneNodes := make([]archiveIndexV2INode, 0, 63)
	for bucket := range buckets {
		nodes := buckets[bucket]
		if len(nodes) == 0 {
			return ArchiveIndexV2ITree{}, fmt.Errorf("empty prefix bucket %d: %w", bucket, ErrArchiveIndexV2ITree)
		}
		sort.Slice(nodes, func(i, j int) bool {
			return bytes.Compare(nodes[i].FirstID[:], nodes[j].FirstID[:]) < 0
		})
		for start := 0; start < len(nodes); start += ArchiveIndexV2IInternalCapacity {
			end := start + ArchiveIndexV2IInternalCapacity
			if end > len(nodes) {
				end = len(nodes)
			}
			children := make([]ArchiveIndexV2IChild, 0, end-start)
			for _, node := range nodes[start:end] {
				if node.Level != 0 {
					return ArchiveIndexV2ITree{}, ErrArchiveIndexV2ITree
				}
				children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
			}
			encoded, id, encodeErr := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: 1, Children: children})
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
			levelOneNodes = append(levelOneNodes, archiveIndexV2INode{
				FirstID: children[0].FirstID, PageID: id, Level: 1,
			})
		}
	}
	if len(levelOneNodes) > ArchiveIndexV2IInternalCapacity {
		return ArchiveIndexV2ITree{}, fmt.Errorf(
			"flat root requires %d children, maximum is %d: %w",
			len(levelOneNodes), ArchiveIndexV2IInternalCapacity, ErrArchiveIndexV2ITree,
		)
	}
	children := make([]ArchiveIndexV2IChild, 0, len(levelOneNodes))
	for _, node := range levelOneNodes {
		children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
	}
	rootBytes, rootID, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: 2, Children: children})
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}
	if previous != nil {
		if old, ok := previous.Pages[rootID]; ok {
			if !bytes.Equal(old, rootBytes) {
				return ArchiveIndexV2ITree{}, fmt.Errorf("root page ID collision: %w", ErrArchiveIndexV2ITree)
			}
			tree.ReusedPageCount++
		}
	}
	tree.Pages[rootID] = rootBytes
	tree.InternalPageCount++
	tree.Root = rootID
	tree.EntryCount = leafSource.EntryCount
	tree.Depth = 3
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate stable flat-root experiment: %w", err)
	}
	return tree, nil
}

func TestArchiveIndexV2IStableInternalFlatRootPreservesDepthAndUntouchedPrefixes(t *testing.T) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	for _, prefixBits := range []uint8{2, 3, 4} {
		base, err := buildArchiveIndexV2IStableInternalFlatRootExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			t.Fatalf("prefix-%d base: %v", prefixBits, err)
		}
		if base.Depth != 3 || base.InternalPageCount >= 63 {
			t.Fatalf("prefix-%d base shape: depth=%d internal=%d", prefixBits, base.Depth, base.InternalPageCount)
		}
		root, _, err := DecodeArchiveIndexV2IPage(base.Pages[base.Root])
		if err != nil || len(root.Children) > ArchiveIndexV2IInternalCapacity {
			t.Fatalf("prefix-%d root children=%d err=%v", prefixBits, len(root.Children), err)
		}
		updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, []int{0}, 32, prefixBits)
		updated, err := buildArchiveIndexV2IStableInternalFlatRootExperiment(updatedRecords, 9, &base, prefixBits)
		if err != nil {
			t.Fatalf("prefix-%d update: %v", prefixBits, err)
		}
		updatedRoot, _, err := DecodeArchiveIndexV2IPage(updated.Pages[updated.Root])
		if err != nil || updated.Depth != 3 {
			t.Fatalf("prefix-%d updated depth=%d err=%v", prefixBits, updated.Depth, err)
		}
		untouched := make(map[int][]ArchiveIndexV2IPageID)
		updatedUntouched := make(map[int][]ArchiveIndexV2IPageID)
		for _, child := range root.Children {
			bucket := int(child.FirstID[0] >> (8 - prefixBits))
			if bucket == 0 { continue }
			untouched[bucket] = append(untouched[bucket], child.PageID)
		}
		for _, child := range updatedRoot.Children {
			bucket := int(child.FirstID[0] >> (8 - prefixBits))
			if bucket == 0 { continue }
			updatedUntouched[bucket] = append(updatedUntouched[bucket], child.PageID)
		}
		for bucket, ids := range untouched {
			got := updatedUntouched[bucket]
			if len(ids) != len(got) {
				t.Fatalf("prefix-%d untouched bucket %d page count changed: %d -> %d", prefixBits, bucket, len(ids), len(got))
			}
			for i := range ids {
				if ids[i] != got[i] {
					t.Fatalf("prefix-%d update changed untouched bucket %d page %d", prefixBits, bucket, i)
				}
			}
		}
		var newInternal int
		for id, raw := range updated.Pages {
			if _, reused := base.Pages[id]; reused { continue }
			page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil { t.Fatal(decodeErr) }
			if page.Level > 0 { newInternal++ }
		}
		if newInternal >= 23 {
			t.Fatalf("prefix-%d did not localize internal updates: new internal pages=%d", prefixBits, newInternal)
		}
	}
}

func BenchmarkArchiveIndexV2IStableInternalFlatRootReuse100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	for _, prefixBits := range []uint8{2, 3, 4} {
		bucketCount := 1 << prefixBits
		base, err := buildArchiveIndexV2IStableInternalFlatRootExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil { b.Fatal(err) }
		baseByLevel := [8]uint64{}
		for _, raw := range base.Pages {
			page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil { b.Fatal(decodeErr) }
			baseByLevel[page.Level]++
		}
		spreadCount := bucketCount
		if spreadCount > 4 { spreadCount = 4 }
		spreadBuckets := make([]int, spreadCount)
		for i := range spreadBuckets {
			spreadBuckets[i] = i * (bucketCount - 1) / max(1, spreadCount-1)
		}
		allBuckets := make([]int, bucketCount)
		for i := range allBuckets { allBuckets[i] = i }
		type scenario struct {
			name string
			buckets []int
			perBucket int
		}
		scenarios := []scenario{
			{name: "one-prefix-first", buckets: []int{0}, perBucket: 32},
			{name: "one-prefix-last", buckets: []int{bucketCount - 1}, perBucket: 32},
			{name: "spread-four-prefixes", buckets: spreadBuckets, perBucket: 32 / spreadCount},
		}
		if bucketCount > 4 {
			scenarios = append(scenarios, scenario{name: "all-prefixes", buckets: allBuckets, perBucket: 32 / bucketCount})
		}
		for _, tc := range scenarios {
			b.Run(fmt.Sprintf("prefix-%d/%s", prefixBits, tc.name), func(b *testing.B) {
				updatedRecords := archiveIndexV2IInternalExperimentUpdates(baseRecords, tc.buckets, tc.perBucket, prefixBits)
				b.ReportAllocs()
				b.ResetTimer()
				var newByLevel, reusedByLevel [8]uint64
				for i := 0; i < b.N; i++ {
					next, updateErr := buildArchiveIndexV2IStableInternalFlatRootExperiment(updatedRecords, 9, &base, prefixBits)
					if updateErr != nil { b.Fatal(updateErr) }
					newByLevel = [8]uint64{}
					reusedByLevel = [8]uint64{}
					for id, raw := range next.Pages {
						page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
						if decodeErr != nil || decodedID != id { b.Fatalf("decode updated page: %v", decodeErr) }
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
				}
				b.ReportMetric(float64(len(base.Pages)), "base-pages/op")
				b.ReportMetric(float64(newPages), "new-pages/op")
				b.ReportMetric(float64(reusedPages), "reused-pages/op")
			})
		}
	}
}

// buildArchiveIndexV2IStableInternalAdaptiveExperiment uses direct flat-root
// fanout while all stable prefix level-1 pages fit in one root. Once that fanout
// exceeds 63, it adds one level-2 page per prefix and a root above them. This
// keeps the tree at the minimum valid depth while retaining prefix-local writes.
func buildArchiveIndexV2IStableInternalAdaptiveExperiment(
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
	previous *ArchiveIndexV2ITree,
	prefixBits uint8,
) (ArchiveIndexV2ITree, error) {
	if prefixBits < 2 || prefixBits > 4 {
		return ArchiveIndexV2ITree{}, fmt.Errorf("unsupported internal prefix width %d", prefixBits)
	}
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
	buckets := make([][]archiveIndexV2INode, 1<<prefixBits)
	for id, raw := range leafSource.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			return ArchiveIndexV2ITree{}, fmt.Errorf("decode adaptive source page: %w", ErrArchiveIndexV2ITree)
		}
		if page.Level != 0 {
			continue
		}
		// A production leaf may straddle an experimental prefix boundary.
		// Assign the whole immutable leaf page by its first-key fence; never
		// split or repack it, so the existing 77-record layout is preserved.
		bucket := int(page.Leaves[0].ID[0] >> (8 - prefixBits))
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
		return tree, nil
	}

	levelOneByBucket := make([][]archiveIndexV2INode, len(buckets))
	totalLevelOne := 0
	needsLevelTwo := false
	for bucket, nodes := range buckets {
		if len(nodes) == 0 {
			continue
		}
		sort.Slice(nodes, func(i, j int) bool {
			return bytes.Compare(nodes[i].FirstID[:], nodes[j].FirstID[:]) < 0
		})
		for start := 0; start < len(nodes); start += ArchiveIndexV2IInternalCapacity {
			end := start + ArchiveIndexV2IInternalCapacity
			if end > len(nodes) {
				end = len(nodes)
			}
			children := make([]ArchiveIndexV2IChild, 0, end-start)
			for _, node := range nodes[start:end] {
				children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
			}
			encoded, id, encodeErr := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: 1, Children: children})
			if encodeErr != nil {
				return ArchiveIndexV2ITree{}, encodeErr
			}
			if previous != nil {
				if old, ok := previous.Pages[id]; ok {
					if !bytes.Equal(old, encoded) {
						return ArchiveIndexV2ITree{}, fmt.Errorf("level-1 page ID collision: %w", ErrArchiveIndexV2ITree)
					}
					tree.ReusedPageCount++
				}
			}
			tree.Pages[id] = encoded
			tree.InternalPageCount++
			levelOneByBucket[bucket] = append(levelOneByBucket[bucket], archiveIndexV2INode{
				FirstID: children[0].FirstID, PageID: id, Level: 1,
			})
			totalLevelOne++
		}
		if len(levelOneByBucket[bucket]) > 1 {
			needsLevelTwo = true
		}
	}

	rootChildren := make([]ArchiveIndexV2IChild, 0, len(buckets))
	rootLevel := uint8(2)
	if totalLevelOne <= ArchiveIndexV2IInternalCapacity {
		for _, nodes := range levelOneByBucket {
			for _, node := range nodes {
				rootChildren = append(rootChildren, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
			}
		}
	} else {
		bucketRoots := make([]archiveIndexV2INode, 0, len(levelOneByBucket))
		for bucket, nodes := range levelOneByBucket {
			if len(nodes) == 0 {
				continue
			}
			if !needsLevelTwo {
				return ArchiveIndexV2ITree{}, fmt.Errorf("adaptive root overflow without second level: %w", ErrArchiveIndexV2ITree)
			}
			children := make([]ArchiveIndexV2IChild, 0, len(nodes))
			for _, node := range nodes {
				children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
			}
			encoded, id, encodeErr := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: 2, Children: children})
			if encodeErr != nil {
				return ArchiveIndexV2ITree{}, encodeErr
			}
			if previous != nil {
				if old, ok := previous.Pages[id]; ok {
					if !bytes.Equal(old, encoded) {
						return ArchiveIndexV2ITree{}, fmt.Errorf("prefix root page ID collision: %w", ErrArchiveIndexV2ITree)
					}
					tree.ReusedPageCount++
				}
			}
			tree.Pages[id] = encoded
			tree.InternalPageCount++
			bucketRoots = append(bucketRoots, archiveIndexV2INode{
				FirstID: children[0].FirstID, PageID: id, Level: 2,
			})
			_ = bucket
		}
		rootLevel = 3
		for _, node := range bucketRoots {
			rootChildren = append(rootChildren, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
		}
	}
	rootBytes, rootID, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: rootLevel, Children: rootChildren})
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}
	if previous != nil {
		if old, ok := previous.Pages[rootID]; ok {
			if !bytes.Equal(old, rootBytes) {
				return ArchiveIndexV2ITree{}, fmt.Errorf("adaptive root page ID collision: %w", ErrArchiveIndexV2ITree)
			}
			tree.ReusedPageCount++
		}
	}
	tree.Pages[rootID] = rootBytes
	tree.InternalPageCount++
	tree.Root = rootID
	tree.EntryCount = leafSource.EntryCount
	tree.Depth = rootLevel + 1
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate adaptive internal experiment: %w", err)
	}
	return tree, nil
}

func BenchmarkArchiveIndexV2IStableInternalAdaptive1m(b *testing.B) {
	records := archiveIndexV2IInternalExperimentFixture(1000000)
	globalBase, err := BuildArchiveIndexV2ITree(records, 8)
	if err != nil {
		b.Fatal(err)
	}
	queryIDs := make([]ChunkID, 4096)
	for i := range queryIDs {
		queryIDs[i] = records[(i*7919)%len(records)].ID
	}
	for _, prefixBits := range []uint8{2, 3, 4} {
		adaptiveBase, buildErr := buildArchiveIndexV2IStableInternalAdaptiveExperiment(records, 8, nil, prefixBits)
		if buildErr != nil {
			b.Fatal(buildErr)
		}
		updatedRecords := archiveIndexV2IInternalExperimentUpdates(records, []int{0}, 32, prefixBits)
		for _, layout := range []string{"global", "adaptive"} {
			b.Run(fmt.Sprintf("prefix-%d/%s/cache-warm-4096", prefixBits, layout), func(b *testing.B) {
				base := globalBase
				if layout == "adaptive" {
					base = adaptiveBase
				}
				b.ReportAllocs()
				b.ResetTimer()
				var totalMisses uint64
				for iteration := 0; iteration < b.N; iteration++ {
					cache := make(map[ArchiveIndexV2IPageID]*list.Element, archiveIndexV2IPageCacheCapacity)
					lru := list.New()
					for _, id := range queryIDs {
						_, misses, lookupErr := archiveIndexV2IExperimentCachedLookup(
							base, id, archiveIndexV2IPageCacheCapacity, cache, lru,
						)
						if lookupErr != nil {
							b.Fatal(lookupErr)
						}
						totalMisses += misses
					}
				}
				b.ReportMetric(float64(totalMisses)/float64(b.N*len(queryIDs)), "cache-misses/op")
				b.ReportMetric(float64(base.Depth), "tree-depth")
				b.ReportMetric(float64(base.InternalPageCount), "internal-pages")
			})
			b.Run(fmt.Sprintf("prefix-%d/%s", prefixBits, layout), func(b *testing.B) {
				base := globalBase
				if layout == "adaptive" {
					base = adaptiveBase
				}
				root, _, rootErr := DecodeArchiveIndexV2IPage(base.Pages[base.Root])
				if rootErr != nil {
					b.Fatal(rootErr)
				}
				basePageBytes := uint64(0)
				for _, raw := range base.Pages {
					stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
					if encodeErr != nil {
						b.Fatal(encodeErr)
					}
					basePageBytes += uint64(len(stored))
				}
				b.ReportAllocs()
				b.ResetTimer()
				var newPages, newInternal, reused uint64
				var newPageBytes uint64
				for i := 0; i < b.N; i++ {
					var next ArchiveIndexV2ITree
					var updateErr error
					if layout == "global" {
						next, updateErr = UpdateArchiveIndexV2ITree(base, updatedRecords, 9)
					} else {
						next, updateErr = buildArchiveIndexV2IStableInternalAdaptiveExperiment(
							updatedRecords, 9, &base, prefixBits,
						)
					}
					if updateErr != nil {
						b.Fatal(updateErr)
					}
					newPages, newInternal, reused, newPageBytes = 0, 0, 0, 0
					for id, raw := range next.Pages {
						if _, existed := base.Pages[id]; existed {
							reused++
							continue
						}
						page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
						if decodeErr != nil || decodedID != id {
							b.Fatalf("invalid 1m page: %v", decodeErr)
						}
						newPages++
						if page.Level > 0 {
							newInternal++
						}
						stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
						if encodeErr != nil {
							b.Fatal(encodeErr)
						}
						newPageBytes += uint64(len(stored))
					}
				}
				b.ReportMetric(float64(len(base.Pages)), "base-pages/op")
				b.ReportMetric(float64(base.InternalPageCount), "base-internal-pages/op")
				b.ReportMetric(float64(basePageBytes), "base-page-B/op")
				b.ReportMetric(float64(base.Depth), "tree-depth")
				b.ReportMetric(float64(len(root.Children)), "root-fanout")
				b.ReportMetric(float64(newPages), "new-pages/op")
				b.ReportMetric(float64(newInternal), "new-internal-pages/op")
				b.ReportMetric(float64(newPageBytes), "new-page-B/op")
				b.ReportMetric(float64(reused), "reused-pages/op")
			})
		}
	}
}

func TestArchiveIndexV2IStableInternalAdaptivePersistsAndReopens(t *testing.T) {
	const entryCount = 20000
	base := t.TempDir()
	chunks := make([]Chunk, entryCount)
	expected := make(map[ChunkID][]byte, 3)
	selected := []int{0, entryCount / 2, entryCount - 1}
	for i := range chunks {
		data := []byte(fmt.Sprintf("solvernet stable-prefix persisted roundtrip payload %08d", i))
		id := chunkID(data)
		chunks[i] = Chunk{ID: id, Data: data}
		for _, selectedIndex := range selected {
			if i == selectedIndex {
				expected[id] = data
			}
		}
	}
	archive, err := BuildArchivePackV2(chunks, nil)
	if err != nil {
		t.Fatal(err)
	}
	archiveGeneration, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil {
		t.Fatal(err)
	}
	archiveSnapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	records, dictionary, err := BuildArchiveIndexV2IRecords(
		archiveSnapshot.Locations, ArchiveIndexV2IPackDictionary{},
	)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := buildArchiveIndexV2IStableInternalAdaptiveExperiment(
		records, uint32(len(dictionary.PackIDs)), nil, 4,
	)
	if err != nil {
		t.Fatal(err)
	}
	archiveIDBytes, err := hex.DecodeString(archiveGeneration)
	if err != nil || len(archiveIDBytes) != 32 {
		t.Fatalf("invalid archive generation %q: %v", archiveGeneration, err)
	}
	var archiveID [32]byte
	copy(archiveID[:], archiveIDBytes)
	generation, err := PublishArchiveIndexV2IGeneration(
		base, "", archiveID, tree, dictionary,
	)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if snapshot.Generation != generation || snapshot.manifest.Depth != tree.Depth ||
		snapshot.manifest.PageCount != uint64(len(tree.Pages)) {
		t.Fatalf("persisted adaptive tree metadata mismatch: generation=%s manifest=%+v tree=%+v",
			snapshot.Generation, snapshot.manifest, tree)
	}
	ids := make([]ChunkID, 0, len(expected))
	for id := range expected {
		ids = append(ids, id)
		if _, lookupErr := snapshot.Lookup(id); lookupErr != nil {
			t.Fatalf("persisted adaptive lookup %x: %v", id[:4], lookupErr)
		}
	}
	got, _, err := snapshot.ReadChunks(ids)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range expected {
		if !bytes.Equal(got[id], want) {
			t.Fatalf("persisted adaptive read mismatch for %x", id[:4])
		}
	}
	if err := snapshot.FullAudit(); err != nil {
		t.Fatalf("persisted adaptive full audit: %v", err)
	}
}

func archiveIndexV2IInternalExperimentRelocations(
	base []ArchiveIndexV2ILeaf,
	buckets []int,
	perBucket int,
	prefixBits uint8,
	generation int,
) ([]ArchiveIndexV2ILeaf, int) {
	updated := append([]ArchiveIndexV2ILeaf(nil), base...)
	targets := make(map[int]int, len(buckets))
	for _, bucket := range buckets {
		targets[bucket] = perBucket
	}
	changed := 0
	for i := range updated {
		bucket := int(updated[i].ID[0] >> (8 - prefixBits))
		if remaining := targets[bucket]; remaining > 0 {
			updated[i].PackIndex = 8
			updated[i].Offset += uint64(generation) * (1 << 20)
			targets[bucket] = remaining - 1
			changed++
		}
	}
	for bucket, remaining := range targets {
		if remaining != 0 {
			panic(fmt.Sprintf("prefix bucket %d has only %d requested relocation slots", bucket, perBucket-remaining))
		}
	}
	return updated, changed
}

func BenchmarkArchiveIndexV2IStableInternalRelocationReuse100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	for _, prefixBits := range []uint8{2, 3, 4} {
		bucketCount := 1 << prefixBits
		globalBase, err := BuildArchiveIndexV2ITree(baseRecords, 8)
		if err != nil {
			b.Fatal(err)
		}
		adaptiveBase, err := buildArchiveIndexV2IStableInternalAdaptiveExperiment(baseRecords, 8, nil, prefixBits)
		if err != nil {
			b.Fatal(err)
		}
		spreadCount := bucketCount
		if spreadCount > 4 {
			spreadCount = 4
		}
		spreadBuckets := make([]int, spreadCount)
		for i := range spreadBuckets {
			spreadBuckets[i] = i * (bucketCount - 1) / max(1, spreadCount-1)
		}
		allBuckets := make([]int, bucketCount)
		for i := range allBuckets {
			allBuckets[i] = i
		}
		type scenario struct {
			name string
			buckets []int
			perBucket int
		}
		scenarios := []scenario{
			{name: "one-prefix-first", buckets: []int{0}, perBucket: 32},
			{name: "one-prefix-last", buckets: []int{bucketCount - 1}, perBucket: 32},
			{name: "spread-four-prefixes", buckets: spreadBuckets, perBucket: 32 / spreadCount},
		}
		if bucketCount > 4 {
			scenarios = append(scenarios, scenario{
				name: "all-prefixes", buckets: allBuckets, perBucket: 32 / bucketCount,
			})
		}
		for _, tc := range scenarios {
			updatedRecords, changed := archiveIndexV2IInternalExperimentRelocations(
				baseRecords, tc.buckets, tc.perBucket, prefixBits, 1,
			)
			for _, layout := range []string{"global", "adaptive"} {
				b.Run(fmt.Sprintf("prefix-%d/%s/%s", prefixBits, tc.name, layout), func(b *testing.B) {
					base := globalBase
					if layout == "adaptive" {
						base = adaptiveBase
					}
					b.ReportAllocs()
					b.ResetTimer()
					var newPages, newLeafPages, newInternalPages, reusedPages uint64
					var newPageBytes uint64
					for i := 0; i < b.N; i++ {
						var next ArchiveIndexV2ITree
						var updateErr error
						if layout == "global" {
							next, updateErr = UpdateArchiveIndexV2ITree(base, updatedRecords, 9)
						} else {
							next, updateErr = buildArchiveIndexV2IStableInternalAdaptiveExperiment(
								updatedRecords, 9, &base, prefixBits,
							)
						}
						if updateErr != nil {
							b.Fatal(updateErr)
						}
						newPages, newLeafPages, newInternalPages, reusedPages, newPageBytes = 0, 0, 0, 0, 0
						for id, raw := range next.Pages {
							if _, existed := base.Pages[id]; existed {
								reusedPages++
								continue
							}
							page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
							if decodeErr != nil || decodedID != id {
								b.Fatalf("invalid relocated page: %v", decodeErr)
							}
							newPages++
							if page.Level == 0 {
								newLeafPages++
							} else {
								newInternalPages++
							}
							stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
							if encodeErr != nil {
								b.Fatal(encodeErr)
							}
							newPageBytes += uint64(len(stored))
						}
					}
					b.ReportMetric(float64(changed), "changed-locations/op")
					b.ReportMetric(float64(len(baseRecords)-changed), "unchanged-locations/op")
					b.ReportMetric(float64(newPages), "new-pages/op")
					b.ReportMetric(float64(newLeafPages), "new-leaf-pages/op")
					b.ReportMetric(float64(newInternalPages), "new-internal-pages/op")
					b.ReportMetric(float64(reusedPages), "reused-pages/op")
					b.ReportMetric(float64(newPageBytes), "new-page-B/op")
				})
			}
		}
	}
}

func TestArchiveIndexV2IStableInternalAdaptiveSupportsSparsePrefixes(t *testing.T) {
	records := archiveIndexV2IInternalExperimentFixture(256)
	for _, prefixBits := range []uint8{2, 3, 4} {
		tree, err := buildArchiveIndexV2IStableInternalAdaptiveExperiment(records, 8, nil, prefixBits)
		if err != nil {
			t.Fatalf("prefix-%d sparse build: %v", prefixBits, err)
		}
		if err := ValidateArchiveIndexV2ITree(tree, 8); err != nil {
			t.Fatalf("prefix-%d sparse validation: %v", prefixBits, err)
		}
		root, _, err := DecodeArchiveIndexV2IPage(tree.Pages[tree.Root])
		if err != nil || len(root.Children) == 0 || len(root.Children) > ArchiveIndexV2IInternalCapacity {
			t.Fatalf("prefix-%d sparse root fanout=%d err=%v", prefixBits, len(root.Children), err)
		}
	}
}

// archiveIndexV2IPrefix extracts a big-endian bit prefix from a ChunkID.
func archiveIndexV2IPrefix(id ChunkID, startBit, width uint8) uint16 {
	var prefix uint16
	for bit := uint8(0); bit < width; bit++ {
		position := startBit + bit
		value := (id[position/8] >> (7 - position%8)) & 1
		prefix = (prefix << 1) | uint16(value)
	}
	return prefix
}

// buildArchiveIndexV2IPathCopiedInternalExperiment preserves the production
// leaf pages and 77-record capacity, but builds internal pages in stable
// 5-bit key-prefix ranges. At larger scales, a second 4-bit prefix level
// bounds each first-level internal page to the existing 63-child capacity.
// Only the affected prefix path is re-encoded; untouched content-addressed
// internal pages are reused from the previous generation.
func buildArchiveIndexV2IPathCopiedInternalExperiment(
	records []ArchiveIndexV2ILeaf,
	packCount uint32,
	previous *ArchiveIndexV2ITree,
) (ArchiveIndexV2ITree, error) {
	var leafSource ArchiveIndexV2ITree
	var leafNodes []archiveIndexV2INode
	var err error
	if previous == nil {
		leafSource, err = BuildArchiveIndexV2ITree(records, packCount)
	} else {
		leafSource, leafNodes, err = updateArchiveIndexV2ILeafPages(*previous, records, packCount)
	}
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}

	const topPrefixBits = uint8(5)
	const topBucketCount = 1 << topPrefixBits
	buckets := make([][]archiveIndexV2INode, topBucketCount)
	tree := ArchiveIndexV2ITree{
		Pages: make(map[ArchiveIndexV2IPageID][]byte),
		EntryCount: leafSource.EntryCount,
		LeafPageCount: leafSource.LeafPageCount,
		ReusedPageCount: leafSource.ReusedPageCount,
	}
	if previous != nil {
		// The leaf-only updater already returns sorted leaf fences and a map
		// containing only level-0 pages. Reuse both directly instead of
		// decoding every leaf and sorting each prefix bucket again.
		tree.Pages = leafSource.Pages
		for _, node := range leafNodes {
			prefix := archiveIndexV2IPrefix(node.FirstID, 0, topPrefixBits)
			buckets[prefix] = append(buckets[prefix], node)
		}
	} else {
		// Initial construction still starts from the production full builder;
		// discard its internal pages and retain its exact 77-record leaf pages.
		for id, raw := range leafSource.Pages {
			page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil || decodedID != id {
				return ArchiveIndexV2ITree{}, fmt.Errorf("decode path-copy leaf: %w", ErrArchiveIndexV2ITree)
			}
			if page.Level != 0 {
				continue
			}
			if len(page.Leaves) == 0 || len(page.Leaves) > ArchiveIndexV2ILeafCapacity {
				return ArchiveIndexV2ITree{}, fmt.Errorf("path-copy leaf capacity violation: %w", ErrArchiveIndexV2ITree)
			}
			tree.Pages[id] = raw
			prefix := archiveIndexV2IPrefix(page.Leaves[0].ID, 0, topPrefixBits)
			buckets[prefix] = append(buckets[prefix], archiveIndexV2INode{
				FirstID: page.Leaves[0].ID, PageID: id, Level: 0,
			})
		}
	}
	if tree.LeafPageCount == 0 {
		return tree, nil
	}

	addInternal := func(level uint8, nodes []archiveIndexV2INode) (archiveIndexV2INode, error) {
		if len(nodes) == 0 || len(nodes) > ArchiveIndexV2IInternalCapacity {
			return archiveIndexV2INode{}, fmt.Errorf("path-copy internal fanout %d: %w", len(nodes), ErrArchiveIndexV2ITree)
		}
		children := make([]ArchiveIndexV2IChild, 0, len(nodes))
		for _, node := range nodes {
			if node.Level+1 != level {
				return archiveIndexV2INode{}, fmt.Errorf("path-copy mixed levels: %w", ErrArchiveIndexV2ITree)
			}
			children = append(children, ArchiveIndexV2IChild{FirstID: node.FirstID, PageID: node.PageID})
		}
		encoded, id, encodeErr := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level: level, Children: children})
		if encodeErr != nil {
			return archiveIndexV2INode{}, encodeErr
		}
		if previous != nil {
			if old, ok := previous.Pages[id]; ok {
				if !bytes.Equal(old, encoded) {
					return archiveIndexV2INode{}, fmt.Errorf("path-copy internal ID collision: %w", ErrArchiveIndexV2ITree)
				}
				tree.ReusedPageCount++
			}
		}
		tree.Pages[id] = encoded
		tree.InternalPageCount++
		return archiveIndexV2INode{FirstID: children[0].FirstID, PageID: id, Level: level}, nil
	}

	levelOneByBucket := make([][]archiveIndexV2INode, topBucketCount)
	totalLevelOne := 0
	for bucket, nodes := range buckets {
		if len(nodes) == 0 {
			continue
		}
		if previous == nil {
			sort.Slice(nodes, func(i, j int) bool {
				return bytes.Compare(nodes[i].FirstID[:], nodes[j].FirstID[:]) < 0
			})
		}
		for start := 0; start < len(nodes); start += ArchiveIndexV2IInternalCapacity {
			end := start + ArchiveIndexV2IInternalCapacity
			if end > len(nodes) {
				end = len(nodes)
			}
			root, addErr := addInternal(1, nodes[start:end])
			if addErr != nil {
				return ArchiveIndexV2ITree{}, addErr
			}
			levelOneByBucket[bucket] = append(levelOneByBucket[bucket], root)
			totalLevelOne++
		}
	}

	rootChildren := make([]ArchiveIndexV2IChild, 0, topBucketCount)
	rootLevel := uint8(2)
	if totalLevelOne <= ArchiveIndexV2IInternalCapacity {
		// A bucket may itself need multiple level-1 pages. Keep those pages
		// directly under the root while total fanout remains within 63;
		// do not add wrappers merely because one bucket crossed 63 leaves.
		for _, nodes := range levelOneByBucket {
			for _, node := range nodes {
				rootChildren = append(rootChildren, ArchiveIndexV2IChild{
					FirstID: node.FirstID, PageID: node.PageID,
				})
			}
		}
	} else {
		// Once the total level-1 fanout exceeds 63, add one stable level-2
		// prefix root per non-empty top bucket. Every branch then has equal
		// depth, while only the affected bucket root and global root change.
		for _, nodes := range levelOneByBucket {
			if len(nodes) == 0 {
				continue
			}
			bucketRoot, addErr := addInternal(2, nodes)
			if addErr != nil {
				return ArchiveIndexV2ITree{}, addErr
			}
			rootChildren = append(rootChildren, ArchiveIndexV2IChild{
				FirstID: bucketRoot.FirstID, PageID: bucketRoot.PageID,
			})
		}
		rootLevel = 3
	}
	rootNodes := make([]archiveIndexV2INode, 0, len(rootChildren))
	for _, child := range rootChildren {
		rootNodes = append(rootNodes, archiveIndexV2INode{
			FirstID: child.FirstID, PageID: child.PageID, Level: rootLevel - 1,
		})
	}
	root, err := addInternal(rootLevel, rootNodes)
	if err != nil {
		return ArchiveIndexV2ITree{}, err
	}
	tree.Root = root.PageID
	tree.EntryCount = leafSource.EntryCount
	tree.Depth = rootLevel + 1
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return ArchiveIndexV2ITree{}, fmt.Errorf("validate path-copied internal tree: %w", err)
	}
	return tree, nil
}

func archiveIndexV2IInternalExperimentAppend(
	base []ArchiveIndexV2ILeaf,
	bucket int,
	perBucket int,
	prefixBits uint8,
	generation int,
) []ArchiveIndexV2ILeaf {
	updated := append([]ArchiveIndexV2ILeaf(nil), base...)
	seen := make(map[ChunkID]struct{}, len(base)+perBucket)
	for _, record := range base {
		seen[record.ID] = struct{}{}
	}
	for ordinal := 0; ordinal < perBucket; ordinal++ {
		for nonce := 0; ; nonce++ {
			id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf(
				"solvernet-v2i-path-copy-insert-%d-%02x-%02d-%08d",
				generation, bucket, ordinal, nonce,
			))))
			if int(archiveIndexV2IPrefix(id, 0, prefixBits)) != bucket {
				continue
			}
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			updated = append(updated, ArchiveIndexV2ILeaf{
				ID: id, PackIndex: 8,
				Offset: uint64(len(base)+generation*perBucket+ordinal) * 128,
				StoredLength: 96, PlainLength: 96,
			})
			break
		}
	}
	return updated
}

func TestArchiveIndexV2IPathCopiedInternalCumulativeWriteAmplification(t *testing.T) {
	records := archiveIndexV2IInternalExperimentFixture(100000)
	globalTree, err := BuildArchiveIndexV2ITree(records, 8)
	if err != nil {
		t.Fatal(err)
	}
	pathTree, err := buildArchiveIndexV2IPathCopiedInternalExperiment(records, 8, nil)
	if err != nil {
		t.Fatal(err)
	}
	globalSeen := make(map[ArchiveIndexV2IPageID]struct{}, len(globalTree.Pages)*2)
	pathSeen := make(map[ArchiveIndexV2IPageID]struct{}, len(pathTree.Pages)*2)
	for id := range globalTree.Pages {
		globalSeen[id] = struct{}{}
	}
	for id := range pathTree.Pages {
		pathSeen[id] = struct{}{}
	}
	var globalInternalWrites, pathInternalWrites uint64
	var globalInternalBytes, pathInternalBytes uint64
	var globalPerGeneration, pathPerGeneration [5]uint64
	t.Logf("base tree pages: global=%d (internal=%d leaves=%d), path-copy=%d (internal=%d leaves=%d)",
		len(globalTree.Pages), globalTree.InternalPageCount, globalTree.LeafPageCount,
		len(pathTree.Pages), pathTree.InternalPageCount, pathTree.LeafPageCount)

	for generation := 1; generation <= 5; generation++ {
		var globalThisGeneration, pathThisGeneration uint64
		records = archiveIndexV2IInternalExperimentAppend(records, 0, 32, 5, generation)
		nextGlobal, updateErr := UpdateArchiveIndexV2ITree(globalTree, records, 9)
		if updateErr != nil {
			t.Fatalf("global generation %d: %v", generation, updateErr)
		}
		nextPath, updateErr := buildArchiveIndexV2IPathCopiedInternalExperiment(records, 9, &pathTree)
		if updateErr != nil {
			t.Fatalf("path-copy generation %d: %v", generation, updateErr)
		}

		globalLeaves := make(map[ArchiveIndexV2IPageID][]byte)
		pathLeaves := make(map[ArchiveIndexV2IPageID][]byte)
		for id, raw := range nextGlobal.Pages {
			page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil {
				t.Fatalf("global generation %d decode: %v", generation, decodeErr)
			}
			if page.Level == 0 {
				if len(page.Leaves) > ArchiveIndexV2ILeafCapacity {
					t.Fatalf("global leaf exceeds %d records", ArchiveIndexV2ILeafCapacity)
				}
				globalLeaves[id] = raw
			}
			if _, seen := globalSeen[id]; !seen {
				globalSeen[id] = struct{}{}
				if page.Level > 0 {
					globalInternalWrites++
					globalThisGeneration++
					stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
					if encodeErr != nil {
						t.Fatal(encodeErr)
					}
					globalInternalBytes += uint64(len(stored))
				}
			}
		}
		for id, raw := range nextPath.Pages {
			page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil {
				t.Fatalf("path generation %d decode: %v", generation, decodeErr)
			}
			if page.Level == 0 {
				if len(page.Leaves) > ArchiveIndexV2ILeafCapacity {
					t.Fatalf("path-copy leaf exceeds %d records", ArchiveIndexV2ILeafCapacity)
				}
				pathLeaves[id] = raw
			}
			if _, seen := pathSeen[id]; !seen {
				pathSeen[id] = struct{}{}
				if page.Level > 0 {
					pathInternalWrites++
					pathThisGeneration++
					stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
					if encodeErr != nil {
						t.Fatal(encodeErr)
					}
					pathInternalBytes += uint64(len(stored))
				}
			}
		}
		if len(globalLeaves) != len(pathLeaves) {
			t.Fatalf("generation %d changed leaf layout: global=%d path=%d", generation, len(globalLeaves), len(pathLeaves))
		}
		for id, raw := range globalLeaves {
			if !bytes.Equal(pathLeaves[id], raw) {
				t.Fatalf("generation %d changed production leaf page %x", generation, id[:4])
			}
		}
		globalPerGeneration[generation-1] = globalThisGeneration
		pathPerGeneration[generation-1] = pathThisGeneration
		globalTree, pathTree = nextGlobal, nextPath
	}
	t.Logf("new internal pages by generation: global=%v path-copy=%v",
		globalPerGeneration, pathPerGeneration)

	if pathInternalWrites >= globalInternalWrites {
		t.Fatalf("path-copy did not reduce cumulative internal writes: path=%d global=%d; per-generation path=%v global=%v",
			pathInternalWrites, globalInternalWrites, pathPerGeneration, globalPerGeneration)
	}
	if pathInternalBytes >= globalInternalBytes {
		t.Fatalf("path-copy did not reduce cumulative compressed internal bytes: path=%d global=%d",
			pathInternalBytes, globalInternalBytes)
	}
	t.Logf("five-generation cumulative internal writes: global=%d pages/%d bytes; path-copy=%d pages/%d bytes",
		globalInternalWrites, globalInternalBytes, pathInternalWrites, pathInternalBytes)
}

// This benchmark is part of the CI V2I benchmark smoke. It measures unique
// internal page IDs written across five immutable generations and their actual
// compressed storage bytes. It intentionally does not claim CPU improvement:
// the experimental builder still derives leaf updates through the global
// updater before replacing its internal levels.
func BenchmarkArchiveIndexV2IPathCopyCumulative100k(b *testing.B) {
	baseRecords := archiveIndexV2IInternalExperimentFixture(100000)
	globalBase, err := BuildArchiveIndexV2ITree(baseRecords, 8)
	if err != nil {
		b.Fatal(err)
	}
	pathBase, err := buildArchiveIndexV2IPathCopiedInternalExperiment(baseRecords, 8, nil)
	if err != nil {
		b.Fatal(err)
	}

	for _, layout := range []string{"global", "path-copy"} {
		b.Run(layout, func(b *testing.B) {
			base := globalBase
			if layout == "path-copy" {
				base = pathBase
			}
			b.ReportAllocs()
			b.ResetTimer()
			var cumulativeInternalPages, cumulativeInternalBytes uint64
			for iteration := 0; iteration < b.N; iteration++ {
				records := append([]ArchiveIndexV2ILeaf(nil), baseRecords...)
				tree := base
				seen := make(map[ArchiveIndexV2IPageID]struct{}, len(base.Pages)*2)
				for id := range base.Pages {
					seen[id] = struct{}{}
				}
				var writes, writeBytes uint64
				for generation := 1; generation <= 5; generation++ {
					records = archiveIndexV2IInternalExperimentAppend(records, 0, 32, 5, generation)
					var next ArchiveIndexV2ITree
					var updateErr error
					if layout == "global" {
						next, updateErr = UpdateArchiveIndexV2ITree(tree, records, 9)
					} else {
						next, updateErr = buildArchiveIndexV2IPathCopiedInternalExperiment(records, 9, &tree)
					}
					if updateErr != nil {
						b.Fatalf("generation %d: %v", generation, updateErr)
					}
					for id, raw := range next.Pages {
						if _, exists := seen[id]; exists {
							continue
						}
						seen[id] = struct{}{}
						page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
						if decodeErr != nil || decodedID != id {
							b.Fatalf("generation %d decode page: %v", generation, decodeErr)
						}
						if page.Level == 0 {
							continue
						}
						writes++
						stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
						if encodeErr != nil {
							b.Fatal(encodeErr)
						}
						writeBytes += uint64(len(stored))
					}
					tree = next
				}
				cumulativeInternalPages += writes
				cumulativeInternalBytes += writeBytes
			}
			b.ReportMetric(float64(cumulativeInternalPages)/float64(b.N), "cumulative-new-internal-pages/op")
			b.ReportMetric(float64(cumulativeInternalBytes)/float64(b.N), "cumulative-new-internal-page-B/op")
			b.ReportMetric(float64(base.InternalPageCount), "base-internal-pages")
			b.ReportMetric(float64(base.LeafPageCount), "base-leaf-pages")
			b.ReportMetric(float64(base.Depth), "tree-depth")
			b.ReportMetric(160, "inserted-locations/op")
			b.ReportMetric(100000, "unchanged-base-locations/op")
		})
	}
}
