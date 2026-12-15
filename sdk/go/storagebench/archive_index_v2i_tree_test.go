package storagebench

import (
	"errors"
	"testing"
)

func makeV2IRecords(n int) []ArchiveIndexV2ILeaf {
	records := make([]ArchiveIndexV2ILeaf, n)
	for i := range records {
		records[i] = ArchiveIndexV2ILeaf{
			ID:ChunkID{byte(i>>8), byte(i), 1},
			PackIndex:0, Offset:uint64(i)*64, StoredLength:32, PlainLength:32,
		}
	}
	return records
}

func TestArchiveIndexV2ITreeEmptySingleAndPageBoundary(t *testing.T) {
	empty, err := BuildArchiveIndexV2ITree(nil, 1)
	if err != nil { t.Fatal(err) }
	if empty.Root != (ArchiveIndexV2IPageID{}) || len(empty.Pages) != 0 { t.Fatal("empty tree must use zero root and no pages") }
	one, err := BuildArchiveIndexV2ITree(makeV2IRecords(1), 1)
	if err != nil { t.Fatal(err) }
	if one.Depth != 1 || one.LeafPageCount != 1 || one.InternalPageCount != 0 { t.Fatalf("unexpected single-leaf tree: %+v", one) }
	full, err := BuildArchiveIndexV2ITree(makeV2IRecords(ArchiveIndexV2ILeafCapacity), 1)
	if err != nil { t.Fatal(err) }
	if full.LeafPageCount != 1 || full.Depth != 1 { t.Fatalf("leaf capacity boundary wrong: %+v", full) }
	over, err := BuildArchiveIndexV2ITree(makeV2IRecords(ArchiveIndexV2ILeafCapacity+1), 1)
	if err != nil { t.Fatal(err) }
	if over.LeafPageCount != 2 || over.InternalPageCount != 1 || over.Depth != 2 { t.Fatalf("capacity+1 tree wrong: %+v", over) }
}

func TestArchiveIndexV2ITreeCrossesInternalFanout(t *testing.T) {
	records := makeV2IRecords(ArchiveIndexV2ILeafCapacity*(ArchiveIndexV2IInternalCapacity+1))
	tree, err := BuildArchiveIndexV2ITree(records, 1)
	if err != nil { t.Fatal(err) }
	if tree.LeafPageCount != uint64(ArchiveIndexV2IInternalCapacity+2) || tree.InternalPageCount != 3 || tree.Depth != 3 {
		t.Fatalf("multi-level tree dimensions wrong: leaves=%d internal=%d depth=%d", tree.LeafPageCount, tree.InternalPageCount, tree.Depth)
	}
	if err := ValidateArchiveIndexV2ITree(tree, 1); err != nil { t.Fatalf("valid tree rejected: %v", err) }
}

func TestArchiveIndexV2ITreeCanonicalBuildAndPageReuse(t *testing.T) {
	baseRecords := makeV2IRecords(ArchiveIndexV2ILeafCapacity)
	first, err := BuildArchiveIndexV2ITree(baseRecords, 1)
	if err != nil { t.Fatal(err) }
	nextRecords := append(append([]ArchiveIndexV2ILeaf(nil), baseRecords...), ArchiveIndexV2ILeaf{
		ID:ChunkID{255,255,255}, PackIndex:0, Offset:99999, StoredLength:32, PlainLength:32,
	})
	second, err := BuildArchiveIndexV2ITree(nextRecords, 1, first.Pages)
	if err != nil { t.Fatal(err) }
	reused := 0
	for id, page := range first.Pages {
		if next, ok := second.Pages[id]; ok && string(next) == string(page) { reused++ }
	}
	if reused == 0 { t.Fatal("unchanged leaf page was not content-address reused") }
	if second.ReusedPageCount != uint64(reused) { t.Fatalf("builder reuse count=%d, independently counted=%d", second.ReusedPageCount, reused) }
	reversed := append([]ArchiveIndexV2ILeaf(nil), nextRecords...)
	for i,j := 0,len(reversed)-1; i<j; i,j=i+1,j-1 { reversed[i],reversed[j]=reversed[j],reversed[i] }
	third, err := BuildArchiveIndexV2ITree(reversed, 1)
	if err != nil { t.Fatal(err) }
	if third.Root != second.Root { t.Fatal("tree identity depends on input order") }
}

