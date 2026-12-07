package storagebench

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestChunkArchiveSnapshotRoundTripAndRandomRead(t *testing.T) {
	data := deterministicBytes(37*1024+19, 0x51a7)
	manifest, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	dir := t.TempDir()
	generation, err := WriteChunkArchiveSnapshot(dir, chunks)
	if err != nil { t.Fatal(err) }
	index, payloadPath, loadedGeneration, err := LoadChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if generation != loadedGeneration { t.Fatalf("generation mismatch: %s != %s", generation, loadedGeneration) }

	first, last := uint64(7), uint64(11)
	ids := manifest.Chunks[first:last]
	gotChunks, indexStats, bytesRead, err := ReadChunkArchiveChunks(index, payloadPath, ids)
	if err != nil { t.Fatal(err) }
	if len(gotChunks) != int(last-first) { t.Fatalf("got %d chunks, want %d", len(gotChunks), last-first) }
	if indexStats.IndexPagesRead == 0 || indexStats.IndexBytesRead == 0 { t.Fatalf("missing index I/O accounting: %+v", indexStats) }
	if bytesRead == 0 { t.Fatal("no payload bytes read") }
	for i, id := range ids {
		want := data[int((first+uint64(i))*uint64(manifest.ChunkSize)):int((first+uint64(i)+1)*uint64(manifest.ChunkSize))]
		if !bytes.Equal(gotChunks[id], want) { t.Fatalf("chunk %x differs", id) }
	}
	rangeOffset, rangeLength := uint64(7*1024+31), uint64(3*1024+77)
	rangeIDs := manifest.Chunks[rangeOffset/1024 : (rangeOffset+rangeLength-1)/1024+1]
	selected, _, _, err := ReadChunkArchiveChunks(index, payloadPath, rangeIDs)
	if err != nil { t.Fatal(err) }
	result, err := ReadFixedRange(manifest, selected, rangeOffset, rangeLength)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(result.Data, data[int(rangeOffset):int(rangeOffset+rangeLength)]) { t.Fatal("disk-backed logical range differs") }
}

func TestChunkArchiveSnapshotDeduplicatesAndReusesGeneration(t *testing.T) {
	_, chunks, err := Chunkify(bytes.Repeat([]byte("same block"), 1024), 256)
	if err != nil { t.Fatal(err) }
	dir := t.TempDir()
	first, err := WriteChunkArchiveSnapshot(dir, chunks)
	if err != nil { t.Fatal(err) }
	second, err := WriteChunkArchiveSnapshot(dir, chunks)
	if err != nil { t.Fatal(err) }
	if first != second { t.Fatalf("identical archive changed generation: %s != %s", first, second) }
	index, path, _, err := LoadChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	var stored uint64
	for _, entry := range index.Entries { stored += uint64(entry.StoredLength) }
	if uint64(info.Size()) != stored { t.Fatalf("payload size %d != indexed bytes %d", info.Size(), stored) }
	if len(index.Entries) >= len(chunks) { t.Fatal("duplicate fixture did not deduplicate") }
}

func TestChunkArchiveRejectsCorruptPayloadAndHead(t *testing.T) {
	data := deterministicBytes(4096, 0xc0ffee)
	_, chunks, err := Chunkify(data, 512)
	if err != nil { t.Fatal(err) }
	dir := t.TempDir()
	if _, err := WriteChunkArchiveSnapshot(dir, chunks); err != nil { t.Fatal(err) }
	index, path, _, err := LoadChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	payload, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	payload[0] ^= 0xff
	if err := os.WriteFile(path, payload, 0o600); err != nil { t.Fatal(err) }
	if _, _, _, err := LoadChunkArchiveSnapshot(dir); !errors.Is(err, ErrChunkArchiveGeneration) { t.Fatalf("corrupt payload accepted: %v", err) }
	if _, _, _, err := ReadChunkArchiveChunks(index, path, []ChunkID{index.Entries[0].ID}); err == nil { t.Fatal("corrupt chunk accepted by range reader") }

	// Use a fresh store for the independent HEAD checksum mutation.
	headDir := t.TempDir()
	if _, err := WriteChunkArchiveSnapshot(headDir, chunks); err != nil { t.Fatal(err) }
	headPath := filepath.Join(headDir, "ARCHIVE_HEAD")
	head, err := os.ReadFile(headPath)
	if err != nil { t.Fatal(err) }
	head[12] ^= 1
	if err := os.WriteFile(headPath, head, 0o600); err != nil { t.Fatal(err) }
	if _, _, _, err := LoadChunkArchiveSnapshot(headDir); !errors.Is(err, ErrChunkArchiveHead) { t.Fatalf("corrupt archive head accepted: %v", err) }
}
