package storagebench

import (
	"os"
	"path/filepath"
	"testing"
)

type archiveV2Economics struct {
	changedLogicalBytes uint64
	oldUniquePayloadBytes uint64
	newUniquePayloadBytes uint64
	reusablePayloadBytes uint64
	newPackPayloadBytes uint64
	newPackIndexBytes uint64
	generationMetadataBytes uint64
	headBytes uint64
	totalFileBytesWritten uint64
	v1FileBytesWritten uint64
}

func measureArchiveV2Update(f MutationFixture, strategy string) (archiveV2Economics, error) {
	var stats archiveV2Economics
	oldChunks, err := chunkMutationObject(f, strategy, false)
	if err != nil { return stats, err }
	newChunks, err := chunkMutationObject(f, strategy, true)
	if err != nil { return stats, err }
	oldUnique, oldBytes, err := uniquePayload(oldChunks)
	if err != nil { return stats, err }
	newUnique, newBytes, err := uniquePayload(newChunks)
	if err != nil { return stats, err }
	stats.changedLogicalBytes = changedLogicalBytes(f.Before, f.After)
	v1, err := measureArchiveUpdate(f, strategy)
	if err != nil { return stats, err }
	stats.v1FileBytesWritten = v1.generationBytesWritten + v1.headBytesWritten
	stats.oldUniquePayloadBytes = oldBytes
	stats.newUniquePayloadBytes = newBytes
	stats.reusablePayloadBytes = commonPayloadBytes(oldUnique, newUnique)

	base, err := os.MkdirTemp("", "solvernet-archive-v2-economics-")
	if err != nil { return stats, err }
	defer os.RemoveAll(base)
	oldArchive, err := BuildArchivePackV2(oldChunks, nil)
	if err != nil { return stats, err }
	oldGeneration, err := PublishArchivePackV2GenerationLegacy(base, "", oldArchive)
	if err != nil { return stats, err }
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { return stats, err }
	candidates, err := snapshot.PredecessorCandidates(newChunks)
	if err != nil { _ = snapshot.Close(); return stats, err }
	next, err := BuildArchivePackV2(newChunks, candidates)
	if err != nil { _ = snapshot.Close(); return stats, err }
	newGeneration, err := PublishArchivePackV2GenerationLegacy(base, oldGeneration, next)
	closeErr := snapshot.Close()
	if err != nil { return stats, err }
	if closeErr != nil { return stats, closeErr }
	if newGeneration == oldGeneration { return stats, os.ErrInvalid }

	generationDir := filepath.Join(base, "generations", newGeneration)
	stats.generationMetadataBytes, _, err = directoryFileBytes(generationDir)
	if err != nil { return stats, err }
	headInfo, err := os.Stat(filepath.Join(base, "ARCHIVE_HEAD_V2"))
	if err != nil { return stats, err }
	stats.headBytes = uint64(headInfo.Size())
	if next.ID != (ArchivePackID{}) {
		packPath := filepath.Join(base, "packs", fmtArchivePackID(next.ID)+".dat")
		packInfo, err := os.Stat(packPath)
		if err != nil { return stats, err }
		sidecarInfo, err := os.Stat(packPath+".refs")
		if err != nil { return stats, err }
		stats.newPackPayloadBytes = uint64(packInfo.Size())
		stats.newPackIndexBytes = uint64(sidecarInfo.Size())
	}
	stats.totalFileBytesWritten = stats.generationMetadataBytes + stats.headBytes +
		stats.newPackPayloadBytes + stats.newPackIndexBytes
	return stats, nil
}

func fmtArchivePackID(id ArchivePackID) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 64)
	for i, b := range id {
		out[i*2] = digits[b>>4]
		out[i*2+1] = digits[b&0x0f]
	}
	return string(out)
}

func TestArchiveV2CrossGenerationWriteAmplificationAccounting(t *testing.T) {
	corpus := BuildMutationCorpus()
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		for _, strategy := range strategies {
			stats, err := measureArchiveV2Update(fixture, strategy)
			if err != nil { t.Fatalf("%s/%s: %v", fixture.Name, strategy, err) }
			if stats.changedLogicalBytes == 0 || stats.newUniquePayloadBytes == 0 {
				t.Fatalf("%s/%s has zero logical change or payload: %+v", fixture.Name, strategy, stats)
			}
			if stats.reusablePayloadBytes > stats.oldUniquePayloadBytes {
				t.Fatalf("%s/%s reusable bytes exceed old payload: %+v", fixture.Name, strategy, stats)
			}
			if stats.totalFileBytesWritten != stats.generationMetadataBytes+stats.headBytes+
				stats.newPackPayloadBytes+stats.newPackIndexBytes {
				t.Fatalf("%s/%s V2 file-byte accounting mismatch: %+v", fixture.Name, strategy, stats)
			}
			if stats.newPackPayloadBytes > stats.newUniquePayloadBytes {
				t.Fatalf("%s/%s new pack exceeds current unique payload: %+v", fixture.Name, strategy, stats)
			}
			if stats.newPackPayloadBytes != stats.newUniquePayloadBytes-stats.reusablePayloadBytes {
				t.Fatalf("%s/%s new pack bytes %d != unique minus reusable %d", fixture.Name, strategy, stats.newPackPayloadBytes, stats.newUniquePayloadBytes-stats.reusablePayloadBytes)
			}
		}
	}
}

func BenchmarkArchiveV2CrossGenerationWriteAmplification(b *testing.B) {
	corpus := BuildMutationCorpus()
	b.Logf("mutation_corpus_version=%s mutation_corpus_digest=%x", MutationCorpusVersion, MutationCorpusDigest(corpus))
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		fixture := fixture
		for _, strategy := range strategies {
			strategy := strategy
			b.Run(fixture.Name+"/"+strategy, func(b *testing.B) {
				stats, err := measureArchiveV2Update(fixture, strategy)
				if err != nil { b.Fatal(err) }
				b.ResetTimer()
				b.ReportAllocs()
				b.ReportMetric(float64(stats.changedLogicalBytes), "changed-B/op")
				b.ReportMetric(float64(stats.oldUniquePayloadBytes), "old-payload-B/op")
				b.ReportMetric(float64(stats.newUniquePayloadBytes), "new-payload-B/op")
				b.ReportMetric(float64(stats.reusablePayloadBytes), "reusable-payload-B/op")
				b.ReportMetric(float64(stats.newPackPayloadBytes), "new-pack-B/op")
				b.ReportMetric(float64(stats.newPackIndexBytes), "pack-index-B/op")
				b.ReportMetric(float64(stats.generationMetadataBytes), "generation-metadata-B/op")
				b.ReportMetric(float64(stats.headBytes), "head-B/op")
				b.ReportMetric(float64(stats.totalFileBytesWritten), "v2-write-B/op")
				b.ReportMetric(float64(stats.v1FileBytesWritten), "v1-write-B/op")
				if stats.changedLogicalBytes > 0 {
					b.ReportMetric(float64(stats.totalFileBytesWritten)/float64(stats.changedLogicalBytes), "v2-write-amp-x")
					b.ReportMetric(float64(stats.v1FileBytesWritten)/float64(stats.changedLogicalBytes), "v1-write-amp-x")
				}
				if stats.v1FileBytesWritten > 0 {
					b.ReportMetric(100*(1-float64(stats.totalFileBytesWritten)/float64(stats.v1FileBytesWritten)), "write-reduction-pct")
				}
				for i := 0; i < b.N; i++ {
					if _, err := measureArchiveV2Update(fixture, strategy); err != nil { b.Fatal(err) }
				}
			})
		}
	}
}
