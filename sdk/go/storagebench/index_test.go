package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

func TestChunkIndexBuildsSortedPackedEntriesAndLooksUpBatches(t *testing.T) {
	data := deterministicBytes(100*1024, 0x1ced)
	_, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	if len(index.Entries) != 100 { t.Fatalf("entries=%d want 100", len(index.Entries)) }
	var offset uint64
	for i, entry := range index.Entries {
		if i > 0 && bytes.Compare(index.Entries[i-1].ID[:], entry.ID[:]) >= 0 { t.Fatal("entries are not strictly sorted") }
		if entry.Offset != offset { t.Fatalf("entry %d offset=%d want %d", i, entry.Offset, offset) }
		if entry.StoredLength != entry.PlainLength { t.Fatalf("entry %d raw lengths differ", i) }
		offset += uint64(entry.StoredLength)
	}
	ids := []ChunkID{index.Entries[0].ID, index.Entries[84].ID, index.Entries[85].ID, index.Entries[99].ID, index.Entries[0].ID}
	found, stats := index.LookupMany(ids)
	if len(found) != 4 { t.Fatalf("found=%d want 4 unique IDs", len(found)) }
	_, withoutDuplicate := index.LookupMany(ids[:4])
	if stats.RecordsExamined != withoutDuplicate.RecordsExamined {
		t.Fatalf("duplicate lookup repeated index comparisons: %d vs %d", stats.RecordsExamined, withoutDuplicate.RecordsExamined)
	}
	if stats.IndexPagesRead != 3 { t.Fatalf("pages=%d want root plus two leaves", stats.IndexPagesRead) }
	if stats.IndexBytesRead != 3*ChunkIndexPageSize { t.Fatalf("index bytes=%d", stats.IndexBytesRead) }
	if stats.RecordsExamined == 0 { t.Fatal("expected binary-search record comparisons") }
	if _, ok := found[index.Entries[85].ID]; !ok { t.Fatal("missing lookup result") }
}

func TestChunkIndexUsesCompressedStoredLengths(t *testing.T) {
	data := bytes.Repeat([]byte("indexable structured state "), 4096)
	_, chunks, err := Chunkify(data, 4096)
	if err != nil { t.Fatal(err) }
	store, err := CompressChunkStore(chunks)
	if err != nil { t.Fatal(err) }
	lengths := make(map[ChunkID]uint32, len(store))
	for id, payload := range store { lengths[id] = uint32(len(payload)) }
	index, err := BuildChunkIndex(chunks, lengths)
	if err != nil { t.Fatal(err) }
	for _, entry := range index.Entries {
		if entry.StoredLength != lengths[entry.ID] || entry.PlainLength == 0 { t.Fatalf("bad compressed index entry: %+v", entry) }
	}
	if _, err := BuildChunkIndex(chunks, map[ChunkID]uint32{}); !errors.Is(err, ErrChunkMissing) {
		t.Fatalf("missing stored length: %v", err)
	}
}

func TestChunkIndexBuildsMultiLevelTreeBeyondSingleRootFanout(t *testing.T) {
	const count = chunkIndexEntriesPerPage*chunkIndexChildrenPerPage + 1
	chunks := make([]Chunk, count)
	for i := range chunks {
		data := make([]byte, 8)
		data[0] = byte(i >> 24)
		data[1] = byte(i >> 16)
		data[2] = byte(i >> 8)
		data[3] = byte(i)
		data[4] = 0xa5
		chunks[i] = Chunk{ID: chunkID(data), Data: data}
	}
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	if len(index.RootFences) != 2 { t.Fatalf("root fanout=%d want 2", len(index.RootFences)) }
	internalPages, leafPages := 0, 0
	for _, page := range index.Pages {
		if page.Level == 0 { leafPages++ } else if page.Level == 1 { internalPages++ }
	}
	if leafPages != chunkIndexChildrenPerPage+1 || internalPages != 2 {
		t.Fatalf("leaf/internal pages=%d/%d", leafPages, internalPages)
	}
	ids := []ChunkID{
		index.Entries[0].ID,
		index.Entries[chunkIndexEntriesPerPage*(chunkIndexChildrenPerPage-1)].ID,
		index.Entries[len(index.Entries)-1].ID,
	}
	found, stats := index.LookupMany(ids)
	if len(found) != len(ids) { t.Fatalf("found=%d want %d", len(found), len(ids)) }
	if stats.IndexPagesRead != 6 { t.Fatalf("pages=%d want root + 2 internal + 3 leaf pages", stats.IndexPagesRead) }
	if stats.IndexBytesRead != 6*ChunkIndexPageSize { t.Fatalf("index bytes=%d", stats.IndexBytesRead) }
}


