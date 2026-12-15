package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

func TestChunkifyReconstructRoundTrip(t *testing.T) {
	for _, size := range []uint32{1, 7, 16, 64} {
		input := []byte("a deterministic object with repeated segments; a deterministic object with repeated segments")
		manifest, chunks, err := Chunkify(input, size)
		if err != nil { t.Fatal(err) }
		available, _, err := DeduplicateChunks(chunks)
		if err != nil { t.Fatal(err) }
		got, err := Reconstruct(manifest, available, 1<<20)
		if err != nil { t.Fatalf("chunk size %d: %v", size, err) }
		if !bytes.Equal(got, input) { t.Fatalf("chunk size %d: reconstruction mismatch", size) }
		encoded, err := EncodeManifest(manifest)
		if err != nil { t.Fatal(err) }
		if len(encoded) != 16+32*len(manifest.Chunks) { t.Fatal("unexpected manifest encoding length") }
	}
}

func TestChunkifyEmptyAndRejectZeroChunkSize(t *testing.T) {
	manifest, chunks, err := Chunkify(nil, 8)
	if err != nil { t.Fatal(err) }
	if len(chunks) != 0 || manifest.TotalLength != 0 { t.Fatal("unexpected empty object representation") }
	got, err := Reconstruct(manifest, map[ChunkID][]byte{}, 1<<20)
	if err != nil || len(got) != 0 { t.Fatalf("empty reconstruction: %x, %v", got, err) }
	if _, _, err := Chunkify([]byte("x"), 0); !errors.Is(err, ErrInvalidChunkSize) { t.Fatalf("got %v", err) }
}

func TestDeduplicateAcrossManifests(t *testing.T) {
	a := []byte("shared-prefix---object-A")
	b := []byte("shared-prefix---object-B")
	_, ca, err := Chunkify(a, 8); if err != nil { t.Fatal(err) }
	_, cb, err := Chunkify(b, 8); if err != nil { t.Fatal(err) }
	all := append(ca, cb...)
	unique, saved, err := DeduplicateChunks(all)
	if err != nil { t.Fatal(err) }
	if len(unique) >= len(all) { t.Fatalf("expected repeated chunks to collapse: %d >= %d", len(unique), len(all)) }
	if saved == 0 { t.Fatal("expected positive duplicate-byte savings") }
}

func TestReconstructRejectsMissingCorruptAndMalformedChunks(t *testing.T) {
	manifest, chunks, err := Chunkify([]byte("abcdefghijk"), 4)
	if err != nil { t.Fatal(err) }
	if _, err := Reconstruct(manifest, map[ChunkID][]byte{}, 1<<20); !errors.Is(err, ErrChunkMissing) { t.Fatalf("missing: %v", err) }
	corrupt := map[ChunkID][]byte{chunks[0].ID: []byte("xxxx"), chunks[1].ID: chunks[1].Data, chunks[2].ID: chunks[2].Data}
	if _, err := Reconstruct(manifest, corrupt, 1<<20); !errors.Is(err, ErrChunkHashMismatch) { t.Fatalf("corrupt: %v", err) }
	short := map[ChunkID][]byte{chunks[0].ID: chunks[0].Data[:3], chunks[1].ID: chunks[1].Data, chunks[2].ID: chunks[2].Data}
	if _, err := Reconstruct(manifest, short, 1<<20); !errors.Is(err, ErrChunkHashMismatch) && !errors.Is(err, ErrManifestLength) { t.Fatalf("short: %v", err) }
	badCount := manifest
	badCount.Chunks = badCount.Chunks[:1]
	if _, err := Reconstruct(badCount, map[ChunkID][]byte{}, 1<<20); !errors.Is(err, ErrManifestLength) { t.Fatalf("bad count: %v", err) }
	badChunkSize := manifest
	badChunkSize.ChunkSize = 0
	if _, err := Reconstruct(badChunkSize, nil, 1<<20); !errors.Is(err, ErrInvalidChunkSize) { t.Fatalf("bad chunk size: %v", err) }
	if _, err := Reconstruct(manifest, map[ChunkID][]byte{}, 1); !errors.Is(err, ErrReconstructionTooLarge) { t.Fatalf("byte limit: %v", err) }
}

func TestDeduplicateRejectsUnverifiedChunk(t *testing.T) {
	_, chunks, err := Chunkify([]byte("valid chunk bytes"), 32)
	if err != nil { t.Fatal(err) }
	chunks[0].Data[0] ^= 1
	if _, _, err := DeduplicateChunks(chunks); !errors.Is(err, ErrChunkHashMismatch) { t.Fatalf("got %v", err) }
}

