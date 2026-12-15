package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

func TestMutationCorpusIsDeterministicAndSegmentExact(t *testing.T) {
	first := BuildMutationCorpus()
	second := BuildMutationCorpus()
	if MutationCorpusDigest(first) != MutationCorpusDigest(second) {
		t.Fatal("same mutation corpus version produced a different digest")
	}
	mutated := append([]MutationFixture(nil), second...)
	mutated[0].After = append([]byte(nil), mutated[0].After...)
	mutated[0].After[0] ^= 1
	if MutationCorpusDigest(first) == MutationCorpusDigest(mutated) {
		t.Fatal("mutation corpus digest did not bind object bytes")
	}
	if len(first) != 4 || len(second) != len(first) {
		t.Fatalf("unexpected mutation corpus size: %d / %d", len(first), len(second))
	}
	for i := range first {
		a, b := first[i], second[i]
		if a.Name == "" || a.Name != b.Name {
			t.Fatalf("fixture %d has unstable name", i)
		}
		if !bytes.Equal(a.Before, flattenSegments(a.BeforeSegments)) ||
			!bytes.Equal(a.After, flattenSegments(a.AfterSegments)) {
			t.Fatalf("%s segments do not reproduce byte streams", a.Name)
		}
		if !bytes.Equal(a.Before, b.Before) || !bytes.Equal(a.After, b.After) {
			t.Fatalf("%s is nondeterministic", a.Name)
		}
		if bytes.Equal(a.Before, a.After) {
			t.Fatalf("%s does not contain an update", a.Name)
		}
	}
	if len(first[0].After) != len(first[0].Before)+173 {
		t.Fatal("shifted-region fixture did not preserve the expected insertion")
	}
}

func TestMutationWorkloadsRoundTripThroughFixedAndCDC(t *testing.T) {
	cfg := CDCConfig{MinChunkSize: 1024, AvgChunkSize: 4096, MaxChunkSize: 16384}
	for _, fixture := range BuildMutationCorpus() {
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			fixed, fixedChunks, err := Chunkify(object, 4096)
			if err != nil { t.Fatalf("%s fixed chunk: %v", fixture.Name, err) }
			fixedAvailable, _, err := DeduplicateChunks(fixedChunks)
			if err != nil { t.Fatalf("%s fixed dedup: %v", fixture.Name, err) }
			fixedBytes, err := Reconstruct(fixed, fixedAvailable, uint64(len(object)))
			if err != nil || !bytes.Equal(fixedBytes, object) {
				t.Fatalf("%s fixed reconstruction: %v", fixture.Name, err)
			}
			cdc, cdcChunks, err := ContentDefinedChunkify(object, cfg)
			if err != nil { t.Fatalf("%s CDC chunk: %v", fixture.Name, err) }
			cdcAvailable, _, err := DeduplicateChunks(cdcChunks)
			if err != nil { t.Fatalf("%s CDC dedup: %v", fixture.Name, err) }
			cdcBytes, err := ReconstructCDC(cdc, cdcAvailable, uint64(len(object)))
			if err != nil || !bytes.Equal(cdcBytes, object) {
				t.Fatalf("%s CDC reconstruction: %v", fixture.Name, err)
			}
		}
	}
}

func TestSchemaAwareChunkifyReconstructsExactSegments(t *testing.T) {
	for _, fixture := range BuildMutationCorpus() {
		for _, segments := range [][]SchemaSegment{fixture.BeforeSegments, fixture.AfterSegments} {
			manifest, chunks, err := SchemaAwareChunkify(segments, 4096)
			if err != nil {
				t.Fatalf("%s: %v", fixture.Name, err)
			}
			available, _, err := DeduplicateChunks(chunks)
			if err != nil {
				t.Fatalf("%s dedup: %v", fixture.Name, err)
			}
			got, err := ReconstructSchema(manifest, available, manifest.TotalLength)
			if err != nil {
				t.Fatalf("%s reconstruct: %v", fixture.Name, err)
			}
			if len(got) != len(segments) {
				t.Fatalf("%s segment count: got %d want %d", fixture.Name, len(got), len(segments))
			}
			for i := range segments {
				if got[i].Kind != segments[i].Kind || !bytes.Equal(got[i].Data, segments[i].Data) {
					t.Fatalf("%s segment %d differs", fixture.Name, i)
				}
			}
			encoded, err := EncodeSchemaManifest(manifest)
			if err != nil {
				t.Fatalf("%s encode manifest: %v", fixture.Name, err)
			}
			if len(encoded) != 20+14*len(manifest.Segments)+36*len(chunks) {
				t.Fatalf("%s schema manifest length mismatch: %d", fixture.Name, len(encoded))
			}
		}
	}
}

