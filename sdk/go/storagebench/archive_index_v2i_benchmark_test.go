package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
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
	if err != nil {
		t.Fatal(err)
	}
	dictionary := ArchiveIndexV2IPackDictionary{PackIDs: make([]ArchivePackID, packs)}
	for i := range dictionary.PackIDs {
		dictionary.PackIDs[i][0] = byte(i + 1)
	}
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil {
		t.Fatal(err)
	}
	dictionaryHash := sha256.Sum256(dictionaryBytes)
	var archiveGeneration [32]byte
	archiveGeneration[0] = 1
	manifestBytes, generation, err := EncodeArchiveIndexV2IGenerationManifest(ArchiveIndexV2IGenerationManifest{
		ArchiveGeneration: archiveGeneration,
		Root: tree.Root,
		DictionaryHash: dictionaryHash,
		DictionarySize: uint64(len(dictionaryBytes)),
		EntryCount: tree.EntryCount,
		PageCount: uint64(len(tree.Pages)),
		Depth: tree.Depth,
	})
	if err != nil {
		t.Fatal(err)
	}
	headBytes, err := EncodeArchiveIndexV2IGenerationHead(ArchiveIndexV2IGenerationHead{
		Generation: generation,
		ManifestHash: sha256.Sum256(manifestBytes),
	})
	if err != nil {
		t.Fatal(err)
	}
	flatBytes := uint64(16 + entries*80 + 32)
	pageBytes := uint64(len(tree.Pages) * ArchiveIndexV2IPageSize)
	pagedBytes := pageBytes + uint64(len(dictionaryBytes)+len(manifestBytes)+len(headBytes))
	if pagedBytes >= flatBytes {
		t.Fatalf("candidate V2I replacement encoding exceeds flat table: pages=%d candidate=%d flat=%d", len(tree.Pages), pagedBytes, flatBytes)
	}
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		t.Fatal(err)
	}
	candidateSavings := 100 * (1 - float64(pagedBytes)/float64(flatBytes))
	currentCombined := flatBytes + pagedBytes
	currentOverhead := 100 * float64(pagedBytes) / float64(flatBytes)
	t.Logf("entries=%d packs=%d leaf_pages=%d internal_pages=%d depth=%d page_bytes=%d dictionary_bytes=%d manifest_bytes=%d head_bytes=%d V2I_candidate=%d flat_SLPR=%d candidate_replacement_savings=%.2f%% current_additive_total=%d current_additive_overhead=%.2f%%",
		entries, packs, tree.LeafPageCount, tree.InternalPageCount, tree.Depth, pageBytes,
		len(dictionaryBytes), len(manifestBytes), len(headBytes), pagedBytes, flatBytes,
		candidateSavings, currentCombined, currentOverhead)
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
	archiveGeneration, err := PublishArchivePackV2Generation(base, "", archive)
	if err != nil {
		tb.Fatal(err)
	}
	metadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		tb.Fatal(err)
	}
	records, dictionary, err := BuildArchiveIndexV2IRecords(metadata.Locations, ArchiveIndexV2IPackDictionary{})
	if err != nil {
		tb.Fatal(err)
	}
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil {
		tb.Fatal(err)
	}
	raw, err := hex.DecodeString(archiveGeneration)
	if err != nil || len(raw) != 32 {
		tb.Fatalf("invalid V2 generation name: %v", err)
	}
	var archiveID [32]byte
	copy(archiveID[:], raw)
	if _, err := PublishArchiveIndexV2IGeneration(base, "", archiveID, tree, dictionary); err != nil {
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
