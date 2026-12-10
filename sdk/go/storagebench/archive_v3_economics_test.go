package storagebench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type archiveV3LeafTargetStats struct {
	pages int
	reusedPages int
	totalPageBytes uint64
	newPageBytes uint64
}

type archiveV3Economics struct {
	changedLogicalBytes uint64
	oldUniquePayloadBytes uint64
	newUniquePayloadBytes uint64
	reusablePayloadBytes uint64
	leafTargets map[int]archiveV3LeafTargetStats
	unchangedChunkIDs int
	unchangedLocations int
	oldEntryCount int
	newEntryCount int
	newPackPayloadBytes uint64
	newPackIndexBytes uint64
	newIndexPageBytes uint64
	newIndexPages int
	reusedIndexPages int
	newDictionaryBytes uint64
	generationManifestBytes uint64
	headBytes uint64
	totalFileBytesWritten uint64
	legacyV2FileBytesWritten uint64
	v1FileBytesWritten uint64
}

func measureArchiveV3LeafTargetSweep(oldLocations, newLocations map[ChunkID]ArchivePackLocation, previousDictionary ArchiveIndexV2IPackDictionary) (map[int]archiveV3LeafTargetStats, error) {
	results := make(map[int]archiveV3LeafTargetStats)
	oldRecords, _, err := BuildArchiveIndexV2IRecords(oldLocations, previousDictionary)
	if err != nil { return nil, err }
	newRecords, dictionary, err := BuildArchiveIndexV2IRecords(newLocations, previousDictionary)
	if err != nil { return nil, err }
	for _, target := range []int{8, 12, 16, 24, 32, 48, ArchiveIndexV2ILeafCapacity} {
		oldTree, err := buildArchiveIndexV2ITreeWithLeafTarget(oldRecords, uint32(len(previousDictionary.PackIDs)), nil, target)
		if err != nil { return nil, err }
		nextTree, err := buildArchiveIndexV2ITreeWithLeafTarget(newRecords, uint32(len(dictionary.PackIDs)), oldTree.Pages, target)
		if err != nil { return nil, err }
		stats := archiveV3LeafTargetStats{pages:len(nextTree.Pages), reusedPages:int(nextTree.ReusedPageCount)}
		for id, raw := range nextTree.Pages {
			stored, err := encodeArchiveIndexV2IPageStorage(raw)
			if err != nil { return nil, err }
			stats.totalPageBytes += uint64(len(stored))
			if _, existed := oldTree.Pages[id]; !existed { stats.newPageBytes += uint64(len(stored)) }
		}
		results[target] = stats
	}
	return results, nil
}

func archiveV3FileInventory(base string) (map[string]uint64, error) {
	inventory := make(map[string]uint64)
	roots := []string{"packs", archiveIndexV2IPageDirectory, archiveIndexV2IDictionaryDirectory, "generations"}
	for _, root := range roots {
		rootPath := filepath.Join(base, root)
		err := filepath.WalkDir(rootPath, func(path string, entry os.DirEntry, walkErr error) error {
			if os.IsNotExist(walkErr) { return nil }
			if walkErr != nil { return walkErr }
			if entry.Type()&os.ModeSymlink != 0 { return ErrArchivePackV2 }
			if entry.IsDir() { return nil }
			info, err := entry.Info()
			if err != nil { return err }
			if !info.Mode().IsRegular() { return ErrArchivePackV2 }
			rel, err := filepath.Rel(base, path)
			if err != nil { return err }
			inventory[filepath.ToSlash(rel)] = uint64(info.Size())
			return nil
		})
		if err != nil { return nil, err }
	}
	return inventory, nil
}

