package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

var testCDCConfig = CDCConfig{MinChunkSize: 1024, AvgChunkSize: 4096, MaxChunkSize: 16384}

func TestContentDefinedChunkifyDeterministicAndBounded(t *testing.T) {
	data := bytes.Repeat([]byte("solvernet canonical history, receipts, state deltas; "), 4096)
	m1, c1, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	m2, c2, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	if len(c1) == 0 || len(c1) != len(c2) { t.Fatal("unexpected chunk count") }
	for i := range c1 {
		if c1[i].ID != c2[i].ID || !bytes.Equal(c1[i].Data, c2[i].Data) { t.Fatalf("chunk %d is nondeterministic", i) }
		if (i < len(c1)-1 && uint32(len(c1[i].Data)) < testCDCConfig.MinChunkSize) || uint32(len(c1[i].Data)) > testCDCConfig.MaxChunkSize { t.Fatalf("chunk %d violates size bounds: %d", i, len(c1[i].Data)) }
	}
	if m1.Algorithm != CDCAlgorithmGearWindowV1 || m1.TotalLength != uint64(len(data)) { t.Fatal("manifest metadata mismatch") }
	for i := range m1.Chunks {
		if m1.Chunks[i] != m2.Chunks[i] || m1.ChunkLengths[i] != m2.ChunkLengths[i] { t.Fatalf("manifest entry %d differs", i) }
	}
}

func TestContentDefinedReconstructAndRejectMalformed(t *testing.T) {
	data := bytes.Repeat([]byte("immutable object payload "), 1024)
	m, chunks, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	available, _, err := DeduplicateChunks(chunks)
	if err != nil { t.Fatal(err) }
	got, err := ReconstructCDC(m, available, uint64(len(data)))
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, data) { t.Fatal("reconstructed bytes differ") }
	if _, err := ReconstructCDC(m, available, 1); !errors.Is(err, ErrReconstructionTooLarge) { t.Fatalf("byte limit: %v", err) }
	bad := m
	bad.ChunkLengths = bad.ChunkLengths[:len(bad.ChunkLengths)-1]
	if _, err := ReconstructCDC(bad, available, uint64(len(data))); !errors.Is(err, ErrManifestLength) { t.Fatalf("length list: %v", err) }
	bad = m
	bad.Algorithm++
	if _, err := ReconstructCDC(bad, available, uint64(len(data))); !errors.Is(err, ErrInvalidCDCConfig) { t.Fatalf("algorithm: %v", err) }
	bad = m
	bad.ChunkLengths = append([]uint32(nil), m.ChunkLengths...)
	bad.ChunkLengths[0]++
	if _, err := ReconstructCDC(bad, available, uint64(len(data))); !errors.Is(err, ErrManifestLength) { t.Fatalf("chunk length: %v", err) }
}

func TestContentDefinedRejectsInvalidConfigAndEmptyObject(t *testing.T) {
	for _, cfg := range []CDCConfig{{}, {MinChunkSize: 8, AvgChunkSize: 7, MaxChunkSize: 16}, {MinChunkSize: 8, AvgChunkSize: 12, MaxChunkSize: 16}, {MinChunkSize: 8, AvgChunkSize: 16, MaxChunkSize: 8}} {
		if _, _, err := ContentDefinedChunkify([]byte("x"), cfg); !errors.Is(err, ErrInvalidCDCConfig) { t.Fatalf("config %+v: %v", cfg, err) }
	}
	m, chunks, err := ContentDefinedChunkify(nil, testCDCConfig)
	if err != nil { t.Fatal(err) }
	if len(chunks) != 0 || m.TotalLength != 0 { t.Fatal("unexpected empty object") }
	got, err := ReconstructCDC(m, map[ChunkID][]byte{}, 0)
	if err != nil || len(got) != 0 { t.Fatalf("empty reconstruction: %v", err) }
}

func BenchmarkContentDefinedChunkDedup(b *testing.B) {
	for _, fixture := range BuildCorpus() {
		b.Run(fixture.Class, func(b *testing.B) {
			b.SetBytes(int64(2 * len(fixture.Data)))
			b.ReportAllocs()
			_, a, err := ContentDefinedChunkify(fixture.Data, testCDCConfig)
			if err != nil { b.Fatal(err) }
			_, c, err := ContentDefinedChunkify(fixture.Data, testCDCConfig)
			if err != nil { b.Fatal(err) }
			all := append(a, c...)
			unique, saved, err := DeduplicateChunks(all)
			if err != nil { b.Fatal(err) }
			var uniqueBytes uint64
			for _, chunk := range unique { uniqueBytes += uint64(len(chunk)) }
			manifestBytes := uint64(2 * (1 + 8 + 12 + 4*len(a) + 32*len(a)))
			b.ReportMetric(float64(uniqueBytes), "unique-B/op")
			b.ReportMetric(float64(manifestBytes), "manifest-B/op")
			b.ReportMetric(float64(saved), "dedup-saved-B/op")
			b.ReportMetric(float64(len(all)), "chunk-refs/op")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, left, err := ContentDefinedChunkify(fixture.Data, testCDCConfig)
				if err != nil { b.Fatal(err) }
				_, right, err := ContentDefinedChunkify(fixture.Data, testCDCConfig)
				if err != nil { b.Fatal(err) }
				if _, _, err := DeduplicateChunks(append(left, right...)); err != nil { b.Fatal(err) }
			}
		})
	}
}


