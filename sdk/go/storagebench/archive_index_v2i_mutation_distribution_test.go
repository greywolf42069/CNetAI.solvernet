package storagebench

import (
	"bytes"
	"fmt"
	"testing"
	"sort"
	"time"
)

const archiveIndexV2IMutationReplayPrefixBits = uint8(5)

type archiveIndexV2IMutationDistribution struct {
	name           string
	buckets        func(generation int) []int
	deletePerBucket int
	insertPerBucket int
}

func archiveIndexV2IMutationDistributions() []archiveIndexV2IMutationDistribution {
	all := make([]int, 32)
	for i := range all {
		all[i] = i
	}
	return []archiveIndexV2IMutationDistribution{
		{
			name: "mixed-prefix",
			buckets: func(generation int) []int {
				counts := [...]int{1, 4, 16, 2, 8}
				count := counts[(generation-1)%len(counts)]
				out := make([]int, count)
				for i := range out {
					out[i] = ((generation-1)*7 + i*(32/count)) % 32
				}
				return out
			},
			deletePerBucket: 2,
			insertPerBucket: 4,
		},
		{
			name: "broad-prefix",
			buckets: func(int) []int { return append([]int(nil), all...) },
			insertPerBucket: 2,
		},
		{
			name: "deletion-localized",
			buckets: func(generation int) []int { return []int{((generation-1)*7)%32} },
			deletePerBucket: 4,
		},
		{
			name: "deletion-broad",
			buckets: func(int) []int { return append([]int(nil), all...) },
			deletePerBucket: 2,
		},
	}
}

func archiveIndexV2IDeletePrefixRecords(
	records []ArchiveIndexV2ILeaf,
	buckets []int,
	perBucket int,
	prefixBits uint8,
) ([]ArchiveIndexV2ILeaf, int, error) {
	if perBucket == 0 {
		return append([]ArchiveIndexV2ILeaf(nil), records...), 0, nil
	}
	remaining := make(map[int]int, len(buckets))
	for _, bucket := range buckets {
		if bucket < 0 || bucket >= 1<<prefixBits || remaining[bucket] != 0 {
			return nil, 0, fmt.Errorf("invalid or duplicate deletion bucket %d", bucket)
		}
		remaining[bucket] = perBucket
	}
	out := make([]ArchiveIndexV2ILeaf, 0, len(records))
	deleted := 0
	for _, record := range records {
		bucket := int(archiveIndexV2IPrefix(record.ID, 0, prefixBits))
		if remaining[bucket] > 0 {
			remaining[bucket]--
			deleted++
			continue
		}
		out = append(out, record)
	}
	for bucket, count := range remaining {
		if count != 0 {
			return nil, deleted, fmt.Errorf("prefix %d had only %d deletions available", bucket, perBucket-count)
		}
	}
	return out, deleted, nil
}

type archiveIndexV2IReplayAccounting struct {
	baseLeafPages     uint64
	baseLeafBytes     uint64
	newLeafPages      uint64
	newLeafBytes      uint64
	basePayloadBytes  uint64
	newPayloadBytes   uint64
	baseInternalPages uint64
	baseInternalBytes uint64
	newInternalPages  uint64
	newInternalBytes  uint64
	finalTree         ArchiveIndexV2ITree
}

// archiveIndexV2IPageStoredAccounting measures the actual encoded storage
// representation for every page, not its in-memory 4 KiB buffer size.
func archiveIndexV2IPageStoredAccounting(tree ArchiveIndexV2ITree) (leafPages, leafBytes, internalPages, internalBytes uint64, err error) {
	for id, raw := range tree.Pages {
		page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decodedID != id {
			return 0, 0, 0, 0, fmt.Errorf("decode page %x: %w", id[:4], ErrArchiveIndexV2ITree)
		}
		stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
		if encodeErr != nil {
			return 0, 0, 0, 0, encodeErr
		}
		if page.Level == 0 {
			leafPages++
			leafBytes += uint64(len(stored))
		} else {
			internalPages++
			internalBytes += uint64(len(stored))
		}
	}
	return leafPages, leafBytes, internalPages, internalBytes, nil
}

func archiveIndexV2IPayloadStoredBytes(records []ArchiveIndexV2ILeaf) (uint64, error) {
	var total uint64
	for _, record := range records {
		if uint64(record.StoredLength) > ^uint64(0)-total {
			return 0, fmt.Errorf("payload byte accounting overflow")
		}
		total += uint64(record.StoredLength)
	}
	return total, nil
}

