package storagebench

import (
	"fmt"
	"testing"
)

func archiveIndexV2IMetadataFixture(n, packs int) ([]ArchiveIndexV2ILeaf, uint32) {
	records := make([]ArchiveIndexV2ILeaf, n)
	for i := range records {
		records[i] = ArchiveIndexV2ILeaf{
			ID:ChunkID{byte(i>>24), byte(i>>16), byte(i>>8), byte(i), 0x7d},
			PackIndex:uint32(i%packs), Offset:uint64(i)*128, StoredLength:96, PlainLength:96,
		}
	}
	return records, uint32(packs)
}

func TestArchiveIndexV2IMetadataAccounting(t *testing.T) {
	const entries, packs = 10000, 8
	records, packCount := archiveIndexV2IMetadataFixture(entries, packs)
	tree, err := BuildArchiveIndexV2ITree(records, packCount)
	if err != nil { t.Fatal(err) }
	flatBytes := uint64(16 + entries*80 + 32)
	dictionaryBytes := uint64(16 + packs*32 + 32)
	pagedBytes := uint64(len(tree.Pages)*ArchiveIndexV2IPageSize) + dictionaryBytes
	if pagedBytes >= flatBytes {
		t.Fatalf("paged metadata did not beat flat table: pages=%d paged=%d flat=%d", len(tree.Pages), pagedBytes, flatBytes)
	}
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil { t.Fatal(err) }
	t.Logf("entries=%d packs=%d leaf_pages=%d internal_pages=%d depth=%d page_bytes=%d dictionary_bytes=%d V2I_total=%d flat_SLPR=%d reduction=%.2f%%",
		entries, packs, tree.LeafPageCount, tree.InternalPageCount, tree.Depth, len(tree.Pages)*ArchiveIndexV2IPageSize,
		dictionaryBytes, pagedBytes, flatBytes, 100*(1-float64(pagedBytes)/float64(flatBytes)))
}

func BenchmarkArchiveIndexV2ITreeBuild(b *testing.B) {
	for _, n := range []int{1000, 10000, 100000} {
		records, packCount := archiveIndexV2IMetadataFixture(n, 32)
		b.Run(fmt.Sprintf("entries_%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := BuildArchiveIndexV2ITree(records, packCount); err != nil { b.Fatal(err) }
			}
		})
	}
}