func TestContentDefinedAllowsShortFinalChunkOnly(t *testing.T) {
	data := bytes.Repeat([]byte("z"), 17)
	shortManifest, shortChunks, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	if len(shortChunks) != 1 || uint32(len(shortChunks[0].Data)) >= testCDCConfig.MinChunkSize { t.Fatal("expected one short final chunk") }
	shortAvailable, _, err := DeduplicateChunks(shortChunks)
	if err != nil { t.Fatal(err) }
	if _, err := ReconstructCDC(shortManifest, shortAvailable, uint64(len(data))); err != nil { t.Fatal(err) }

	data = bytes.Repeat([]byte("z"), int(testCDCConfig.MinChunkSize)+17)
	m, chunks, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	if len(chunks) == 0 { t.Fatal("expected at least one chunk") }
	for i, chunk := range chunks {
		if uint32(len(chunk.Data)) > testCDCConfig.MaxChunkSize { t.Fatalf("chunk %d exceeds maximum", i) }
		if i < len(chunks)-1 && uint32(len(chunk.Data)) < testCDCConfig.MinChunkSize { t.Fatalf("non-final chunk %d below minimum", i) }
	}
	available, _, err := DeduplicateChunks(chunks)
	if err != nil { t.Fatal(err) }
	if _, err := ReconstructCDC(m, available, uint64(len(data))); err != nil { t.Fatal(err) }
}


func TestContentDefinedResynchronizesAfterPrefixInsertion(t *testing.T) {
	data := make([]byte, 2<<20)
	for i := range data { data[i] = byte((i*73 + i/17*29 + 11) & 0xff) }
	shifted := append([]byte{0xa5}, data...)
	_, original, err := ContentDefinedChunkify(data, testCDCConfig)
	if err != nil { t.Fatal(err) }
	_, changed, err := ContentDefinedChunkify(shifted, testCDCConfig)
	if err != nil { t.Fatal(err) }
	originalIDs := make(map[ChunkID]struct{}, len(original))
	for _, chunk := range original { originalIDs[chunk.ID] = struct{}{} }
	shared := 0
	for _, chunk := range changed { if _, ok := originalIDs[chunk.ID]; ok { shared++ } }
	fixedOriginal, _, err := Chunkify(data, 4096)
	if err != nil { t.Fatal(err) }
	fixedShifted, _, err := Chunkify(shifted, 4096)
	if err != nil { t.Fatal(err) }
	fixedIDs := make(map[ChunkID]struct{}, len(fixedOriginal.Chunks))
	for _, id := range fixedOriginal.Chunks { fixedIDs[id] = struct{}{} }
	fixedShared := 0
	for _, id := range fixedShifted.Chunks { if _, ok := fixedIDs[id]; ok { fixedShared++ } }
	if shared*2 < len(original) { t.Fatalf("CDC did not sufficiently resynchronize: %d shared of %d original chunks", shared, len(original)) }
	if shared <= fixedShared { t.Fatalf("CDC shared %d chunks, fixed chunking shared %d", shared, fixedShared) }
}


func BenchmarkInsertionShiftReuse(b *testing.B) {
	for _, fixture := range BuildCorpus() {
		b.Run(fixture.Class, func(b *testing.B) {
			shifted := make([]byte, len(fixture.Data)+1)
			shifted[0] = 0xa5
			copy(shifted[1:], fixture.Data)
			fixedA, fixedChunksA, err := Chunkify(fixture.Data, 4096)
			if err != nil { b.Fatal(err) }
			fixedB, fixedChunksB, err := Chunkify(shifted, 4096)
			if err != nil { b.Fatal(err) }
			cdcA, cdcChunksA, err := ContentDefinedChunkify(fixture.Data, testCDCConfig)
			if err != nil { b.Fatal(err) }
			cdcB, cdcChunksB, err := ContentDefinedChunkify(shifted, testCDCConfig)
			if err != nil { b.Fatal(err) }
			_, fixedSaved, err := DeduplicateChunks(append(fixedChunksA, fixedChunksB...))
			if err != nil { b.Fatal(err) }
			_, cdcSaved, err := DeduplicateChunks(append(cdcChunksA, cdcChunksB...))
			if err != nil { b.Fatal(err) }
			b.ReportMetric(float64(fixedSaved), "fixed-shift-saved-B/op")
			b.ReportMetric(float64(cdcSaved), "cdc-shift-saved-B/op")
			b.ReportMetric(float64(len(fixedA.Chunks)+len(fixedB.Chunks)), "fixed-refs/op")
			b.ReportMetric(float64(len(cdcA.Chunks)+len(cdcB.Chunks)), "cdc-refs/op")
			fixedManifestBytes := (16 + 32*len(fixedA.Chunks)) + (16 + 32*len(fixedB.Chunks))
			cdcManifestBytes := (21 + 36*len(cdcA.Chunks)) + (21 + 36*len(cdcB.Chunks))
			b.ReportMetric(float64(fixedManifestBytes), "fixed-manifest-B/op")
			b.ReportMetric(float64(cdcManifestBytes), "cdc-manifest-B/op")
			b.SetBytes(int64(2*len(fixture.Data) + 2*len(shifted)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, left, err := Chunkify(fixture.Data, 4096)
				if err != nil { b.Fatal(err) }
				_, right, err := Chunkify(shifted, 4096)
				if err != nil { b.Fatal(err) }
				if _, _, err := DeduplicateChunks(append(left, right...)); err != nil { b.Fatal(err) }
				_, left, err = ContentDefinedChunkify(fixture.Data, testCDCConfig)
				if err != nil { b.Fatal(err) }
				_, right, err = ContentDefinedChunkify(shifted, testCDCConfig)
				if err != nil { b.Fatal(err) }
				if _, _, err := DeduplicateChunks(append(left, right...)); err != nil { b.Fatal(err) }
			}
		})
	}
}
