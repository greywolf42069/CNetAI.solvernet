package storagebench

import (
	"bytes"
	"fmt"
	"testing"
)

// TestArchiveIndexV2IPathCopyLocalityMatrix records page-level economics for
// several mutation-locality distributions. It deliberately does not assert
// that path-copy wins: broad updates may erase the locality advantage, and the
// result is evidence for choosing a production layout rather than a gate that
// forces one.
func TestArchiveIndexV2IPathCopyLocalityMatrix(t *testing.T) {
	const (
		entryCount = 20000
		generations = 5
		prefixBits = uint8(5)
		perPrefix = 4
	)
	workloads := []struct {
		name string
		buckets func(int) []int
	}{
		{
			name: "rotating-one-prefix",
			buckets: func(g int) []int { return []int{(g * 7) % 32} },
		},
		{
			name: "four-spread-prefixes",
			buckets: func(g int) []int {
				start := (g * 7) % 32
				return []int{start, (start + 8) % 32, (start + 16) % 32, (start + 24) % 32}
			},
		},
		{
			name: "sixteen-prefixes",
			buckets: func(g int) []int {
				out := make([]int, 16)
				start := (g * 3) % 32
				for i := range out { out[i] = (start + i*2) % 32 }
				return out
			},
		},
		{
			name: "all-prefixes",
			buckets: func(int) []int {
				out := make([]int, 32)
				for i := range out { out[i] = i }
				return out
			},
		},
	}

	for _, workload := range workloads {
		t.Run(workload.name, func(t *testing.T) {
			records := archiveIndexV2IInternalExperimentFixture(entryCount)
			global, err := BuildArchiveIndexV2ITree(records, 8)
			if err != nil { t.Fatal(err) }
			pathCopy, err := buildArchiveIndexV2IPathCopiedInternalExperiment(records, 8, nil)
			if err != nil { t.Fatal(err) }

			baseGlobalInternal := global.InternalPageCount
			basePathInternal := pathCopy.InternalPageCount
			globalSeen := make(map[ArchiveIndexV2IPageID]struct{}, len(global.Pages)*2)
			pathSeen := make(map[ArchiveIndexV2IPageID]struct{}, len(pathCopy.Pages)*2)
			for id := range global.Pages { globalSeen[id] = struct{}{} }
			for id := range pathCopy.Pages { pathSeen[id] = struct{}{} }
			var globalPages, pathPages, globalBytes, pathBytes uint64

			for generation := 1; generation <= generations; generation++ {
				records = archiveIndexV2IInternalExperimentUpdates(records, workload.buckets(generation), perPrefix, prefixBits)
				nextGlobal, updateErr := UpdateArchiveIndexV2ITree(global, records, 9)
				if updateErr != nil { t.Fatalf("global generation %d: %v", generation, updateErr) }
				nextPath, updateErr := buildArchiveIndexV2IPathCopiedInternalExperiment(records, 9, &pathCopy)
				if updateErr != nil { t.Fatalf("path-copy generation %d: %v", generation, updateErr) }

				globalLeaves := make(map[ArchiveIndexV2IPageID][]byte)
				pathLeaves := make(map[ArchiveIndexV2IPageID][]byte)
				for id, raw := range nextGlobal.Pages {
					page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
					if decodeErr != nil || decodedID != id { t.Fatalf("global generation %d page decode: %v", generation, decodeErr) }
					if page.Level == 0 { globalLeaves[id] = raw }
					if _, exists := globalSeen[id]; !exists {
						globalSeen[id] = struct{}{}
						if page.Level > 0 {
							stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
							if encodeErr != nil { t.Fatal(encodeErr) }
							globalPages++
							globalBytes += uint64(len(stored))
						}
					}
				}
				for id, raw := range nextPath.Pages {
					page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
					if decodeErr != nil || decodedID != id { t.Fatalf("path generation %d page decode: %v", generation, decodeErr) }
					if page.Level == 0 { pathLeaves[id] = raw }
					if _, exists := pathSeen[id]; !exists {
						pathSeen[id] = struct{}{}
						if page.Level > 0 {
							stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
							if encodeErr != nil { t.Fatal(encodeErr) }
							pathPages++
							pathBytes += uint64(len(stored))
						}
					}
				}
				if len(globalLeaves) != len(pathLeaves) {
					t.Fatalf("generation %d leaf page count differs: global=%d path=%d", generation, len(globalLeaves), len(pathLeaves))
				}
				for id, raw := range globalLeaves {
					if !bytes.Equal(pathLeaves[id], raw) { t.Fatalf("generation %d leaf page differs: %x", generation, id[:4]) }
				}
				global, pathCopy = nextGlobal, nextPath
			}
			if err := ValidateArchiveIndexV2ITree(global, 9); err != nil { t.Fatalf("final global tree: %v", err) }
			if err := ValidateArchiveIndexV2ITree(pathCopy, 9); err != nil { t.Fatalf("final path-copy tree: %v", err) }
			t.Logf("entries=%d generations=%d insertions=%d base_internal_pages global=%d path=%d cumulative_new_internal_pages global=%d path=%d compressed_internal_bytes global=%d path=%d path_minus_global_bytes=%d",
				entryCount, generations, generations*len(workload.buckets(1))*perPrefix,
				baseGlobalInternal, basePathInternal,
				globalPages, pathPages, globalBytes, pathBytes, int64(pathBytes)-int64(globalBytes))
		})
	}
}

func BenchmarkArchiveIndexV2IPathCopyLocalityMatrix(b *testing.B) {
	// The test above is the deterministic accounting oracle. This benchmark is
	// intentionally limited to one iteration in CI and is not a stable latency claim.
	for _, workload := range []struct {
		name string
		buckets func(int) []int
	}{
		{name: "one-prefix", buckets: func(g int) []int { return []int{(g * 7) % 32} }},
		{name: "four-prefixes", buckets: func(g int) []int { start := (g*7)%32; return []int{start, (start+8)%32, (start+16)%32, (start+24)%32} }},
		{name: "all-prefixes", buckets: func(int) []int { out:=make([]int,32); for i:=range out { out[i]=i }; return out }},
	} {
		b.Run(workload.name, func(b *testing.B) {
			for i:=0; i<b.N; i++ {
				records := archiveIndexV2IInternalExperimentFixture(20000)
				global, err := BuildArchiveIndexV2ITree(records, 8); if err != nil { b.Fatal(err) }
				pathCopy, err := buildArchiveIndexV2IPathCopiedInternalExperiment(records, 8, nil); if err != nil { b.Fatal(err) }
				for generation:=1; generation<=5; generation++ {
					records = archiveIndexV2IInternalExperimentUpdates(records, workload.buckets(generation), 4, 5)
					global, err = UpdateArchiveIndexV2ITree(global, records, 9); if err != nil { b.Fatal(err) }
					pathCopy, err = buildArchiveIndexV2IPathCopiedInternalExperiment(records, 9, &pathCopy); if err != nil { b.Fatal(err) }
				}
				if global.EntryCount != pathCopy.EntryCount { b.Fatal(fmt.Errorf("entry count mismatch")) }
			}
		})
	}
}
