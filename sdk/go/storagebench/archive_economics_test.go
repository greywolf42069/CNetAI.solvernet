package storagebench

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

type archiveEconomics struct {
	changedLogicalBytes uint64
	oldUniquePayloadBytes uint64
	newUniquePayloadBytes uint64
	reusablePayloadBytes uint64
	reusableIndexMetadataBytes uint64
	payloadBytesWritten uint64
	indexMetadataBytesWritten uint64
	headBytesWritten uint64
	generationBytesWritten uint64
	retainedPriorGenerationBytes uint64
}

func chunkMutationObject(f MutationFixture, strategy string, after bool) ([]Chunk, error) {
	object := f.Before
	segments := f.BeforeSegments
	if after { object, segments = f.After, f.AfterSegments }
	switch strategy {
	case "fixed-4k", "fixed-16k":
		size := uint32(4096)
		if strategy == "fixed-16k" { size = 16384 }
		_, chunks, err := Chunkify(object, size)
		return chunks, err
	case "cdc-2k", "cdc-4k", "cdc-8k":
		avg := uint32(4096)
		if strategy == "cdc-2k" { avg = 2048 }
		if strategy == "cdc-8k" { avg = 8192 }
		cfg := CDCConfig{MinChunkSize: avg/4, AvgChunkSize: avg, MaxChunkSize: avg*4}
		_, chunks, err := ContentDefinedChunkify(object, cfg)
		return chunks, err
	case "schema-4k":
		_, chunks, err := SchemaAwareChunkify(segments, 4096)
		return chunks, err
	default:
		return nil, fmt.Errorf("unknown archive strategy %q", strategy)
	}
}

func uniquePayload(chunks []Chunk) (map[ChunkID][]byte, uint64, error) {
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return nil, 0, err }
	var total uint64
	for _, data := range unique { total += uint64(len(data)) }
	return unique, total, nil
}

func commonPayloadBytes(a, b map[ChunkID][]byte) uint64 {
	var total uint64
	for id, old := range a {
		if current, ok := b[id]; ok && bytes.Equal(old, current) { total += uint64(len(old)) }
	}
	return total
}

func changedLogicalBytes(before, after []byte) uint64 {
	if len(before) == len(after) {
		var changed uint64
		for i := range before { if before[i] != after[i] { changed++ } }
		return changed
	}
	prefix := 0
	for prefix < len(before) && prefix < len(after) && before[prefix] == after[prefix] { prefix++ }
	suffix := 0
	for suffix < len(before)-prefix && suffix < len(after)-prefix &&
		before[len(before)-1-suffix] == after[len(after)-1-suffix] { suffix++ }
	return uint64((len(before)-prefix-suffix)+(len(after)-prefix-suffix))
}

func directoryFileBytes(root string) (uint64, map[string]uint64, error) {
	var total uint64
	files := make(map[string]uint64)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil { return err }
		if info.IsDir() { return nil }
		if !info.Mode().IsRegular() { return fmt.Errorf("unexpected non-regular archive file: %s", path) }
		size := uint64(info.Size())
		files[path] = size
		total += size
		return nil
	})
	return total, files, err
}

func measureArchiveUpdate(f MutationFixture, strategy string) (archiveEconomics, error) {
	var stats archiveEconomics
	oldChunks, err := chunkMutationObject(f, strategy, false)
	if err != nil { return stats, err }
	newChunks, err := chunkMutationObject(f, strategy, true)
	if err != nil { return stats, err }
	oldUnique, oldBytes, err := uniquePayload(oldChunks)
	if err != nil { return stats, err }
	newUnique, newBytes, err := uniquePayload(newChunks)
	if err != nil { return stats, err }
	stats.changedLogicalBytes = changedLogicalBytes(f.Before, f.After)
	stats.oldUniquePayloadBytes = oldBytes
	stats.newUniquePayloadBytes = newBytes
	stats.reusablePayloadBytes = commonPayloadBytes(oldUnique, newUnique)

	dir, err := os.MkdirTemp("", "solvernet-archive-economics-")
	if err != nil { return stats, err }
	defer os.RemoveAll(dir)
	oldGeneration, err := WriteChunkArchiveSnapshot(dir, oldChunks)
	if err != nil { return stats, err }
	gensDir := filepath.Join(dir, "archive-generations")
	oldDir := filepath.Join(gensDir, oldGeneration)
	oldGenerationBytes, _, err := directoryFileBytes(oldDir)
	if err != nil { return stats, err }
	newGeneration, err := WriteChunkArchiveSnapshot(dir, newChunks)
	if err != nil { return stats, err }
	newDir := filepath.Join(gensDir, newGeneration)
	newGenerationBytes, files, err := directoryFileBytes(newDir)
	if err != nil { return stats, err }
	if newGeneration == oldGeneration {
		// An unchanged logical pair can legitimately resolve to the same immutable generation.
		return stats, fmt.Errorf("mutation fixture unexpectedly reused generation %s", newGeneration)
	}
	stats.generationBytesWritten = newGenerationBytes
	oldFiles := make(map[string]string)
	if err := filepath.Walk(oldDir, func(path string, info os.FileInfo, err error) error {
		if err != nil { return err }
		if !info.IsDir() { oldFiles[filepath.Base(path)] = path }
		return nil
	}); err != nil { return stats, err }
	for path, size := range files {
		base := filepath.Base(path)
		if base == "chunks.dat" { continue }
		if oldPath, ok := oldFiles[base]; ok {
			oldData, readErr := os.ReadFile(oldPath)
			if readErr != nil { return stats, readErr }
			newData, readErr := os.ReadFile(path)
			if readErr != nil { return stats, readErr }
			if bytes.Equal(oldData, newData) { stats.reusableIndexMetadataBytes += size }
		}
	}
	stats.retainedPriorGenerationBytes = oldGenerationBytes
	for path, size := range files {
		switch filepath.Base(path) {
		case "chunks.dat":
			stats.payloadBytesWritten += size
		case "root.bin":
			stats.indexMetadataBytesWritten += size
		default:
			stats.indexMetadataBytesWritten += size
		}
	}
	stats.headBytesWritten = uint64(chunkArchiveHeadSize)
	return stats, nil
}