func measureArchiveV3Update(f MutationFixture, strategy string) (archiveV3Economics, error) {
	var stats archiveV3Economics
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
	v1, err := measureArchiveUpdate(f, strategy)
	if err != nil { return stats, err }
	stats.v1FileBytesWritten = v1.generationBytesWritten + v1.headBytesWritten
	legacyV2, err := measureArchiveV2Update(f, strategy)
	if err != nil { return stats, err }
	stats.legacyV2FileBytesWritten = legacyV2.totalFileBytesWritten

	base, err := os.MkdirTemp("", "solvernet-archive-v3-economics-")
	if err != nil { return stats, err }
	defer os.RemoveAll(base)
	oldArchive, err := BuildArchivePackV2(oldChunks, nil)
	if err != nil { return stats, err }
	oldGeneration, err := PublishArchivePackV2Generation(base, "", oldArchive)
	if err != nil { return stats, err }

	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { return stats, err }
	candidates, err := snapshot.PredecessorCandidates(newChunks)
	if err != nil { _ = snapshot.Close(); return stats, err }
	parentMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { _ = snapshot.Close(); return stats, err }
	oldLocations := parentMetadata.Locations
	stats.oldEntryCount = len(oldLocations)
	next, err := BuildArchivePackV2(newChunks, candidates)
	if err == nil {
		stats.newEntryCount = len(next.Locations)
		for id, location := range next.Locations {
			if old, ok := oldLocations[id]; ok {
				stats.unchangedChunkIDs++
				if old == location { stats.unchangedLocations++ }
			}
		}
	}
	closeErr := snapshot.Close()
	if err != nil { return stats, err }
	if closeErr != nil { return stats, closeErr }

	_, previousDictionary, err := loadArchiveGenerationV2ByNameForPublish(base, oldGeneration)
	if err != nil { return stats, err }
	records, dictionary, err := BuildArchiveIndexV2IRecords(next.Locations, previousDictionary)
	if err != nil { return stats, err }
	stats.leafTargets, err = measureArchiveV3LeafTargetSweep(oldLocations, next.Locations, previousDictionary)
	if err != nil { return stats, err }
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil { return stats, err }
	before, err := archiveV3FileInventory(base)
	if err != nil { return stats, err }
	for id := range tree.Pages {
		name := hex.EncodeToString(id[:]) + ".page"
		if _, exists := before[filepath.ToSlash(filepath.Join(archiveIndexV2IPageDirectory, name))]; !exists {
			stats.newIndexPages++
		}
	}
	stats.reusedIndexPages = len(tree.Pages) - stats.newIndexPages
	dictionaryBytes, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
	if err != nil { return stats, err }
	dictionaryHash := sha256.Sum256(dictionaryBytes)
	dictionaryName := hex.EncodeToString(dictionaryHash[:]) + ".dict"
	if _, exists := before[filepath.ToSlash(filepath.Join(archiveIndexV2IDictionaryDirectory, dictionaryName))]; !exists {
		stats.newDictionaryBytes = uint64(len(dictionaryBytes))
	}

	newGeneration, err := PublishArchivePackV2Generation(base, oldGeneration, next)
	if err != nil { return stats, err }
	if newGeneration == oldGeneration { return stats, os.ErrInvalid }
	after, err := archiveV3FileInventory(base)
	if err != nil { return stats, err }
	for path, size := range after {
		if _, existed := before[path]; existed { continue }
		switch {
		case strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page"):
			stats.newIndexPageBytes += size
		case strings.HasPrefix(path, archiveIndexV2IDictionaryDirectory+"/") && strings.HasSuffix(path, ".dict"):
			// The exact expected dictionary is accounted above.
		case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat.refs"):
			stats.newPackIndexBytes += size
		case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat"):
			stats.newPackPayloadBytes += size
		}
	}
	generationDir := filepath.Join(base, "generations", newGeneration)
	stats.generationManifestBytes, _, err = directoryFileBytes(generationDir)
	if err != nil { return stats, err }
	headInfo, err := os.Stat(filepath.Join(base, "ARCHIVE_HEAD_V2"))
	if err != nil { return stats, err }
	stats.headBytes = uint64(headInfo.Size())
	stats.totalFileBytesWritten = stats.newIndexPageBytes + stats.newDictionaryBytes +
		stats.generationManifestBytes + stats.headBytes + stats.newPackPayloadBytes + stats.newPackIndexBytes
	if stats.generationManifestBytes != archiveV2ManifestV3Size || stats.headBytes != archiveV2HeadSize {
		return stats, fmt.Errorf("unexpected V3 publication metadata sizes: manifest=%d head=%d", stats.generationManifestBytes, stats.headBytes)
	}
	if stats.newPackPayloadBytes != stats.newUniquePayloadBytes-stats.reusablePayloadBytes {
		return stats, fmt.Errorf("new pack bytes %d != unique minus reusable %d", stats.newPackPayloadBytes, stats.newUniquePayloadBytes-stats.reusablePayloadBytes)
	}
	if stats.newIndexPages+stats.reusedIndexPages != len(tree.Pages) {
		return stats, fmt.Errorf("page accounting mismatch: new=%d reused=%d total=%d", stats.newIndexPages, stats.reusedIndexPages, len(tree.Pages))
	}
	return stats, nil
}

