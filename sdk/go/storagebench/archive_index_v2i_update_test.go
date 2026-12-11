package storagebench

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func buildArchiveIndexV2IUpdateFixture(count int) []ArchiveIndexV2ILeaf {
	records := make([]ArchiveIndexV2ILeaf, count)
	for i := range records {
		id := sha256.Sum256([]byte(fmt.Sprintf("v2i-incremental-base-%08d", i)))
		records[i] = ArchiveIndexV2ILeaf{
			ID:ChunkID(id), PackIndex:uint32(i%8), Offset:uint64(i)*64,
			StoredLength:32, PlainLength:32,
		}
	}
	return records
}

func appendArchiveIndexV2IInsertions(records []ArchiveIndexV2ILeaf, countPerBucket int, generation int) []ArchiveIndexV2ILeaf {
	out := append([]ArchiveIndexV2ILeaf(nil), records...)
	for bucket := 0; bucket < 16; bucket++ {
		for ordinal := 0; ordinal < countPerBucket; ordinal++ {
			for nonce := 0; ; nonce++ {
				id := sha256.Sum256([]byte(fmt.Sprintf("v2i-incremental-insert-%02x-%02d-%02d-%08d", bucket, generation, ordinal, nonce)))
				if int(id[0]>>4) != bucket { continue }
				out = append(out, ArchiveIndexV2ILeaf{
					ID:ChunkID(id), PackIndex:8, Offset:uint64(generation*countPerBucket*16+bucket*countPerBucket+ordinal)*64,
					StoredLength:32, PlainLength:32,
				})
				break
			}
		}
	}
	return out
}

func TestArchiveIndexV2IIncrementalUpdatePreservesUntouchedPages(t *testing.T) {
	base := buildArchiveIndexV2IUpdateFixture(10000)
	previous, err := BuildArchiveIndexV2ITree(base, 8)
	if err != nil { t.Fatal(err) }
	updatedRecords := appendArchiveIndexV2IInsertions(base, 2, 1)

	incremental, err := UpdateArchiveIndexV2ITree(previous, updatedRecords, 9)
	if err != nil { t.Fatal(err) }
	if err := ValidateArchiveIndexV2ITree(incremental, 9); err != nil { t.Fatal(err) }

	full, err := BuildArchiveIndexV2ITree(updatedRecords, 9, previous.Pages)
	if err != nil { t.Fatal(err) }
	if incremental.ReusedPageCount <= full.ReusedPageCount {
		t.Fatalf("incremental update reused no more pages than full rebuild: incremental=%d full=%d", incremental.ReusedPageCount, full.ReusedPageCount)
	}
	if incremental.ReusedPageCount < previous.LeafPageCount/2 {
		t.Fatalf("incremental update failed to preserve most untouched leaves: reused=%d previous-leaves=%d", incremental.ReusedPageCount, previous.LeafPageCount)
	}

	for _, want := range updatedRecords {
		got, err := LookupArchiveIndexV2ITree(incremental.Root, incremental.Pages, want.ID)
		if err != nil || got != want { t.Fatalf("incremental lookup %x: got=%+v err=%v want=%+v", want.ID[:4], got, err, want) }
	}
}