func BenchmarkChunkIndexRangeLookup(b *testing.B) {
	cfg := CDCConfig{MinChunkSize: 1024, AvgChunkSize: 4096, MaxChunkSize: 16384}
	for _, fixture := range BuildMutationCorpus() {
		offset, length := uint64(len(fixture.After)/2), uint64(256)
		strategies := []struct {
			name string
			ids []ChunkID
			all []Chunk
		}{}
		fixedBefore, fixedChunksBefore, err := Chunkify(fixture.Before, 4096)
		if err != nil { b.Fatal(err) }
		fixedAfter, fixedChunksAfter, err := Chunkify(fixture.After, 4096)
		if err != nil { b.Fatal(err) }
		fixedAll := append(fixedChunksBefore, fixedChunksAfter...)
		strategies = append(strategies, struct{name string; ids []ChunkID; all []Chunk}{"fixed-4k", idsForFixedRange(fixedAfter, offset, length), fixedAll})

		cdcBefore, cdcChunksBefore, err := ContentDefinedChunkify(fixture.Before, cfg)
		if err != nil { b.Fatal(err) }
		cdcAfter, cdcChunksAfter, err := ContentDefinedChunkify(fixture.After, cfg)
		if err != nil { b.Fatal(err) }
		cdcAll := append(cdcChunksBefore, cdcChunksAfter...)
		strategies = append(strategies, struct{name string; ids []ChunkID; all []Chunk}{"cdc-4k", idsForCDCRange(cdcAfter, offset, length), cdcAll})
		_ = cdcBefore

		schemaBefore, schemaChunksBefore, err := SchemaAwareChunkify(fixture.BeforeSegments, 4096)
		if err != nil { b.Fatal(err) }
		schemaAfter, schemaChunksAfter, err := SchemaAwareChunkify(fixture.AfterSegments, 4096)
		if err != nil { b.Fatal(err) }
		schemaAll := append(schemaChunksBefore, schemaChunksAfter...)
		strategies = append(strategies, struct{name string; ids []ChunkID; all []Chunk}{"schema-4k", idsForSchemaRange(schemaAfter, offset, length), schemaAll})
		_ = fixedBefore
		_ = schemaBefore

		for _, strategy := range strategies {
			rawIndex, err := BuildChunkIndex(strategy.all, nil)
			if err != nil { b.Fatal(err) }
			compressed, err := CompressChunkStore(strategy.all)
			if err != nil { b.Fatal(err) }
			compressedLengths := make(map[ChunkID]uint32, len(compressed))
			for id, payload := range compressed { compressedLengths[id] = uint32(len(payload)) }
			compressedIndex, err := BuildChunkIndex(strategy.all, compressedLengths)
			if err != nil { b.Fatal(err) }
			cases := []struct{name string; index ChunkIndex}{
				{"raw", rawIndex}, {"deflate", compressedIndex},
			}
			for _, tc := range cases {
				b.Run(fixture.Name+"/"+strategy.name+"/"+tc.name, func(b *testing.B) {
					_, stats := tc.index.LookupMany(strategy.ids)
					b.ReportAllocs()
					b.ResetTimer()
					b.ReportMetric(float64(stats.IndexPagesRead), "index-pages/op")
					b.ReportMetric(float64(stats.IndexBytesRead), "index-read-B/op")
					b.ReportMetric(float64(stats.RecordsExamined), "index-comparisons/op")
					b.ReportMetric(float64(len(strategy.ids)), "chunk-lookups/op")
					for i := 0; i < b.N; i++ { tc.index.LookupMany(strategy.ids) }
				})
			}
		}
	}
}

func idsForFixedRange(m Manifest, offset, length uint64) []ChunkID {
	if length == 0 { return nil }
	first, last := offset/uint64(m.ChunkSize), (offset+length-1)/uint64(m.ChunkSize)
	ids := make([]ChunkID, 0, last-first+1)
	for i := first; i <= last; i++ { ids = append(ids, m.Chunks[int(i)]) }
	return ids
}

func idsForCDCRange(m CDCManifest, offset, length uint64) []ChunkID {
	if length == 0 { return nil }
	end, start := offset+length, uint64(0)
	ids := make([]ChunkID, 0)
	for i, id := range m.Chunks {
		chunkEnd := start+uint64(m.ChunkLengths[i])
		if chunkEnd > offset && start < end { ids = append(ids, id) }
		start = chunkEnd
	}
	return ids
}

func idsForSchemaRange(m SchemaManifest, offset, length uint64) []ChunkID {
	if length == 0 { return nil }
	end, segmentStart := offset+length, uint64(0)
	ids := make([]ChunkID, 0)
	for _, segment := range m.Segments {
		chunkStart := segmentStart
		for i, id := range segment.Chunks {
			chunkEnd := chunkStart+uint64(segment.ChunkLengths[i])
			if chunkEnd > offset && chunkStart < end { ids = append(ids, id) }
			chunkStart = chunkEnd
		}
		segmentStart += segment.Length
	}
	return ids
}