func TestArchiveV3CrossGenerationWriteAmplificationAccounting(t *testing.T) {
	corpus := BuildMutationCorpus()
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		for _, strategy := range strategies {
			stats, err := measureArchiveV3Update(fixture, strategy)
			if err != nil { t.Fatalf("%s/%s: %v", fixture.Name, strategy, err) }
			if stats.changedLogicalBytes == 0 || stats.newUniquePayloadBytes == 0 {
				t.Fatalf("%s/%s has zero logical change or payload: %+v", fixture.Name, strategy, stats)
			}
			if stats.reusablePayloadBytes > stats.oldUniquePayloadBytes {
				t.Fatalf("%s/%s reusable bytes exceed old payload: %+v", fixture.Name, strategy, stats)
			}
			if stats.totalFileBytesWritten != stats.newIndexPageBytes+stats.newDictionaryBytes+
				stats.generationManifestBytes+stats.headBytes+stats.newPackPayloadBytes+stats.newPackIndexBytes {
				t.Fatalf("%s/%s V3 file-byte accounting mismatch: %+v", fixture.Name, strategy, stats)
			}
			if stats.newIndexPages < 0 || stats.reusedIndexPages < 0 {
				t.Fatalf("%s/%s negative page accounting: %+v", fixture.Name, strategy, stats)
			}
		}
	}
}

func BenchmarkArchiveV3CrossGenerationWriteAmplification(b *testing.B) {
	corpus := BuildMutationCorpus()
	b.Logf("mutation_corpus_version=%s mutation_corpus_digest=%x", MutationCorpusVersion, MutationCorpusDigest(corpus))
	strategies := []string{"fixed-4k", "fixed-16k", "cdc-2k", "cdc-4k", "cdc-8k", "schema-4k"}
	for _, fixture := range corpus {
		fixture := fixture
		for _, strategy := range strategies {
			strategy := strategy
			b.Run(fixture.Name+"/"+strategy, func(b *testing.B) {
				stats, err := measureArchiveV3Update(fixture, strategy)
				if err != nil { b.Fatal(err) }
				b.ReportAllocs()
				b.ReportMetric(float64(stats.changedLogicalBytes), "changed-B/op")
				b.ReportMetric(float64(stats.newPackPayloadBytes), "new-pack-B/op")
				b.ReportMetric(float64(stats.newPackIndexBytes), "pack-sidecar-B/op")
				b.ReportMetric(float64(stats.oldEntryCount), "old-entries/op")
				b.ReportMetric(float64(stats.newEntryCount), "new-entries/op")
				b.ReportMetric(float64(stats.unchangedChunkIDs), "unchanged-IDs/op")
				b.ReportMetric(float64(stats.unchangedLocations), "unchanged-locations/op")
				for target, targetStats := range stats.leafTargets {
					prefix := fmt.Sprintf("leaf-%d", target)
					b.ReportMetric(float64(targetStats.reusedPages), prefix+"-reused-pages/op")
					b.ReportMetric(float64(targetStats.newPageBytes), prefix+"-new-page-B/op")
					b.ReportMetric(float64(targetStats.totalPageBytes), prefix+"-all-page-B/op")
				}
				b.ReportMetric(float64(stats.newIndexPageBytes), "new-index-page-B/op")
				b.ReportMetric(float64(stats.newIndexPages), "new-pages/op")
				b.ReportMetric(float64(stats.reusedIndexPages), "reused-pages/op")
				b.ReportMetric(float64(stats.newDictionaryBytes), "new-dictionary-B/op")
				b.ReportMetric(float64(stats.generationManifestBytes), "manifest-B/op")
				b.ReportMetric(float64(stats.headBytes), "head-B/op")
				b.ReportMetric(float64(stats.totalFileBytesWritten), "v3-write-B/op")
				b.ReportMetric(float64(stats.legacyV2FileBytesWritten), "legacy-v2-write-B/op")
				b.ReportMetric(float64(stats.v1FileBytesWritten), "v1-write-B/op")
				if stats.changedLogicalBytes > 0 {
					b.ReportMetric(float64(stats.totalFileBytesWritten)/float64(stats.changedLogicalBytes), "v3-write-amp-x")
				}
				if stats.v1FileBytesWritten > 0 {
					b.ReportMetric(100*(1-float64(stats.totalFileBytesWritten)/float64(stats.v1FileBytesWritten)), "v1-write-reduction-pct")
				}
				if stats.legacyV2FileBytesWritten > 0 {
					b.ReportMetric(100*(1-float64(stats.totalFileBytesWritten)/float64(stats.legacyV2FileBytesWritten)), "legacy-v2-write-reduction-pct")
				}
				for i := 0; i < b.N; i++ {
					if _, err := measureArchiveV3Update(fixture, strategy); err != nil { b.Fatal(err) }
				}
			})
		}
	}
}