func archiveIndexV2IInternalStoredAccounting(tree ArchiveIndexV2ITree) (uint64, uint64, error) {
	_, _, pages, totalBytes, err := archiveIndexV2IPageStoredAccounting(tree)
	return pages, totalBytes, err
}

func archiveIndexV2IRunMutationDistribution(
	workload archiveIndexV2IMutationDistribution,
	layout string,
	entries int,
) (archiveIndexV2IReplayAccounting, error) {
	records := archiveIndexV2IInternalExperimentFixture(entries)
	var tree ArchiveIndexV2ITree
	var err error
	if layout == "global" {
		tree, err = BuildArchiveIndexV2ITree(records, 8)
	} else if layout == "path-copy" {
		tree, err = buildArchiveIndexV2IPathCopiedInternalExperiment(records, 8, nil)
	} else {
		return archiveIndexV2IReplayAccounting{}, fmt.Errorf("unknown layout %q", layout)
	}
	if err != nil {
		return archiveIndexV2IReplayAccounting{}, err
	}
	baseLeafPages, baseLeafBytes, baseInternalPages, baseInternalBytes, err := archiveIndexV2IPageStoredAccounting(tree)
	if err != nil {
		return archiveIndexV2IReplayAccounting{}, err
	}
	basePayloadBytes, err := archiveIndexV2IPayloadStoredBytes(records)
	if err != nil {
		return archiveIndexV2IReplayAccounting{}, err
	}
	accounting := archiveIndexV2IReplayAccounting{
		baseLeafPages: baseLeafPages, baseLeafBytes: baseLeafBytes,
		basePayloadBytes: basePayloadBytes,
		baseInternalPages: baseInternalPages, baseInternalBytes: baseInternalBytes,
	}
	seen := make(map[ArchiveIndexV2IPageID]struct{}, len(tree.Pages)*2)
	for id := range tree.Pages {
		seen[id] = struct{}{}
	}

	for generation := 1; generation <= 5; generation++ {
		previousIDs := make(map[ChunkID]struct{}, len(records))
		for _, record := range records { previousIDs[record.ID] = struct{}{} }
		buckets := workload.buckets(generation)
		nextRecords, _, updateErr := archiveIndexV2IDeletePrefixRecords(
			records, buckets, workload.deletePerBucket, archiveIndexV2IMutationReplayPrefixBits,
		)
		if updateErr != nil {
			return archiveIndexV2IReplayAccounting{}, fmt.Errorf("%s generation %d delete: %w", workload.name, generation, updateErr)
		}
		if workload.insertPerBucket > 0 {
			nextRecords = archiveIndexV2IInternalExperimentUpdates(
				nextRecords, buckets, workload.insertPerBucket,
				archiveIndexV2IMutationReplayPrefixBits,
			)
		}
		var next ArchiveIndexV2ITree
		if layout == "global" {
			next, err = UpdateArchiveIndexV2ITree(tree, nextRecords, 9)
		} else {
			next, err = buildArchiveIndexV2IPathCopiedInternalExperiment(nextRecords, 9, &tree)
		}
		if err != nil {
			return archiveIndexV2IReplayAccounting{}, fmt.Errorf("%s generation %d update: %w", workload.name, generation, err)
		}
		if err := ValidateArchiveIndexV2ITree(next, 9); err != nil {
			return archiveIndexV2IReplayAccounting{}, fmt.Errorf("%s generation %d validation: %w", workload.name, generation, err)
		}
		for id, raw := range next.Pages {
			if _, exists := seen[id]; exists {
				continue
			}
			seen[id] = struct{}{}
			page, decodedID, decodeErr := DecodeArchiveIndexV2IPage(raw)
			if decodeErr != nil || decodedID != id {
				return archiveIndexV2IReplayAccounting{}, fmt.Errorf("%s generation %d new page: %w", workload.name, generation, ErrArchiveIndexV2ITree)
			}
			stored, encodeErr := encodeArchiveIndexV2IPageStorage(raw)
			if encodeErr != nil {
				return archiveIndexV2IReplayAccounting{}, encodeErr
			}
			if page.Level == 0 {
				accounting.newLeafPages++
				accounting.newLeafBytes += uint64(len(stored))
			} else {
				accounting.newInternalPages++
				accounting.newInternalBytes += uint64(len(stored))
			}
		}
		for _, record := range nextRecords {
			if _, existed := previousIDs[record.ID]; !existed {
				if uint64(record.StoredLength) > ^uint64(0)-accounting.newPayloadBytes {
					return archiveIndexV2IReplayAccounting{}, fmt.Errorf("new payload byte accounting overflow")
				}
				accounting.newPayloadBytes += uint64(record.StoredLength)
			}
		}
		records, tree = nextRecords, next
	}
	accounting.finalTree = tree
	return accounting, nil
}