func TestArchiveCrossGenerationWriteAmplificationAccounting(t *testing.T) {
	corpus := BuildMutationCorpus()
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		for _, strategy := range strategies {
			stats, err := measureArchiveUpdate(fixture, strategy)
			if err != nil { t.Fatalf("%s/%s: %v", fixture.Name, strategy, err) }
			if stats.changedLogicalBytes == 0 || stats.newUniquePayloadBytes == 0 {
				t.Fatalf("%s/%s has zero change or payload accounting: %+v", fixture.Name, strategy, stats)
			}
			if stats.payloadBytesWritten != stats.newUniquePayloadBytes {
				t.Fatalf("%s/%s payload write %d != unique payload %d", fixture.Name, strategy, stats.payloadBytesWritten, stats.newUniquePayloadBytes)
			}
			if stats.generationBytesWritten != stats.payloadBytesWritten+stats.indexMetadataBytesWritten {
				t.Fatalf("%s/%s generation accounting mismatch: %+v", fixture.Name, strategy, stats)
			}
			if stats.reusablePayloadBytes > stats.newUniquePayloadBytes {
				t.Fatalf("%s/%s reusable bytes exceed new payload: %+v", fixture.Name, strategy, stats)
			}
		}
	}
}

func BenchmarkArchiveCrossGenerationWriteAmplification(b *testing.B) {
	corpus := BuildMutationCorpus()
	b.Logf("mutation_corpus_version=%s mutation_corpus_digest=%x", MutationCorpusVersion, MutationCorpusDigest(corpus))
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		fixture := fixture
		for _, strategy := range strategies {
			strategy := strategy
			b.Run(fixture.Name+"/"+strategy, func(b *testing.B) {
				stats, err := measureArchiveUpdate(fixture, strategy)
				if err != nil { b.Fatal(err) }
				if stats.changedLogicalBytes == 0 { b.Fatal("zero logical mutation") }
				b.ResetTimer()
				b.ReportAllocs()
				b.ReportMetric(float64(stats.changedLogicalBytes), "changed-B/op")
				b.ReportMetric(float64(stats.oldUniquePayloadBytes), "old-payload-B/op")
				b.ReportMetric(float64(stats.newUniquePayloadBytes), "new-payload-B/op")
				b.ReportMetric(float64(stats.reusablePayloadBytes), "reusable-payload-B/op")
				b.ReportMetric(float64(stats.reusableIndexMetadataBytes), "reusable-index-B/op")
				b.ReportMetric(float64(stats.payloadBytesWritten), "payload-write-B/op")
				b.ReportMetric(float64(stats.indexMetadataBytesWritten), "index-write-B/op")
				b.ReportMetric(float64(stats.indexMetadataBytesWritten-stats.reusableIndexMetadataBytes), "changed-index-write-B/op")
				b.ReportMetric(float64(stats.headBytesWritten), "head-write-B/op")
				b.ReportMetric(float64(stats.generationBytesWritten+stats.headBytesWritten), "new-generation-write-B/op")
				b.ReportMetric(float64(stats.retainedPriorGenerationBytes), "retained-old-generation-B/op")
				if stats.changedLogicalBytes > 0 {
					amp := float64(stats.generationBytesWritten+stats.headBytesWritten)/float64(stats.changedLogicalBytes)
					b.ReportMetric(amp, "write-amp-x")
				}
				for i := 0; i < b.N; i++ {
					if _, err := measureArchiveUpdate(fixture, strategy); err != nil { b.Fatal(err) }
				}
			})
		}
	}
}