func BenchmarkArchiveV3SparseMutationReuse10k(b *testing.B) {
	b.ReportAllocs()
	for iteration := 0; iteration < b.N; iteration++ {
		base := b.TempDir()
		const baseEntries = 10000
		chunks := make([]Chunk, baseEntries)
		for i := range chunks {
			data := []byte(fmt.Sprintf("v3-scale-base-chunk-%08d", i))
			chunks[i] = Chunk{ID:chunkID(data), Data:data}
		}
		firstArchive, err := BuildArchivePackV2(chunks, nil)
		if err != nil { b.Fatal(err) }
		first, err := PublishArchivePackV2Generation(base, "", firstArchive)
		if err != nil { b.Fatal(err) }
		before, err := archiveV3FileInventory(base)
		if err != nil { b.Fatal(err) }
		basePages := 0
		for path := range before {
			if strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page") { basePages++ }
		}

		updated := append([]Chunk(nil), chunks...)
		for bucket := 0; bucket < 16; bucket++ {
			for ordinal := 0; ordinal < 2; ordinal++ {
				for nonce := 0; ; nonce++ {
					data := []byte(fmt.Sprintf("v3-scale-insert-%02x-%02d-%08d", bucket, ordinal, nonce))
					id := chunkID(data)
					if int(id[0]>>4) != bucket { continue }
					updated = append(updated, Chunk{ID:id, Data:data})
					break
				}
			}
		}
		snapshot, err := OpenArchivePackV2Snapshot(base)
		if err != nil { b.Fatal(err) }
		candidates, err := snapshot.PredecessorCandidates(updated)
		closeErr := snapshot.Close()
		if err != nil { b.Fatal(err) }
		if closeErr != nil { b.Fatal(closeErr) }
		nextArchive, err := BuildArchivePackV2(updated, candidates)
		if err != nil { b.Fatal(err) }
		parentMetadata, previousDictionary, err := loadArchiveGenerationV2ByNameForPublish(base, first)
		if err != nil { b.Fatal(err) }
		leafTargets, err := measureArchiveV3LeafTargetSweep(parentMetadata.Locations, nextArchive.Locations, previousDictionary)
		if err != nil { b.Fatal(err) }
		second, err := PublishArchivePackV2Generation(base, first, nextArchive)
		if err != nil { b.Fatal(err) }

		after, err := archiveV3FileInventory(base)
		if err != nil { b.Fatal(err) }
		newPages := 0
		var newPageBytes, totalNewBytes, newPackBytes, newSidecarBytes uint64
		for path, size := range after {
			if _, existed := before[path]; existed { continue }
			totalNewBytes += size
			switch {
			case strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page"):
				newPages++
				newPageBytes += size
			case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat"):
				newPackBytes += size
			case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat.refs"):
				newSidecarBytes += size
			}
		}
		legacyRefs, err := EncodeArchivePackV2Locations(nextArchive.Locations)
		if err != nil { b.Fatal(err) }
		legacyTotalBytes := uint64(len(legacyRefs)) + newPackBytes + newSidecarBytes + archiveV2ManifestSize + archiveV2HeadSize
		legacyReductionPct := 100 * (1 - float64(totalNewBytes)/float64(legacyTotalBytes))
		manifestBytes, err := os.ReadFile(filepath.Join(base, "generations", second, "manifest.bin"))
		if err != nil { b.Fatal(err) }
		manifest, _, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
		if err != nil { b.Fatal(err) }
		reusedPages := int(manifest.PageCount) - newPages
		if reusedPages < 0 || newPages >= basePages {
			b.Fatalf("10k sparse update page accounting invalid: base=%d new=%d reused=%d", basePages, newPages, reusedPages)
		}
		b.ReportMetric(float64(basePages), "base-pages/op")
		b.ReportMetric(float64(manifest.PageCount), "current-pages/op")
		b.ReportMetric(float64(newPages), "new-pages/op")
		b.ReportMetric(float64(reusedPages), "reused-pages/op")
		b.ReportMetric(float64(newPageBytes), "new-index-page-B/op")
		b.ReportMetric(float64(newPackBytes), "new-pack-B/op")
		b.ReportMetric(float64(newSidecarBytes), "new-sidecar-B/op")
		b.ReportMetric(float64(totalNewBytes), "total-new-file-B/op")
		b.ReportMetric(float64(len(legacyRefs)), "legacy-flat-refs-B/op")
		b.ReportMetric(float64(legacyTotalBytes), "legacy-v2-write-B/op")
		b.ReportMetric(legacyReductionPct, "legacy-v2-write-reduction-pct")
		for target, targetStats := range leafTargets {
			prefix := fmt.Sprintf("leaf-%d", target)
			b.ReportMetric(float64(targetStats.reusedPages), prefix+"-reused-pages/op")
			b.ReportMetric(float64(targetStats.newPageBytes), prefix+"-new-page-B/op")
			b.ReportMetric(float64(targetStats.totalPageBytes), prefix+"-all-page-B/op")
		}
	}
}