func archiveIndexV2ISameLeafPages(a, b ArchiveIndexV2ITree) bool {
	leavesA := make(map[ArchiveIndexV2IPageID][]byte)
	leavesB := make(map[ArchiveIndexV2IPageID][]byte)
	for id, raw := range a.Pages {
		page, _, err := DecodeArchiveIndexV2IPage(raw)
		if err == nil && page.Level == 0 {
			leavesA[id] = raw
		}
	}
	for id, raw := range b.Pages {
		page, _, err := DecodeArchiveIndexV2IPage(raw)
		if err == nil && page.Level == 0 {
			leavesB[id] = raw
		}
	}
	if len(leavesA) != len(leavesB) {
		return false
	}
	for id, raw := range leavesA {
		if !bytes.Equal(raw, leavesB[id]) {
			return false
		}
	}
	return true
}

// This deterministic replay compares the lifetime internal-page byte cost,
// including the initial metadata footprint, for five successive generations.
// It is synthetic workload coverage; it does not supply production mutation
// weights or select a production layout.
func TestArchiveIndexV2IPathCopyMutationDistributions(t *testing.T) {
	entriesToTest := []int{20000, 100000, 1000000}
	// The race detector magnifies the CPU cost of deterministic page
	// compression. Keep race coverage at representative scales; the 1M
	// accounting workload remains covered by the ordinary test and benchmark.
	if archiveIndexV2IRaceEnabled() {
		entriesToTest = []int{20000, 100000}
	}
	for _, entries := range entriesToTest {
		for _, workload := range archiveIndexV2IMutationDistributions() {
			t.Run(fmt.Sprintf("%d/%s", entries, workload.name), func(t *testing.T) {
				global, err := archiveIndexV2IRunMutationDistribution(workload, "global", entries)
				if err != nil {
					t.Fatal(err)
				}
				pathCopy, err := archiveIndexV2IRunMutationDistribution(workload, "path-copy", entries)
				if err != nil {
					t.Fatal(err)
				}
				if !archiveIndexV2ISameLeafPages(global.finalTree, pathCopy.finalTree) {
					t.Fatal("global and path-copy layouts produced different final leaf pages")
				}
				globalLifetime := global.baseInternalBytes + global.newInternalBytes
				pathLifetime := pathCopy.baseInternalBytes + pathCopy.newInternalBytes
				t.Logf(
					"entries=%d generations=5 workload=%s global_base_leaf_pages=%d path_base_leaf_pages=%d global_base_leaf_bytes=%d path_base_leaf_bytes=%d global_new_leaf_pages=%d path_new_leaf_pages=%d global_new_leaf_bytes=%d path_new_leaf_bytes=%d global_base_payload_bytes=%d path_base_payload_bytes=%d global_new_payload_bytes=%d path_new_payload_bytes=%d global_base_internal_pages=%d path_base_internal_pages=%d global_base_internal_bytes=%d path_base_internal_bytes=%d global_new_internal_pages=%d path_new_internal_pages=%d global_new_internal_bytes=%d path_new_internal_bytes=%d global_lifetime_internal_bytes=%d path_lifetime_internal_bytes=%d path_minus_global_lifetime_bytes=%d",
					entries, workload.name,
					global.baseLeafPages, pathCopy.baseLeafPages, global.baseLeafBytes, pathCopy.baseLeafBytes,
					global.newLeafPages, pathCopy.newLeafPages, global.newLeafBytes, pathCopy.newLeafBytes,
					global.basePayloadBytes, pathCopy.basePayloadBytes, global.newPayloadBytes, pathCopy.newPayloadBytes,
					global.baseInternalPages, pathCopy.baseInternalPages,
					global.baseInternalBytes, pathCopy.baseInternalBytes,
					global.newInternalPages, pathCopy.newInternalPages,
					global.newInternalBytes, pathCopy.newInternalBytes,
					globalLifetime, pathLifetime, int64(pathLifetime)-int64(globalLifetime),
				)
			})
		}
	}
}

