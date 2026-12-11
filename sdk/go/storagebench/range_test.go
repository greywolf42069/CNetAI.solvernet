package storagebench

import (
	"bytes"
	"errors"
	"compress/flate"
	"testing"
)

func TestRandomRangeReadersMatchFullReconstruction(t *testing.T) {
	cfg := CDCConfig{MinChunkSize: 1024, AvgChunkSize: 4096, MaxChunkSize: 16384}
	for _, fixture := range BuildMutationCorpus() {
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			fixedManifest, fixedChunks, err := Chunkify(object, 4096)
			if err != nil { t.Fatal(err) }
			fixedAvailable, _, err := DeduplicateChunks(fixedChunks)
			if err != nil { t.Fatal(err) }

			cdcManifest, cdcChunks, err := ContentDefinedChunkify(object, cfg)
			if err != nil { t.Fatal(err) }
			cdcAvailable, _, err := DeduplicateChunks(cdcChunks)
			if err != nil { t.Fatal(err) }

			var segments []SchemaSegment
			if bytes.Equal(object, fixture.Before) { segments = fixture.BeforeSegments } else { segments = fixture.AfterSegments }
			schemaManifest, schemaChunks, err := SchemaAwareChunkify(segments, 4096)
			if err != nil { t.Fatal(err) }
			schemaAvailable, _, err := DeduplicateChunks(schemaChunks)
			if err != nil { t.Fatal(err) }

			ranges := deterministicRanges(uint64(len(object)))
			for _, rg := range ranges {
				want := object[int(rg[0]):int(rg[0]+rg[1])]
				checks := []struct {
					name string
					read func() (RangeRead, error)
				}{
					{"fixed", func() (RangeRead, error) { return ReadFixedRange(fixedManifest, fixedAvailable, rg[0], rg[1]) }},
					{"cdc", func() (RangeRead, error) { return ReadCDCRange(cdcManifest, cdcAvailable, rg[0], rg[1]) }},
					{"schema", func() (RangeRead, error) { return ReadSchemaRange(schemaManifest, schemaAvailable, rg[0], rg[1]) }},
				}
				for _, check := range checks {
					got, err := check.read()
					if err != nil { t.Fatalf("%s/%s range %v: %v", fixture.Name, check.name, rg, err) }
					if !bytes.Equal(got.Data, want) { t.Fatalf("%s/%s range %v differs", fixture.Name, check.name, rg) }
					if got.ChunksFetched == 0 && rg[1] != 0 { t.Fatalf("%s/%s fetched no chunks for non-empty range", fixture.Name, check.name) }
					if got.BytesFetched < uint64(len(got.Data)) { t.Fatalf("%s/%s fetched fewer bytes than returned", fixture.Name, check.name) }
				}
			}
		}
	}
}

func TestRandomRangeReadsFetchOnlyIntersectingChunks(t *testing.T) {
	data := deterministicBytes(15*4096, 0x5eed)
	m, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	available, _, err := DeduplicateChunks(chunks)
	if err != nil { t.Fatal(err) }
	offset, length := uint64(1500), uint64(100)
	first := offset / uint64(m.ChunkSize)
	last := (offset+length-1) / uint64(m.ChunkSize)
	for i, id := range m.Chunks {
		if uint64(i) < first || uint64(i) > last { delete(available, id) }
	}
	got, err := ReadFixedRange(m, available, offset, length)
	if err != nil { t.Fatalf("unrelated missing chunks should not block range read: %v", err) }
	if got.ChunksFetched != last-first+1 { t.Fatalf("fetched %d chunks, want %d", got.ChunksFetched, last-first+1) }
	if !bytes.Equal(got.Data, data[int(offset):int(offset+length)]) { t.Fatal("range bytes differ") }
}

