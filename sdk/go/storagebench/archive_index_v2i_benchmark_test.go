package storagebench

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"runtime"
	"sort"
	"testing"
)

func archiveIndexV2IMetadataFixture(n, packs int) ([]ArchiveIndexV2ILeaf, uint32) {
	records := make([]ArchiveIndexV2ILeaf, n)
	for i := range records {
		records[i] = ArchiveIndexV2ILeaf{
			ID:ChunkID(sha256.Sum256([]byte(fmt.Sprintf("solvernet-v2i-metadata-chunk-%08d", i)))),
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
	dictionary := ArchiveIndexV2IPackDictionary{PackIDs: make([]ArchivePackID, packs)}
	for i := range dictionary.PackIDs { dictionary.PackIDs[i][0] = byte(i + 1) }
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil { t.Fatal(err) }
	dictionaryHash := sha256.Sum256(dictionaryBytes)
	manifestBytes, generation, err := EncodeArchiveGenerationV2ManifestV3(ArchiveGenerationV2ManifestV3{
		Root: tree.Root, DictionaryHash: dictionaryHash, DictionarySize: uint64(len(dictionaryBytes)),
		EntryCount: tree.EntryCount, PageCount: uint64(len(tree.Pages)), Depth: tree.Depth,
	})
	if err != nil { t.Fatal(err) }
	headBytes, err := EncodeArchiveGenerationV2Head(ArchiveGenerationV2Head{
		Generation: generation, ManifestHash: sha256.Sum256(manifestBytes),
	})
	if err != nil { t.Fatal(err) }
	flatRefsBytes := uint64(16 + entries*80 + 32)
	flatTotal := flatRefsBytes + archiveV2ManifestSize + archiveV2HeadSize
	var pageBytes uint64
	for _, page := range tree.Pages {
		stored, err := encodeArchiveIndexV2IPageStorage(page)
		if err != nil { t.Fatal(err) }
		pageBytes += uint64(len(stored))
	}
	v3Total := pageBytes + uint64(len(dictionaryBytes)+len(manifestBytes)+len(headBytes))
	if v3Total >= flatTotal {
		t.Fatalf("V3 authoritative index did not beat legacy flat metadata: pages=%d v3=%d legacy=%d", len(tree.Pages), v3Total, flatTotal)
	}
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil { t.Fatal(err) }
	savings := 100 * (1 - float64(v3Total)/float64(flatTotal))
	t.Logf("entries=%d packs=%d leaf_pages=%d internal_pages=%d depth=%d page_bytes=%d dictionary_bytes=%d v3_manifest_bytes=%d shared_head_bytes=%d V3_total=%d legacy_flat_refs=%d legacy_manifest_bytes=%d legacy_head_bytes=%d legacy_total=%d realized_metadata_reduction=%.2f%%",
		entries, packs, tree.LeafPageCount, tree.InternalPageCount, tree.Depth, pageBytes,
		len(dictionaryBytes), len(manifestBytes), len(headBytes), v3Total, flatRefsBytes,
		archiveV2ManifestSize, archiveV2HeadSize, flatTotal, savings)
}

func BenchmarkArchiveIndexV2ITreeBuild(b *testing.B) {
	for _, n := range []int{1000, 10000, 100000, 1000000} {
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

func buildArchiveIndexV2IBenchmarkFixture(tb testing.TB, entries int) (string, []ChunkID) {
	tb.Helper()
	base := tb.TempDir()
	chunks := make([]Chunk, entries)
	ids := make([]ChunkID, entries)
	for i := 0; i < entries; i++ {
		data := []byte(fmt.Sprintf("solvernet-v2i-benchmark-chunk-%08d", i))
		id := chunkID(data)
		chunks[i] = Chunk{ID: id, Data: data}
		ids[i] = id
	}
	archive, err := BuildArchivePackV2(chunks, nil)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := PublishArchivePackV2Generation(base, "", archive); err != nil {
		tb.Fatal(err)
	}
	return base, ids
}

func BenchmarkArchiveIndexV2ISnapshotOpen(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 10000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snapshot, err := OpenArchiveIndexV2ISnapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2ISnapshotLookup(b *testing.B) {
	base, ids := buildArchiveIndexV2IBenchmarkFixture(b, 10000)
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		b.Fatal(err)
	}
	defer snapshot.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := snapshot.Lookup(ids[i%len(ids)]); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2ISnapshotRead32(b *testing.B) {
	base, ids := buildArchiveIndexV2IBenchmarkFixture(b, 10000)
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		b.Fatal(err)
	}
	defer snapshot.Close()
	readIDs := ids[:32]
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := snapshot.ReadChunks(readIDs); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2IPackSnapshotOpenBaseline(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 10000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snapshot, err := OpenArchivePackV2Snapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2ISnapshotRange32(b *testing.B) {
	base, ids := buildArchiveIndexV2IBenchmarkFixture(b, 10000)
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	start, end := ids[1000], ids[1031]
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		b.Fatal(err)
	}
	defer snapshot.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := snapshot.Range(start, end, 0); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2ISnapshotOpen100k(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 100000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snapshot, err := OpenArchiveIndexV2ISnapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2IPackSnapshotOpenBaseline100k(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 100000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		snapshot, err := OpenArchivePackV2Snapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkArchiveIndexV2ISnapshotRetainedHeap100k(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 100000)
	b.ReportAllocs()
	b.ResetTimer()
	var retained int64
	for i := 0; i < b.N; i++ {
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		snapshot, err := OpenArchiveIndexV2ISnapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		runtime.KeepAlive(snapshot)
		retained = int64(after.HeapAlloc) - int64(before.HeapAlloc)
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(retained), "retained-B")
}

func BenchmarkArchiveIndexV2IPackSnapshotRetainedHeap100k(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 100000)
	b.ReportAllocs()
	b.ResetTimer()
	var retained int64
	for i := 0; i < b.N; i++ {
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		snapshot, err := OpenArchivePackV2Snapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		runtime.KeepAlive(snapshot)
		retained = int64(after.HeapAlloc) - int64(before.HeapAlloc)
		if err := snapshot.Close(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(retained), "retained-B")
}

func BenchmarkArchiveIndexV2ITreeSparseUpdate100k(b *testing.B) {
	const entries, packs = 100000, 8
	records := make([]ArchiveIndexV2ILeaf, entries)
	for i := range records {
		bucket, sequence := i%16, i/16
		records[i] = ArchiveIndexV2ILeaf{
			ID: ChunkID{byte(bucket << 4), byte(sequence >> 16), byte(sequence >> 8), byte(sequence)},
			PackIndex: uint32(i % packs), Offset: uint64(i) * 128,
			StoredLength: 96, PlainLength: 96,
		}
	}
	previous, err := BuildArchiveIndexV2ITree(records, packs)
	if err != nil { b.Fatal(err) }
	updated := append([]ArchiveIndexV2ILeaf(nil), records...)
	updated = append(updated, ArchiveIndexV2ILeaf{
		ID: ChunkID{0x30, 0, 0x18, 0x6a}, PackIndex: 3,
		Offset: uint64(entries) * 128, StoredLength: 96, PlainLength: 96,
	})
	b.ReportAllocs()
	b.ResetTimer()
	var reused, newPages uint64
	for i := 0; i < b.N; i++ {
		next, err := BuildArchiveIndexV2ITree(updated, packs, previous.Pages)
		if err != nil { b.Fatal(err) }
		reused = next.ReusedPageCount
		newPages = uint64(len(next.Pages)) - reused
	}
	b.ReportMetric(float64(reused), "reused-pages/op")
	b.ReportMetric(float64(newPages), "new-pages/op")
	b.ReportMetric(float64(len(previous.Pages)), "base-pages")
}

func BenchmarkArchiveIndexV2ISnapshotScale1M(b *testing.B) {
	base, _ := buildArchiveIndexV2IBenchmarkFixture(b, 1000000)
	b.Run("v3-open", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			snapshot, err := OpenArchiveIndexV2ISnapshot(base)
			if err != nil { b.Fatal(err) }
			if err := snapshot.Close(); err != nil { b.Fatal(err) }
		}
	})
	b.Run("v2-open-baseline", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			snapshot, err := OpenArchivePackV2Snapshot(base)
			if err != nil { b.Fatal(err) }
			if err := snapshot.Close(); err != nil { b.Fatal(err) }
		}
	})
	b.Run("v3-retained-heap", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		var retained int64
		for i := 0; i < b.N; i++ {
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)
			snapshot, err := OpenArchiveIndexV2ISnapshot(base)
			if err != nil { b.Fatal(err) }
			runtime.GC()
			var after runtime.MemStats
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(snapshot)
			retained = int64(after.HeapAlloc) - int64(before.HeapAlloc)
			if err := snapshot.Close(); err != nil { b.Fatal(err) }
		}
		b.ReportMetric(float64(retained), "retained-B")
	})
	b.Run("v2-retained-heap", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		var retained int64
		for i := 0; i < b.N; i++ {
			runtime.GC()
			var before runtime.MemStats
			runtime.ReadMemStats(&before)
			snapshot, err := OpenArchivePackV2Snapshot(base)
			if err != nil { b.Fatal(err) }
			runtime.GC()
			var after runtime.MemStats
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(snapshot)
			retained = int64(after.HeapAlloc) - int64(before.HeapAlloc)
			if err := snapshot.Close(); err != nil { b.Fatal(err) }
		}
		b.ReportMetric(float64(retained), "retained-B")
	})
}