func TestArchiveIndexV2IIncrementalUpdateHandlesReplaceDeleteAndSplit(t *testing.T) {
	base := buildArchiveIndexV2IUpdateFixture(10000)
	previous, err := BuildArchiveIndexV2ITree(base, 8)
	if err != nil { t.Fatal(err) }

	var target ArchiveIndexV2IPage
	found := false
	for id, raw := range previous.Pages {
		page, decoded, decodeErr := DecodeArchiveIndexV2IPage(raw)
		if decodeErr != nil || decoded != id { t.Fatal("previous page decode failed") }
		if page.Level == 0 && len(page.Leaves) == ArchiveIndexV2ILeafCapacity {
			target, found = page, true
			break
		}
	}
	if !found { t.Fatal("fixture did not produce a full leaf page") }

	deletedID := target.Leaves[0].ID
	replaced := target.Leaves[1]
	replaced.PackIndex = 9
	replaced.Offset += 4096
	var inserts []ArchiveIndexV2ILeaf
	for nonce := 0; len(inserts) < 2; nonce++ {
		id := sha256.Sum256([]byte(fmt.Sprintf("v2i-incremental-split-%08d", nonce)))
		if id[0]>>4 != target.Leaves[0].ID[0]>>4 ||
			bytes.Compare(id[:], target.Leaves[0].ID[:]) <= 0 ||
			bytes.Compare(id[:], target.Leaves[len(target.Leaves)-1].ID[:]) >= 0 {
			continue
		}
		inserts = append(inserts, ArchiveIndexV2ILeaf{
			ID:ChunkID(id), PackIndex:9, Offset:uint64(1_000_000+nonce)*64,
			StoredLength:32, PlainLength:32,
		})
	}

	updatedRecords := make([]ArchiveIndexV2ILeaf, 0, len(base)+1)
	for _, record := range base {
		if record.ID == deletedID { continue }
		if record.ID == replaced.ID { record = replaced }
		updatedRecords = append(updatedRecords, record)
	}
	updatedRecords = append(updatedRecords, inserts...)
	updated, err := UpdateArchiveIndexV2ITree(previous, updatedRecords, 10)
	if err != nil { t.Fatal(err) }
	if err := ValidateArchiveIndexV2ITree(updated, 10); err != nil { t.Fatal(err) }
	if updated.LeafPageCount != previous.LeafPageCount+1 {
		t.Fatalf("full page split count mismatch: previous=%d updated=%d", previous.LeafPageCount, updated.LeafPageCount)
	}
	if updated.ReusedPageCount < previous.LeafPageCount-1 {
		t.Fatalf("unaffected leaves were not preserved: reused=%d previous-leaves=%d", updated.ReusedPageCount, previous.LeafPageCount)
	}
	if _, err := LookupArchiveIndexV2ITree(updated.Root, updated.Pages, deletedID); err == nil {
		t.Fatal("deleted key remained visible")
	}
	got, err := LookupArchiveIndexV2ITree(updated.Root, updated.Pages, replaced.ID)
	if err != nil || got != replaced { t.Fatalf("replaced record lookup: got=%+v err=%v", got, err) }
	for _, want := range inserts {
		got, err := LookupArchiveIndexV2ITree(updated.Root, updated.Pages, want.ID)
		if err != nil || got != want { t.Fatalf("inserted record lookup: got=%+v err=%v", got, err) }
	}
}

func TestArchiveIndexV2IIncrementalUpdatePreservesDenseSmallTreeLeaves(t *testing.T) {
	base := buildArchiveIndexV2IUpdateFixture(160)
	previous, err := BuildArchiveIndexV2ITree(base, 8)
	if err != nil { t.Fatal(err) }
	if previous.EntryCount >= ArchiveIndexV2ILeafCapacity*4 {
		t.Fatalf("fixture unexpectedly entered bucketed layout: entries=%d", previous.EntryCount)
	}

	maxID := base[0].ID
	for _, record := range base[1:] {
		if bytes.Compare(record.ID[:], maxID[:]) > 0 { maxID = record.ID }
	}
	var inserts []ArchiveIndexV2ILeaf
	for nonce := 0; len(inserts) < 5; nonce++ {
		id := sha256.Sum256([]byte(fmt.Sprintf("v2i-small-tail-insert-%08d", nonce)))
		if bytes.Compare(id[:], maxID[:]) <= 0 { continue }
		inserts = append(inserts, ArchiveIndexV2ILeaf{
			ID:ChunkID(id), PackIndex:8, Offset:uint64(nonce+1)*64,
			StoredLength:32, PlainLength:32,
		})
	}
	updatedRecords := append(append([]ArchiveIndexV2ILeaf(nil), base...), inserts...)
	updated, err := UpdateArchiveIndexV2ITree(previous, updatedRecords, 9)
	if err != nil { t.Fatal(err) }
	if err := ValidateArchiveIndexV2ITree(updated, 9); err != nil { t.Fatal(err) }
	if updated.ReusedPageCount < previous.LeafPageCount {
		t.Fatalf("dense small-tree append failed to preserve old leaves: reused=%d previous-leaves=%d", updated.ReusedPageCount, previous.LeafPageCount)
	}
	for _, want := range inserts {
		got, err := LookupArchiveIndexV2ITree(updated.Root, updated.Pages, want.ID)
		if err != nil || got != want {
			t.Fatalf("small-tree inserted lookup: got=%+v err=%v want=%+v", got, err, want)
		}
	}
}
