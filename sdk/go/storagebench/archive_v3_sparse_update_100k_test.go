package storagebench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// BenchmarkArchiveV3SparseMutationReuse10kEndToEnd100k is deliberately named
// with the existing CI benchmark selector prefix so the established sparse
// publisher smoke step exercises this larger end-to-end workload without
// requiring any workflow-file changes.
func BenchmarkArchiveV3SparseMutationReuse10kEndToEnd100k(b *testing.B) {
	const baseEntries = 100000
	const insertsPerBucket = 2
	const bucketCount = 16

	b.ReportAllocs()
	for iteration := 0; iteration < b.N; iteration++ {
		base := b.TempDir()
		chunks := make([]Chunk, baseEntries)
		existing := make(map[ChunkID]struct{}, baseEntries)
		for i := range chunks {
			data := []byte(fmt.Sprintf("v3-e2e-100k-base-chunk-%08d", i))
			id := chunkID(data)
			chunks[i] = Chunk{ID: id, Data: data}
			existing[id] = struct{}{}
		}

		firstArchive, err := BuildArchivePackV2(chunks, nil)
		if err != nil {
			b.Fatal(err)
		}
		first, err := PublishArchivePackV2Generation(base, "", firstArchive)
		if err != nil {
			b.Fatal(err)
		}

		before, err := archiveV3FileInventory(base)
		if err != nil {
			b.Fatal(err)
		}
		basePages := 0
		for path := range before {
			if strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page") {
				basePages++
			}
		}
		parent, err := LoadArchiveGenerationV2Snapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		if len(parent.Locations) != baseEntries {
			b.Fatalf("base location count=%d, want %d", len(parent.Locations), baseEntries)
		}
		_, previousDictionary, err := loadArchiveGenerationV2ByNameForPublish(base, first)
		if err != nil {
			b.Fatal(err)
		}
		parentRecords, _, err := BuildArchiveIndexV2IRecords(parent.Locations, previousDictionary)
		if err != nil {
			b.Fatal(err)
		}
		parentTree, err := BuildArchiveIndexV2ITree(parentRecords, uint32(len(previousDictionary.PackIDs)))
		if err != nil {
			b.Fatal(err)
		}

		updated := append([]Chunk(nil), chunks...)
		for bucket := 0; bucket < bucketCount; bucket++ {
			for ordinal := 0; ordinal < insertsPerBucket; ordinal++ {
				for nonce := 0; ; nonce++ {
					data := []byte(fmt.Sprintf("v3-e2e-100k-insert-%02x-%02d-%08d", bucket, ordinal, nonce))
					id := chunkID(data)
					if int(id[0]>>4) != bucket {
						continue
					}
					if _, collision := existing[id]; collision {
						continue
					}
					existing[id] = struct{}{}
					updated = append(updated, Chunk{ID: id, Data: data})
					break
				}
			}
		}

		snapshot, err := OpenArchivePackV2Snapshot(base)
		if err != nil {
			b.Fatal(err)
		}
		candidates, err := snapshot.PredecessorCandidates(updated)
		closeErr := snapshot.Close()
		if err != nil {
			b.Fatal(err)
		}
		if closeErr != nil {
			b.Fatal(closeErr)
		}
		nextArchive, err := BuildArchivePackV2(updated, candidates)
		if err != nil {
			b.Fatal(err)
		}
		updatedRecords, dictionary, err := BuildArchiveIndexV2IRecords(nextArchive.Locations, previousDictionary)
		if err != nil {
			b.Fatal(err)
		}
		updatedTree, err := UpdateArchiveIndexV2ITree(parentTree, updatedRecords, uint32(len(dictionary.PackIDs)))
		if err != nil {
			b.Fatal(err)
		}
		newLeafPages, newInternalPages := 0, 0
		for id, raw := range updatedTree.Pages {
			if _, reused := parentTree.Pages[id]; reused {
				continue
			}
			page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil || decodedID != id {
				b.Fatalf("invalid in-memory updated page %x: %v", id[:4], decodeErr)
			}
			if page.Level == 0 {
				newLeafPages++
			} else {
				newInternalPages++
			}
		}

		unchangedIDs := 0
		unchangedLocations := 0
		changedExistingLocations := 0
		for id, oldLocation := range parent.Locations {
			newLocation, ok := nextArchive.Locations[id]
			if !ok {
				b.Fatalf("sparse append dropped existing chunk %x", id[:4])
			}
			unchangedIDs++
			if oldLocation == newLocation {
				unchangedLocations++
			} else {
				changedExistingLocations++
			}
		}
		if unchangedIDs != baseEntries || unchangedLocations != baseEntries || changedExistingLocations != 0 {
			b.Fatalf("unchanged-location accounting: old=%d unchanged-IDs=%d unchanged-locations=%d changed-existing-locations=%d",
				baseEntries, unchangedIDs, unchangedLocations, changedExistingLocations)
		}
		if len(nextArchive.Locations) != baseEntries+bucketCount*insertsPerBucket {
			b.Fatalf("updated location count=%d, want %d", len(nextArchive.Locations), baseEntries+bucketCount*insertsPerBucket)
		}

		second, err := PublishArchivePackV2Generation(base, first, nextArchive)
		if err != nil {
			b.Fatal(err)
		}
		if second == first {
			b.Fatal("sparse update did not advance the generation")
		}

		after, err := archiveV3FileInventory(base)
		if err != nil {
			b.Fatal(err)
		}
		var newPageBytes, newPackBytes, newSidecarBytes, newDictionaryBytes, newManifestBytes uint64
		newPages, newLeafPages, newInternalPages := 0, 0, 0
		for path, size := range after {
			if _, existed := before[path]; existed {
				continue
			}
			switch {
			case strings.HasPrefix(path, archiveIndexV2IPageDirectory+"/") && strings.HasSuffix(path, ".page"):
				newPages++
				newPageBytes += size
			case strings.HasPrefix(path, archiveIndexV2IDictionaryDirectory+"/") && strings.HasSuffix(path, ".dict"):
				newDictionaryBytes += size
			case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat"):
				newPackBytes += size
			case strings.HasPrefix(path, "packs/") && strings.HasSuffix(path, ".dat.refs"):
				newSidecarBytes += size
			case strings.HasPrefix(path, "generations/") && strings.HasSuffix(path, "/manifest.bin"):
				newManifestBytes += size
			}
		}

		manifestBytes, err := os.ReadFile(filepath.Join(base, "generations", second, "manifest.bin"))
		if err != nil {
			b.Fatal(err)
		}
		manifest, _, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
		if err != nil {
			b.Fatal(err)
		}
		currentPages := int(manifest.PageCount)
		if currentPages < newPages {
			b.Fatalf("page accounting underflow: current=%d new=%d", currentPages, newPages)
		}
		reusedPages := currentPages - newPages
		if currentPages != len(updatedTree.Pages) || reusedPages != int(updatedTree.ReusedPageCount) ||
			newPages != newLeafPages+newInternalPages {
			b.Fatalf("persisted/in-memory page accounting differs: persisted-current=%d tree-current=%d persisted-new=%d tree-new=%d persisted-reused=%d tree-reused=%d",
				currentPages, len(updatedTree.Pages), newPages, newLeafPages+newInternalPages, reusedPages, updatedTree.ReusedPageCount)
		}
		if reusedPages <= 0 || newPages >= basePages {
			b.Fatalf("100k end-to-end update reused no meaningful pages: base=%d current=%d new=%d reused=%d",
				basePages, currentPages, newPages, reusedPages)
		}
		headInfo, err := os.Stat(filepath.Join(base, "ARCHIVE_HEAD_V2"))
		if err != nil {
			b.Fatal(err)
		}
		headBytes := uint64(headInfo.Size())
		totalNewFileBytes := newPageBytes + newDictionaryBytes + newManifestBytes +
			headBytes + newPackBytes + newSidecarBytes
		legacyRefs, err := EncodeArchivePackV2Locations(nextArchive.Locations)
		if err != nil {
			b.Fatal(err)
		}
		legacyV2Bytes := uint64(len(legacyRefs)) + newPackBytes + newSidecarBytes +
			archiveV2ManifestSize + archiveV2HeadSize
		if newManifestBytes != archiveV2ManifestV3Size || headBytes != archiveV2HeadSize {
			b.Fatalf("unexpected publication metadata sizes: manifest=%d head=%d", newManifestBytes, headBytes)
		}

		b.ReportMetric(float64(baseEntries), "old-entries/op")
		b.ReportMetric(float64(len(nextArchive.Locations)), "new-entries/op")
		b.ReportMetric(float64(unchangedIDs), "unchanged-IDs/op")
		b.ReportMetric(float64(unchangedLocations), "unchanged-locations/op")
		b.ReportMetric(float64(changedExistingLocations), "changed-existing-locations/op")
		b.ReportMetric(float64(basePages), "base-pages/op")
		b.ReportMetric(float64(currentPages), "current-pages/op")
		b.ReportMetric(float64(newPages), "new-pages/op")
		b.ReportMetric(float64(newLeafPages), "new-leaf-pages/op")
		b.ReportMetric(float64(newInternalPages), "new-internal-pages/op")
		b.ReportMetric(float64(reusedPages), "reused-pages/op")
		b.ReportMetric(float64(newPageBytes), "new-index-page-B/op")
		b.ReportMetric(float64(newPackBytes), "new-pack-B/op")
		b.ReportMetric(float64(newSidecarBytes), "new-sidecar-B/op")
		b.ReportMetric(float64(newDictionaryBytes), "new-dictionary-B/op")
		b.ReportMetric(float64(newManifestBytes), "manifest-B/op")
		b.ReportMetric(float64(headBytes), "head-B/op")
		b.ReportMetric(float64(totalNewFileBytes), "total-new-file-B/op")
		b.ReportMetric(float64(len(legacyRefs)), "legacy-flat-refs-B/op")
		b.ReportMetric(float64(legacyV2Bytes), "legacy-v2-write-B/op")
		if legacyV2Bytes > 0 {
			b.ReportMetric(100*(1-float64(totalNewFileBytes)/float64(legacyV2Bytes)), "legacy-v2-write-reduction-pct")
		}
	}
}