// BenchmarkArchiveIndexV2IIncrementalInternalReuse100k isolates internal-page
// churn under localized and distributed inserts. The current updater preserves
// unchanged leaves, then reconstructs internal levels from the ordered leaf
// fences; this benchmark measures how far that reconstruction propagates.
func BenchmarkArchiveIndexV2IIncrementalInternalReuse100k(b *testing.B) {
	const entries = 100000
	records := make([]ArchiveIndexV2ILeaf, entries)
	existing := make(map[ChunkID]struct{}, entries+64)
	for i := range records {
		id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf("solvernet-v2i-internal-reuse-base-%08d", i))))
		records[i] = ArchiveIndexV2ILeaf{
			ID: id, PackIndex: uint32(i % 8), Offset: uint64(i) * 128,
			StoredLength: 96, PlainLength: 96,
		}
		existing[id] = struct{}{}
	}
	previous, err := BuildArchiveIndexV2ITree(records, 8)
	if err != nil {
		b.Fatal(err)
	}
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
	baseByLevel := [8]uint64{}
	for _, raw := range previous.Pages {
		page, _, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || int(page.Level) >= len(baseByLevel) {
			b.Fatalf("decode base page level: %v", decodeErr)
		}
		baseByLevel[page.Level]++
	}
	for _, tc := range scenarios {
		b.Run(tc.name, func(b *testing.B) {
			updated := append([]ArchiveIndexV2ILeaf(nil), records...)
			seen := make(map[ChunkID]struct{}, len(existing)+len(tc.buckets)*tc.perBucket)
			for id := range existing {
				seen[id] = struct{}{}
			}
			for _, bucket := range tc.buckets {
				for ordinal := 0; ordinal < tc.perBucket; ordinal++ {
					for nonce := 0; ; nonce++ {
						id := ChunkID(sha256.Sum256([]byte(fmt.Sprintf(
							"solvernet-v2i-internal-reuse-insert-%02x-%02d-%08d", bucket, ordinal, nonce,
						))))
						if int(id[0]>>4) != bucket {
							continue
						}
						if _, collision := seen[id]; collision {
							continue
						}
						seen[id] = struct{}{}
						updated = append(updated, ArchiveIndexV2ILeaf{
							ID: id, PackIndex: 8,
							Offset: uint64(entries+bucket*tc.perBucket+ordinal) * 128,
							StoredLength: 96, PlainLength: 96,
						})
						break
					}
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			var newByLevel, reusedByLevel [8]uint64
			for i := 0; i < b.N; i++ {
				next, updateErr := UpdateArchiveIndexV2ITree(previous, updated, 9)
				if updateErr != nil {
					b.Fatal(updateErr)
				}
				newByLevel = [8]uint64{}
				reusedByLevel = [8]uint64{}
				for id, raw := range next.Pages {
					page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
					if decodeErr != nil || decodedID != id || int(page.Level) >= len(newByLevel) {
						b.Fatalf("decode updated page level: %v", decodeErr)
					}
					if _, reused := previous.Pages[id]; reused {
						reusedByLevel[page.Level]++
					} else {
						newByLevel[page.Level]++
					}
				}
				var reused uint64
				for _, count := range reusedByLevel {
					reused += count
				}
				if reused != next.ReusedPageCount {
					b.Fatalf("page reuse accounting mismatch: decoded=%d tree=%d", reused, next.ReusedPageCount)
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
			b.ReportMetric(float64(newPages), "new-pages/op")
			b.ReportMetric(float64(reusedPages), "reused-pages/op")
			b.ReportMetric(float64(len(updated)), "entries/op")
		})
	}
}