func TestManifestEncodingRejectsInconsistentCount(t *testing.T) {
	if _, err := EncodeManifest(Manifest{TotalLength: 100, ChunkSize: 10}); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("got %v", err)
	}
}

func TestDecodeManifestStrictAndBounded(t *testing.T) {
	m, _, err := Chunkify([]byte("manifest payload spanning multiple chunks"), 7)
	if err != nil { t.Fatal(err) }
	encoded, err := EncodeManifest(m)
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeManifest(encoded, 16, 1024)
	if err != nil { t.Fatal(err) }
	if decoded.TotalLength != m.TotalLength || decoded.ChunkSize != m.ChunkSize || len(decoded.Chunks) != len(m.Chunks) {
		t.Fatal("decoded manifest differs from original")
	}
	for i := range m.Chunks {
		if decoded.Chunks[i] != m.Chunks[i] { t.Fatalf("chunk ID %d differs", i) }
	}
	if _, err := DecodeManifest(encoded[:len(encoded)-1], 16, 1024); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("truncated: %v", err)
	}
	if _, err := DecodeManifest(append(append([]byte(nil), encoded...), 0), 16, 1024); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("trailing: %v", err)
	}
	badMagic := append([]byte(nil), encoded...)
	badMagic[0] ^= 0xff
	if _, err := DecodeManifest(badMagic, 16, 1024); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("magic: %v", err)
	}
	if _, err := DecodeManifest(encoded, 1, 1024); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("chunk limit: %v", err)
	}
	if _, err := DecodeManifest(encoded, 16, 1); !errors.Is(err, ErrReconstructionTooLarge) {
		t.Fatalf("object limit: %v", err)
	}
	zeroChunkSize := append([]byte(nil), encoded...)
	zeroChunkSize[12], zeroChunkSize[13], zeroChunkSize[14], zeroChunkSize[15] = 0, 0, 0, 0
	if _, err := DecodeManifest(zeroChunkSize, 16, 1024); !errors.Is(err, ErrInvalidChunkSize) {
		t.Fatalf("zero chunk size: %v", err)
	}
}

func TestDecodeManifestEmpty(t *testing.T) {
	encoded, err := EncodeManifest(Manifest{ChunkSize: 64})
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeManifest(encoded, 0, 0)
	if err != nil { t.Fatal(err) }
	if decoded.TotalLength != 0 || len(decoded.Chunks) != 0 { t.Fatal("unexpected empty manifest") }
}

func BenchmarkFixedChunkDedup(b *testing.B) {
	for _, fixture := range BuildCorpus() {
		b.Run(fixture.Class, func(b *testing.B) {
			b.SetBytes(int64(2 * len(fixture.Data)))
			b.ReportAllocs()

			manifestA, chunksA, err := Chunkify(fixture.Data, 4096)
			if err != nil { b.Fatal(err) }
			manifestB, chunksB, err := Chunkify(fixture.Data, 4096)
			if err != nil { b.Fatal(err) }
			encodedA, err := EncodeManifest(manifestA)
			if err != nil { b.Fatal(err) }
			encodedB, err := EncodeManifest(manifestB)
			if err != nil { b.Fatal(err) }
			chunks := append(chunksA, chunksB...)
			unique, saved, err := DeduplicateChunks(chunks)
			if err != nil { b.Fatal(err) }
			var uniqueBytes uint64
			for _, chunk := range unique { uniqueBytes += uint64(len(chunk)) }
			b.ReportMetric(float64(uniqueBytes), "unique-B/op")
			b.ReportMetric(float64(len(encodedA)+len(encodedB)), "manifest-B/op")
			b.ReportMetric(float64(saved), "dedup-saved-B/op")
			b.ReportMetric(float64(len(chunks)), "chunk-refs/op")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, a, err := Chunkify(fixture.Data, 4096)
				if err != nil { b.Fatal(err) }
				_, c, err := Chunkify(fixture.Data, 4096)
				if err != nil { b.Fatal(err) }
				if _, _, err := DeduplicateChunks(append(a, c...)); err != nil { b.Fatal(err) }
			}
		})
	}
}


func FuzzDecodeManifestNeverPanics(f *testing.F) {
	valid, err := EncodeManifest(Manifest{ChunkSize: 64})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(valid)
	f.Add([]byte("SLCM"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = DecodeManifest(data, 4096, 1<<20)
	})
}