func TestSchemaReconstructionRejectsMissingCorruptAndMalformedData(t *testing.T) {
	segments := []SchemaSegment{{Kind: 1, Data: []byte("first logical segment")}, {Kind: 2, Data: []byte("second logical segment")}}
	manifest, chunks, err := SchemaAwareChunkify(segments, 8)
	if err != nil {
		t.Fatal(err)
	}
	available, _, err := DeduplicateChunks(chunks)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReconstructSchema(manifest, map[ChunkID][]byte{}, manifest.TotalLength); !errors.Is(err, ErrChunkMissing) {
		t.Fatalf("missing chunk: %v", err)
	}
	corrupt := make(map[ChunkID][]byte, len(available))
	for id, data := range available {
		corrupt[id] = append([]byte(nil), data...)
	}
	for _, id := range manifest.Segments[0].Chunks {
		corrupt[id][0] ^= 0xff
		break
	}
	if _, err := ReconstructSchema(manifest, corrupt, manifest.TotalLength); !errors.Is(err, ErrChunkHashMismatch) {
		t.Fatalf("corrupt chunk: %v", err)
	}
	bad := manifest
	bad.Segments = append([]SchemaSegmentRef(nil), manifest.Segments...)
	bad.Segments[0].Length++
	if _, err := ReconstructSchema(bad, available, manifest.TotalLength); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("bad segment length: %v", err)
	}
	if _, err := ReconstructSchema(manifest, available, 1); !errors.Is(err, ErrReconstructionTooLarge) {
		t.Fatalf("output bound: %v", err)
	}
}

func TestSchemaManifestEncodingRejectsInconsistentLayouts(t *testing.T) {
	_, chunks, err := SchemaAwareChunkify([]SchemaSegment{{Kind: 7, Data: []byte("abc")}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	bad := SchemaManifest{TotalLength: 3, Segments: []SchemaSegmentRef{{
		Kind: 7, Length: 3, Chunks: []ChunkID{chunks[0].ID}, ChunkLengths: []uint32{2},
	}}}
	if _, err := EncodeSchemaManifest(bad); !errors.Is(err, ErrManifestLength) {
		t.Fatalf("inconsistent chunk lengths: %v", err)
	}
	if _, _, err := SchemaAwareChunkify(nil, 0); !errors.Is(err, ErrInvalidChunkSize) {
		t.Fatalf("zero chunk size: %v", err)
	}
}

func BenchmarkMutationWorkloads(b *testing.B) {
	corpus := BuildMutationCorpus()
	b.Logf("mutation_corpus_version=%s mutation_corpus_digest=%x", MutationCorpusVersion, MutationCorpusDigest(corpus))
	strategies := []string{"raw-pair", "whole-flate", "fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range BuildMutationCorpus() {
		fixture := fixture
		for _, strategy := range strategies {
			strategy := strategy
			b.Run(fixture.Name+"/"+strategy, func(b *testing.B) {
				stats, err := measureMutation(fixture, strategy)
				if err != nil {
					b.Fatal(err)
				}
				b.ResetTimer()
				b.SetBytes(int64(stats.originalBytes))
				b.ReportAllocs()
				b.ReportMetric(float64(stats.originalBytes), "original-B/op")
				b.ReportMetric(float64(stats.uniqueBytes), "unique-B/op")
				b.ReportMetric(float64(stats.manifestBytes), "manifest-B/op")
				b.ReportMetric(float64(stats.compressedBytes), "compressed-B/op")
				b.ReportMetric(float64(stats.chunkRefs), "chunk-refs/op")
				storedBytes := stats.uniqueBytes + stats.manifestBytes
				if stats.compressedBytes > 0 {
					storedBytes = stats.compressedBytes
				}
				b.ReportMetric(float64(storedBytes), "stored-B/op")
				if stats.originalBytes >= stats.uniqueBytes {
					b.ReportMetric(float64(stats.originalBytes-stats.uniqueBytes), "dedup-saved-B/op")
				}
				for i := 0; i < b.N; i++ {
					if _, err := measureMutation(fixture, strategy); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
