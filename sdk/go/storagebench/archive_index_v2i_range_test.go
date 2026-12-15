package storagebench

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

func buildArchiveIndexV2IRangeFixture(t *testing.T, count int) (string, []ChunkID, map[ChunkID][]byte) {
	t.Helper()
	base := t.TempDir()
	chunks := make([]Chunk, count)
	dataByID := make(map[ChunkID][]byte, count)
	ids := make([]ChunkID, count)
	for i := 0; i < count; i++ {
		data := []byte(fmt.Sprintf("solvernet-v2i-range-record-%08d", i))
		id := chunkID(data)
		chunks[i] = Chunk{ID: id, Data: data}
		ids[i] = id
		dataByID[id] = data
	}
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	archive, err := BuildArchivePackV2(chunks, nil)
	if err != nil {
		t.Fatal(err)
	}
	archiveName, err := PublishArchivePackV2Generation(base, "", archive)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	records, dictionary, err := BuildArchiveIndexV2IRecords(metadata.Locations, ArchiveIndexV2IPackDictionary{})
	if err != nil {
		t.Fatal(err)
	}
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(archiveName)
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid V2 generation name: %v", err)
	}
	var archiveID [32]byte
	copy(archiveID[:], raw)
	if _, err := PublishArchiveIndexV2IGeneration(base, "", archiveID, tree, dictionary); err != nil {
		t.Fatal(err)
	}
	return base, ids, dataByID
}

func TestArchiveIndexV2ISnapshotRangeAndReadRange(t *testing.T) {
	base, ids, dataByID := buildArchiveIndexV2IRangeFixture(t, 12000)
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if snapshot.tree.Depth < 3 {
		t.Fatalf("fixture did not create a multi-level tree: depth=%d", snapshot.tree.Depth)
	}

	start, end := ids[123], ids[567]
	leaves, err := snapshot.Range(start, end, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(leaves) != 567-123+1 {
		t.Fatalf("unexpected inclusive range size: got=%d want=%d", len(leaves), 567-123+1)
	}
	for i, leaf := range leaves {
		if leaf.ID != ids[123+i] {
			t.Fatalf("range ordering/boundary mismatch at %d", i)
		}
	}
	limited, err := snapshot.Range(start, end, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 50 || limited[0].ID != start || limited[49].ID != ids[172] {
		t.Fatalf("range limit not honored: count=%d", len(limited))
	}
	read, _, err := snapshot.ReadRange(start, end, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(read) != 50 {
		t.Fatalf("ReadRange returned %d chunks, want 50", len(read))
	}
	for _, leaf := range limited {
		if !bytes.Equal(read[leaf.ID], dataByID[leaf.ID]) {
			t.Fatalf("ReadRange payload mismatch for %x", leaf.ID)
		}
	}
	empty, err := snapshot.Range(ids[len(ids)-1], ids[len(ids)-1], 0)
	if err != nil || len(empty) != 1 {
		t.Fatalf("last-key range failed: count=%d err=%v", len(empty), err)
	}
	if _, err := snapshot.Range(end, start, 0); err != ErrArchiveIndexV2IRange {
		t.Fatalf("reversed range accepted: %v", err)
	}
	if _, err := snapshot.Range(start, end, -1); err != ErrArchiveIndexV2IRange {
		t.Fatalf("negative range limit accepted: %v", err)
	}
	if _, err := snapshot.Range(ids[0], ids[len(ids)-1], 0); err != nil {
		t.Fatalf("full-tree range scan failed: %v", err)
	}
	snapshot.cacheMu.Lock()
	cachedPages := len(snapshot.pageCache)
	snapshot.cacheMu.Unlock()
	if cachedPages > archiveIndexV2IPageCacheCapacity {
		t.Fatalf("page cache exceeded configured bound: %d > %d", cachedPages, archiveIndexV2IPageCacheCapacity)
	}
}

func TestArchiveIndexV2ISnapshotRangeRejectsCorruptUncachedPage(t *testing.T) {
	base, ids, _ := buildArchiveIndexV2IRangeFixture(t, 6000)
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	rootPath := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(snapshot.tree.Root[:])+".page")
	root, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	root[len(root)-1] ^= 1
	if err := os.WriteFile(rootPath, root, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.Range(ids[0], ids[100], 0); err == nil {
		t.Fatal("range traversal accepted a corrupted uncached page")
	}
}