func TestCDCRangeAndSchemaRangeSkipUnrelatedMissingChunks(t *testing.T) {
	data := deterministicBytes(15*4096, 0x5eed)
	offset, length := uint64(1500), uint64(100)
	cfg := CDCConfig{MinChunkSize: 256, AvgChunkSize: 1024, MaxChunkSize: 4096}
	cdc, cdcChunks, err := ContentDefinedChunkify(data, cfg)
	if err != nil { t.Fatal(err) }
	cdcAvailable, _, err := DeduplicateChunks(cdcChunks)
	if err != nil { t.Fatal(err) }
	var start uint64
	for i, id := range cdc.Chunks {
		end := start+uint64(cdc.ChunkLengths[i])
		if end <= offset || start >= offset+length { delete(cdcAvailable, id) }
		start = end
	}
	got, err := ReadCDCRange(cdc, cdcAvailable, offset, length)
	if err != nil { t.Fatalf("CDC unrelated missing chunks: %v", err) }
	if !bytes.Equal(got.Data, data[int(offset):int(offset+length)]) { t.Fatal("CDC range differs") }

	segments := make([]SchemaSegment, 15)
	for i := range segments { segments[i] = SchemaSegment{Kind: 1, Data: append([]byte(nil), data[i*4096:(i+1)*4096]...)} }
	schema, schemaChunks, err := SchemaAwareChunkify(segments, 1024)
	if err != nil { t.Fatal(err) }
	schemaAvailable, _, err := DeduplicateChunks(schemaChunks)
	if err != nil { t.Fatal(err) }
	var global uint64
	for _, segment := range schema.Segments {
		var local uint64
		for i, id := range segment.Chunks {
			chunkEnd := global+local+uint64(segment.ChunkLengths[i])
			chunkStart := global+local
			if chunkEnd <= offset || chunkStart >= offset+length { delete(schemaAvailable, id) }
			local += uint64(segment.ChunkLengths[i])
		}
		global += segment.Length
	}
	got, err = ReadSchemaRange(schema, schemaAvailable, offset, length)
	if err != nil { t.Fatalf("schema unrelated missing chunks: %v", err) }
	if !bytes.Equal(got.Data, data[int(offset):int(offset+length)]) { t.Fatal("schema range differs") }
}

func TestRandomRangeRejectsInvalidRangesAndCorruptRelevantChunks(t *testing.T) {
	data := bytes.Repeat([]byte("bounded range reader "), 512)
	m, chunks, err := Chunkify(data, 256)
	if err != nil { t.Fatal(err) }
	available, _, err := DeduplicateChunks(chunks)
	if err != nil { t.Fatal(err) }
	for _, rg := range [][2]uint64{{uint64(len(data))+1, 0}, {uint64(len(data)), 1}, {^uint64(0), 1}} {
		if _, err := ReadFixedRange(m, available, rg[0], rg[1]); !errors.Is(err, ErrReconstructionTooLarge) {
			t.Fatalf("range %v: expected bounds error, got %v", rg, err)
		}
	}
	corrupt := make(map[ChunkID][]byte, len(available))
	for id, chunk := range available { corrupt[id] = append([]byte(nil), chunk...) }
	corrupt[m.Chunks[1]][0] ^= 1
	if _, err := ReadFixedRange(m, corrupt, uint64(m.ChunkSize), 10); !errors.Is(err, ErrChunkHashMismatch) {
		t.Fatalf("corrupt relevant chunk: %v", err)
	}
	missing := make(map[ChunkID][]byte, len(available))
	for id, chunk := range available { missing[id] = chunk }
	delete(missing, m.Chunks[2])
	if _, err := ReadFixedRange(m, missing, uint64(2*m.ChunkSize), 10); !errors.Is(err, ErrChunkMissing) {
		t.Fatalf("missing relevant chunk: %v", err)
	}
}