// Each benchmark operation contains five independently timed replays. This
// keeps useful timing samples even when CI invokes the benchmark with -benchtime=1x.
// Repeated local runs should still use -count=10 or more on a controlled host.
func BenchmarkArchiveIndexV2IPathCopyMutationDistributions(b *testing.B) {
	const samplesPerOperation = 5
	for _, entries := range []int{20000, 100000} {
		for _, workload := range archiveIndexV2IMutationDistributions() {
			for _, layout := range []string{"global", "path-copy"} {
				b.Run(fmt.Sprintf("%d/%s/%s", entries, workload.name, layout), func(b *testing.B) {
					b.ReportAllocs()
					durations := make([]int64, 0, b.N*samplesPerOperation)
					var result archiveIndexV2IReplayAccounting
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						for sample := 0; sample < samplesPerOperation; sample++ {
							started := time.Now()
							var err error
							result, err = archiveIndexV2IRunMutationDistribution(workload, layout, entries)
							durations = append(durations, time.Since(started).Nanoseconds())
							if err != nil {
								b.Fatal(err)
							}
						}
					}
					b.StopTimer()
					sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
					median := durations[len(durations)/2]
					p90 := durations[(len(durations)*9-1)/10]
					b.ReportMetric(float64(median), "median-ns/sample")
					b.ReportMetric(float64(p90), "p90-ns/sample")
					b.ReportMetric(float64(result.baseLeafPages), "base-leaf-pages/op")
					b.ReportMetric(float64(result.baseLeafBytes), "base-leaf-B/op")
					b.ReportMetric(float64(result.newLeafPages), "five-gen-new-leaf-pages/op")
					b.ReportMetric(float64(result.newLeafBytes), "five-gen-new-leaf-B/op")
					b.ReportMetric(float64(result.basePayloadBytes), "base-payload-B/op")
					b.ReportMetric(float64(result.newPayloadBytes), "five-gen-new-payload-B/op")
					b.ReportMetric(float64(result.baseInternalPages), "base-internal-pages/op")
					b.ReportMetric(float64(result.baseInternalBytes), "base-internal-B/op")
					b.ReportMetric(float64(result.newInternalPages), "five-gen-new-internal-pages/op")
					b.ReportMetric(float64(result.newInternalBytes), "five-gen-new-internal-B/op")
					b.ReportMetric(float64(result.baseInternalBytes+result.newInternalBytes), "lifetime-internal-B/op")
				})
			}
		}
	}
}


// BenchmarkArchiveIndexV2IPathCopyMutationDistributions1M is a one-replay
// synthetic scale validation. Byte accounting is deterministic; the single
// timing sample is a capacity smoke measurement, not a latency claim.
func BenchmarkArchiveIndexV2IPathCopyMutationDistributions1M(b *testing.B) {
	for _, workload := range archiveIndexV2IMutationDistributions() {
		for _, layout := range []string{"global", "path-copy"} {
			b.Run(fmt.Sprintf("%s/%s", workload.name, layout), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				var result archiveIndexV2IReplayAccounting
				for i := 0; i < b.N; i++ {
					var err error
					result, err = archiveIndexV2IRunMutationDistribution(workload, layout, 1000000)
					if err != nil { b.Fatal(err) }
				}
				b.ReportMetric(float64(result.baseLeafPages), "base-leaf-pages/op")
				b.ReportMetric(float64(result.baseLeafBytes), "base-leaf-B/op")
				b.ReportMetric(float64(result.newLeafPages), "five-gen-new-leaf-pages/op")
				b.ReportMetric(float64(result.newLeafBytes), "five-gen-new-leaf-B/op")
				b.ReportMetric(float64(result.basePayloadBytes), "base-payload-B/op")
				b.ReportMetric(float64(result.newPayloadBytes), "five-gen-new-payload-B/op")
				b.ReportMetric(float64(result.baseInternalPages), "base-internal-pages/op")
				b.ReportMetric(float64(result.baseInternalBytes), "base-internal-B/op")
				b.ReportMetric(float64(result.newInternalPages), "five-gen-new-internal-pages/op")
				b.ReportMetric(float64(result.newInternalBytes), "five-gen-new-internal-B/op")
				b.ReportMetric(float64(result.baseInternalBytes+result.newInternalBytes), "lifetime-internal-B/op")
			})
		}
	}
}