func TestArchiveIndexV2ITreeRejectsInvalidReferencesAndUnreachablePages(t *testing.T) {
	records := makeV2IRecords(3)
	records[0].PackIndex = 1
	if _, err := BuildArchiveIndexV2ITree(records, 1); !errors.Is(err, ErrArchiveIndexV2ITree) { t.Fatalf("out-of-range pack index accepted: %v", err) }
	records = makeV2IRecords(3)
	records[1].ID = records[0].ID
	if _, err := BuildArchiveIndexV2ITree(records, 1); !errors.Is(err, ErrArchiveIndexV2ITree) { t.Fatalf("duplicate chunk ID accepted: %v", err) }
	tree, err := BuildArchiveIndexV2ITree(makeV2IRecords(ArchiveIndexV2ILeafCapacity+1), 1)
	if err != nil { t.Fatal(err) }
	tree.Pages[ArchiveIndexV2IPageID{99}] = make([]byte, ArchiveIndexV2IPageSize)
	if err := ValidateArchiveIndexV2ITree(tree, 1); !errors.Is(err, ErrArchiveIndexV2ITree) { t.Fatalf("unreachable page accepted: %v", err) }
}

func TestArchiveIndexV2ITreePrefixBucketsLocalizeSparseUpdates(t *testing.T) {
	records := make([]ArchiveIndexV2ILeaf, 0, 16*50)
	for bucket := 0; bucket < 16; bucket++ {
		for i := 0; i < 50; i++ {
			records = append(records, ArchiveIndexV2ILeaf{
				ID: ChunkID{byte(bucket << 4), 0, byte(i), 0x55},
				PackIndex: 0, Offset: uint64(bucket*50+i)*64, StoredLength: 32, PlainLength: 32,
			})
		}
	}
	first, err := BuildArchiveIndexV2ITree(records, 1)
	if err != nil { t.Fatal(err) }
	updated := append([]ArchiveIndexV2ILeaf(nil), records...)
	updated = append(updated, ArchiveIndexV2ILeaf{
		ID: ChunkID{0x30, 0, 50, 0x55}, PackIndex: 0,
		Offset: 999999, StoredLength: 32, PlainLength: 32,
	})
	second, err := BuildArchiveIndexV2ITree(updated, 1, first.Pages)
	if err != nil { t.Fatal(err) }
	if second.LeafPageCount != first.LeafPageCount {
		t.Fatalf("single-bucket insertion changed global leaf page count: %d -> %d", first.LeafPageCount, second.LeafPageCount)
	}
	if second.ReusedPageCount < 15 {
		t.Fatalf("single-bucket insertion failed to reuse untouched leaf pages: reused=%d", second.ReusedPageCount)
	}
	if err := ValidateArchiveIndexV2ITree(second, 1); err != nil { t.Fatal(err) }
}

func TestArchiveIndexV2ITreeSparseAppendReusesLargeMajorityOfPages(t *testing.T) {
	baseRecords := make([]ArchiveIndexV2ILeaf, 100000)
	for i := range baseRecords {
		bucket, sequence := i%16, i/16
		baseRecords[i] = ArchiveIndexV2ILeaf{
			ID: ChunkID{byte(bucket << 4), byte(sequence >> 16), byte(sequence >> 8), byte(sequence)},
			PackIndex: 0, Offset: uint64(i)*64, StoredLength: 32, PlainLength: 32,
		}
	}
	first, err := BuildArchiveIndexV2ITree(baseRecords, 1)
	if err != nil { t.Fatal(err) }
	updated := append([]ArchiveIndexV2ILeaf(nil), baseRecords...)
	// Append at the end of bucket 3. Other buckets and earlier pages in this
	// bucket must remain byte-identical.
	updated = append(updated, ArchiveIndexV2ILeaf{
		ID: ChunkID{0x30, 0, 0x18, 0x6a}, PackIndex: 0,
		Offset: 90000000, StoredLength: 32, PlainLength: 32,
	})
	second, err := BuildArchiveIndexV2ITree(updated, 1, first.Pages)
	if err != nil { t.Fatal(err) }
	if second.ReusedPageCount < 1000 {
		t.Fatalf("single-bucket sparse append reused too few pages: reused=%d total=%d", second.ReusedPageCount, len(second.Pages))
	}
	if err := ValidateArchiveIndexV2ITree(second, 1); err != nil { t.Fatal(err) }
}