func TestCompressedRandomRangeReadersVerifyAndBoundDecompression(t *testing.T) {
	cfg := CDCConfig{MinChunkSize: 256, AvgChunkSize: 1024, MaxChunkSize: 4096}
	for _, fixture := range BuildMutationCorpus() {
		object := fixture.After
		offset, length := uint64(len(object)/2), uint64(256)
		if offset+length > uint64(len(object)) { length = uint64(len(object))-offset }
		fixed, fixedChunks, err := Chunkify(object, 4096)
		if err != nil { t.Fatal(err) }
		cdc, cdcChunks, err := ContentDefinedChunkify(object, cfg)
		if err != nil { t.Fatal(err) }
		schema, schemaChunks, err := SchemaAwareChunkify(fixture.AfterSegments, 4096)
		if err != nil { t.Fatal(err) }
		cases := []struct {
			name string
			chunks []Chunk
			read func(CompressedChunkStore) (RangeRead, error)
		}{
			{"fixed", fixedChunks, func(s CompressedChunkStore) (RangeRead, error) { return ReadFixedRangeCompressed(fixed, s, offset, length) }},
			{"cdc", cdcChunks, func(s CompressedChunkStore) (RangeRead, error) { return ReadCDCRangeCompressed(cdc, s, offset, length) }},
			{"schema", schemaChunks, func(s CompressedChunkStore) (RangeRead, error) { return ReadSchemaRangeCompressed(schema, s, offset, length) }},
		}
		for _, tc := range cases {
			store, err := CompressChunkStore(tc.chunks)
			if err != nil { t.Fatalf("%s/%s compress: %v", fixture.Name, tc.name, err) }
			got, err := tc.read(store)
			if err != nil { t.Fatalf("%s/%s read: %v", fixture.Name, tc.name, err) }
			if !bytes.Equal(got.Data, object[int(offset):int(offset+length)]) { t.Fatalf("%s/%s compressed range differs", fixture.Name, tc.name) }
			if got.BytesFetched == 0 || got.BytesDecompressed < length { t.Fatalf("%s/%s missing I/O accounting: %+v", fixture.Name, tc.name, got) }
		}
	}
}

func TestCompressedRangeReaderRejectsMissingAndOversizedChunkPayload(t *testing.T) {
	data := deterministicBytes(8192, 0xabc123)
	m, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	store, err := CompressChunkStore(chunks)
	if err != nil { t.Fatal(err) }
	offset, length := uint64(2048), uint64(64)
	delete(store, m.Chunks[2])
	if _, err := ReadFixedRangeCompressed(m, store, offset, length); !errors.Is(err, ErrChunkMissing) {
		t.Fatalf("missing compressed chunk: %v", err)
	}
	store, err = CompressChunkStore(chunks)
	if err != nil { t.Fatal(err) }
	var bomb bytes.Buffer
	w, err := flate.NewWriter(&bomb, flate.DefaultCompression)
	if err != nil { t.Fatal(err) }
	if _, err := w.Write(bytes.Repeat([]byte("x"), 1<<20)); err != nil { t.Fatal(err) }
	if err := w.Close(); err != nil { t.Fatal(err) }
	store[m.Chunks[2]] = bomb.Bytes()
	if _, err := ReadFixedRangeCompressed(m, store, offset, length); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("oversized decompression: %v", err)
	}
}

func TestRandomRangeHandlesEmptyAndWholeObjectRanges(t *testing.T) {
	data := []byte("small object")
	m, chunks, err := Chunkify(data, 4)
	if err != nil { t.Fatal(err) }
	available, _, err := DeduplicateChunks(chunks)
	if err != nil { t.Fatal(err) }
	empty, err := ReadFixedRange(m, available, uint64(len(data)), 0)
	if err != nil || len(empty.Data) != 0 || empty.ChunksFetched != 0 { t.Fatalf("empty range: %+v %v", empty, err) }
	full, err := ReadFixedRange(m, available, 0, uint64(len(data)))
	if err != nil || !bytes.Equal(full.Data, data) { t.Fatalf("full range: %v", err) }
}