// archiveIndexV2ISensitivityWorkloads isolates prefix spread and mutation
// intensity. Each workload mutates a fixed number of records per generation;
// only the selected prefix set or total mutation count changes.
func archiveIndexV2ISensitivityWorkloads() []archiveIndexV2IMutationDistribution {
	spread := []struct{name string; count int}{
		{"spread-1-of-32", 1}, {"spread-4-of-32", 4},
		{"spread-16-of-32", 16}, {"spread-32-of-32", 32},
	}
	var out []archiveIndexV2IMutationDistribution
	for _, item := range spread {
		buckets := make([]int, item.count)
		for i := range buckets { buckets[i] = i * 32 / item.count }
		perBucket := 128 / item.count
		out = append(out, archiveIndexV2IMutationDistribution{
			name: item.name,
			buckets: func(int) []int { return append([]int(nil), buckets...) },
			deletePerBucket: perBucket, insertPerBucket: perBucket,
		})
	}
	for _, total := range []int{32, 128, 512, 2048} {
		perBucket := total / (2 * 4)
		out = append(out, archiveIndexV2IMutationDistribution{
			name: fmt.Sprintf("intensity-%d-record-changes-4-prefixes", total),
			buckets: func(int) []int { return []int{0, 8, 16, 24} },
			deletePerBucket: perBucket, insertPerBucket: perBucket,
		})
	}
	return out
}

// TestArchiveIndexV2IPathCopySensitivity checks equivalence and accounting at
// 100k while independently varying prefix spread and mutation intensity.
func TestArchiveIndexV2IPathCopySensitivity(t *testing.T) {
	for _, workload := range archiveIndexV2ISensitivityWorkloads() {
		t.Run(workload.name, func(t *testing.T) {
			global, err := archiveIndexV2IRunMutationDistribution(workload, "global", 100000)
			if err != nil { t.Fatal(err) }
			pathCopy, err := archiveIndexV2IRunMutationDistribution(workload, "path-copy", 100000)
			if err != nil { t.Fatal(err) }
			if !archiveIndexV2ISameLeafPages(global.finalTree, pathCopy.finalTree) {
				t.Fatal("global and path-copy layouts produced different final leaf pages")
			}
			t.Logf("workload=%s global_lifetime_internal_bytes=%d path_copy_lifetime_internal_bytes=%d path_minus_global_bytes=%d",
				workload.name, global.baseInternalBytes+global.newInternalBytes,
				pathCopy.baseInternalBytes+pathCopy.newInternalBytes,
				int64(pathCopy.baseInternalBytes+pathCopy.newInternalBytes)-int64(global.baseInternalBytes+global.newInternalBytes))
		})
	}
}

// BenchmarkArchiveIndexV2IPathCopySensitivity1M is a one-replay 1M-entry
// synthetic sensitivity sweep; it is capacity/accounting evidence, not a
// statistically meaningful latency comparison.
func BenchmarkArchiveIndexV2IPathCopySensitivity1M(b *testing.B) {
	for _, workload := range archiveIndexV2ISensitivityWorkloads() {
		for _, layout := range []string{"global", "path-copy"} {
			b.Run(fmt.Sprintf("%s/%s", workload.name, layout), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				var result archiveIndexV2IReplayAccounting
				for i := 0; i < b.N; i++ {
					var err error
					result, err = archiveIndexV2IRunMutationDistribution(workload, layout, 1000000)
					if err != nil { b.Fatal(err) }
				}
				b.ReportMetric(float64(result.baseLeafPages), "base-leaf-pages/op")
				b.ReportMetric(float64(result.baseLeafBytes), "base-leaf-B/op")
				b.ReportMetric(float64(result.newLeafPages), "five-gen-new-leaf-pages/op")
				b.ReportMetric(float64(result.newLeafBytes), "five-gen-new-leaf-B/op")
				b.ReportMetric(float64(result.basePayloadBytes), "base-payload-B/op")
				b.ReportMetric(float64(result.newPayloadBytes), "five-gen-new-payload-B/op")
				b.ReportMetric(float64(result.baseInternalPages), "base-internal-pages/op")
				b.ReportMetric(float64(result.newInternalPages), "five-gen-new-internal-pages/op")
				b.ReportMetric(float64(result.baseInternalBytes+result.newInternalBytes), "lifetime-internal-B/op")
			})
		}
	}
}