func BenchmarkArchiveV3SparseMutationReuse10kRepeated5(b *testing.B) {
	b.ReportAllocs()
	for iteration := 0; iteration < b.N; iteration++ {
		base := b.TempDir()
		const baseEntries = 10000
		chunks := make([]Chunk, baseEntries)
		for i := range chunks {
			data := []byte(fmt.Sprintf("v3-scale-base-chunk-%08d", i))
			chunks[i] = Chunk{ID:chunkID(data), Data:data}
		}
		firstArchive, err := BuildArchivePackV2(chunks, nil)
		if err != nil { b.Fatal(err) }
		current, err := PublishArchivePackV2Generation(base, "", firstArchive)
		if err != nil { b.Fatal(err) }
		before, err := archiveV3FileInventory(base)
		if err != nil { b.Fatal(err) }

		var totalNewPages, totalReusedPages int
		var totalNewPageBytes, totalNewFileBytes, totalLegacyV2Bytes uint64
		for generation := 0; generation < 5; generation++ {
			updated := append([]Chunk(nil), chunks...)
			for bucket := 0; bucket < 16; bucket++ {
				for ordinal := 0; ordinal < 2; ordinal++ {
					for nonce := 0; ; nonce++ {
						data := []byte(fmt.Sprintf("v3-scale-insert-%02x-%02d-%02d-%08d", bucket, generation, ordinal, nonce))
						id := chunkID(data)
						if int(id[0]>>4) != bucket { continue }
						updated = append(updated, Chunk{ID:id, Data:data})
						break
					}
				}
			}
			snapshot, err := OpenArchivePackV2Snapshot(base)
			if err != nil { b.Fatal(err) }
			candidates, err := snapshot.PredecessorCandidates(updated)
			closeErr := snapshot.Close()
			if err != nil { b.Fatal(err) }
			if closeErr != nil { b.Fatal(closeErr) }
			nextArchive, err := BuildArchivePackV2(updated, candidates)
			if err != nil { b.Fatal(err) }
			next, err := PublishArchivePackV2Generation(base, current, nextArchive)
			if err != nil { b.Fatal(err) }

			after, err := archiveV3FileInventory(base)
			if err != nil { b.Fatal(err) }
			newPages := 0
			var newPageBytes, newFileBytes, newPackBytes, newSidecarBytes uint64
			for path, size := range after {
				if _, existed := before[path]; existed { continue }
				newFileBytes += size
				switch {
				case strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page"):
					newPages++
					newPageBytes += size
				case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat"):
					newPackBytes += size
				case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat.refs"):
					newSidecarBytes += size
				}
			}
			manifestBytes, err := os.ReadFile(filepath.Join(base, "generations", next, "manifest.bin"))
			if err != nil { b.Fatal(err) }
			manifest, _, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
			if err != nil { b.Fatal(err) }
			reusedPages := int(manifest.PageCount)-newPages
			if reusedPages <= 0 { b.Fatalf("generation %d reused no V3 index pages: current=%d new=%d", generation, manifest.PageCount, newPages) }
			totalNewPages += newPages
			totalReusedPages += reusedPages
			totalNewPageBytes += newPageBytes
			totalNewFileBytes += newFileBytes
			legacyRefs, err := EncodeArchivePackV2Locations(nextArchive.Locations)
			if err != nil { b.Fatal(err) }
			totalLegacyV2Bytes += uint64(len(legacyRefs)) + newPackBytes + newSidecarBytes + archiveV2ManifestSize + archiveV2HeadSize
			before = after
			chunks = updated
			current = next
		}
		b.ReportMetric(5, "generations/op")
		b.ReportMetric(float64(totalNewPages), "total-new-pages/op")
		b.ReportMetric(float64(totalReusedPages), "total-reused-pages/op")
		b.ReportMetric(float64(totalNewPageBytes), "total-new-page-B/op")
		b.ReportMetric(float64(totalNewFileBytes), "total-new-file-B/op")
		b.ReportMetric(float64(totalLegacyV2Bytes), "legacy-v2-write-B/op")
		if totalLegacyV2Bytes > 0 {
			b.ReportMetric(100*(1-float64(totalNewFileBytes)/float64(totalLegacyV2Bytes)), "legacy-v2-write-reduction-pct")
		}
	}
}