func deterministicRanges(total uint64) [][2]uint64 {
	if total == 0 { return [][2]uint64{{0, 0}} }
	lengths := []uint64{1, 17, 256, 4096, 8192}
	ranges := make([][2]uint64, 0, len(lengths)+3)
	for i, n := range lengths {
		if n > total { n = total }
		offset := uint64(i*7919) % (total-n+1)
		ranges = append(ranges, [2]uint64{offset, n})
	}
	ranges = append(ranges, [2]uint64{0, total}, [2]uint64{total, 0}, [2]uint64{total/2, total-total/2})
	return ranges
}

func BenchmarkRandomRangeReconstruction(b *testing.B) {
	cfg := CDCConfig{MinChunkSize: 1024, AvgChunkSize: 4096, MaxChunkSize: 16384}
	for _, fixture := range BuildMutationCorpus() {
		object := fixture.After
		fixed, fixedChunks, err := Chunkify(object, 4096)
		if err != nil { b.Fatal(err) }
		fixedAvailable, _, err := DeduplicateChunks(fixedChunks)
		if err != nil { b.Fatal(err) }
		cdc, cdcChunks, err := ContentDefinedChunkify(object, cfg)
		if err != nil { b.Fatal(err) }
		cdcAvailable, _, err := DeduplicateChunks(cdcChunks)
		if err != nil { b.Fatal(err) }
		schema, schemaChunks, err := SchemaAwareChunkify(fixture.AfterSegments, 4096)
		if err != nil { b.Fatal(err) }
		schemaAvailable, _, err := DeduplicateChunks(schemaChunks)
		if err != nil { b.Fatal(err) }
		fixedCompressed, err := CompressChunkStore(fixedChunks)
		if err != nil { b.Fatal(err) }
		cdcCompressed, err := CompressChunkStore(cdcChunks)
		if err != nil { b.Fatal(err) }
		schemaCompressed, err := CompressChunkStore(schemaChunks)
		if err != nil { b.Fatal(err) }
		offset := uint64(len(object)/2)
		length := uint64(256)
		if offset+length > uint64(len(object)) { length = uint64(len(object))-offset }
		cases := []struct {
			name string
			read func() (RangeRead, error)
		}{
			{"fixed-4k", func() (RangeRead, error) { return ReadFixedRange(fixed, fixedAvailable, offset, length) }},
			{"cdc-4k", func() (RangeRead, error) { return ReadCDCRange(cdc, cdcAvailable, offset, length) }},
			{"schema-4k", func() (RangeRead, error) { return ReadSchemaRange(schema, schemaAvailable, offset, length) }},
			{"fixed-4k-deflate", func() (RangeRead, error) { return ReadFixedRangeCompressed(fixed, fixedCompressed, offset, length) }},
			{"cdc-4k-deflate", func() (RangeRead, error) { return ReadCDCRangeCompressed(cdc, cdcCompressed, offset, length) }},
			{"schema-4k-deflate", func() (RangeRead, error) { return ReadSchemaRangeCompressed(schema, schemaCompressed, offset, length) }},
		}
		for _, tc := range cases {
			b.Run(fixture.Name+"/"+tc.name, func(b *testing.B) {
				first, err := tc.read()
				if err != nil { b.Fatal(err) }
				b.SetBytes(int64(length))
				b.ReportAllocs()
				b.ResetTimer()
				b.ReportMetric(float64(first.BytesFetched), "stored-chunk-B/op")
				b.ReportMetric(float64(first.BytesDecompressed), "decompressed-B/op")
				b.ReportMetric(float64(first.ChunksFetched), "chunks/op")
				b.ReportMetric(float64(length), "requested-B/op")
				b.ReportMetric(float64(len(object)), "full-object-B/op")
				b.ReportMetric(float64(first.BytesFetched)/float64(length), "stored-read-amplification")
				for i := 0; i < b.N; i++ {
					if _, err := tc.read(); err != nil { b.Fatal(err) }
				}
			})
		}
	}
}
