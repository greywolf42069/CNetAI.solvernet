package storagebench

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"time"
	"path/filepath"
	"testing"
	"strings"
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

func TestArchiveCrashChild(t *testing.T) {
	stage := os.Getenv("SOLVERNET_ARCHIVE_CRASH_STAGE")
	if stage == "" { return }
	dir := os.Getenv("SOLVERNET_ARCHIVE_CRASH_DIR")
	data := deterministicBytes(8192, 0x9911)
	_, chunks, err := Chunkify(data, 512)
	if err != nil { t.Fatal(err) }
	_, err = writeChunkArchiveSnapshotWithHook(dir, chunks, func(current string) error {
		if current == stage { os.Exit(86) }
		return nil
	})
	if err != nil { t.Fatal(err) }
	os.Exit(0)
}

func TestChunkArchiveProcessTerminationBoundaries(t *testing.T) {
	oldData := deterministicBytes(4096, 0x1001)
	_, oldChunks, err := Chunkify(oldData, 512)
	if err != nil { t.Fatal(err) }
	newData := deterministicBytes(8192, 0x9911)
	_, _, err = Chunkify(newData, 512)
	if err != nil { t.Fatal(err) }
	stages := []string{"generation_synced", "generation_published", "head_temp_synced", "head_published"}
	for _, stage := range stages {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			oldGeneration, err := WriteChunkArchiveSnapshot(dir, oldChunks)
			if err != nil { t.Fatal(err) }
			cmd := exec.Command(os.Args[0], "-test.run=^TestArchiveCrashChild$")
			cmd.Env = append(os.Environ(), "SOLVERNET_ARCHIVE_CRASH_STAGE="+stage, "SOLVERNET_ARCHIVE_CRASH_DIR="+dir)
			err = cmd.Run()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 86 { t.Fatalf("child did not terminate at %s: %v", stage, err) }
			_, _, gotGeneration, err := LoadChunkArchiveSnapshot(dir)
			if err != nil { t.Fatalf("archive unreadable after %s: %v", stage, err) }
			if stage == "head_published" {
				if gotGeneration == oldGeneration { t.Fatal("published HEAD still references old generation") }
			} else if gotGeneration != oldGeneration {
				t.Fatalf("HEAD changed before publication at %s: %s != %s", stage, gotGeneration, oldGeneration)
			}
			// A writer must reacquire the kernel lock after abrupt child exit.
			if _, err := WriteChunkArchiveSnapshot(dir, oldChunks); err != nil {
				t.Fatalf("writer lock remained held after child exit: %v", err)
			}
			if _, err := PruneChunkArchiveGenerations(dir, 1); err != nil {
				t.Fatalf("offline prune failed after interrupted publication: %v", err)
			}
			genEntries, err := os.ReadDir(filepath.Join(dir, "archive-generations"))
			if err != nil { t.Fatal(err) }
			for _, entry := range genEntries {
				if strings.HasPrefix(entry.Name(), ".stage-") { t.Fatalf("orphan staging directory remains: %s", entry.Name()) }
			}
			baseEntries, err := os.ReadDir(dir)
			if err != nil { t.Fatal(err) }
			for _, entry := range baseEntries {
				if strings.HasPrefix(entry.Name(), ".ARCHIVE_HEAD-") { t.Fatalf("orphan temporary HEAD remains: %s", entry.Name()) }
			}
		})
	}
}

func TestChunkArchiveWriterLockSerializesWriters(t *testing.T) {
	dir := t.TempDir()
	unlock, err := acquireChunkArchiveLock(dir)
	if err != nil { t.Fatal(err) }
	data := deterministicBytes(1024, 0xabc)
	_, chunks, err := Chunkify(data, 256)
	if err != nil { t.Fatal(err) }
	done := make(chan error, 1)
	go func() { _, writeErr := WriteChunkArchiveSnapshot(dir, chunks); done <- writeErr }()
	select {
	case err := <-done:
		t.Fatalf("writer passed held process lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	if err := unlock(); err != nil { t.Fatal(err) }
	select {
	case err := <-done:
		if err != nil { t.Fatal(err) }
	case <-time.After(5 * time.Second):
		t.Fatal("writer remained blocked after lock release")
	}
}

func TestPruneChunkArchiveGenerationsQuiescent(t *testing.T) {
	dir := t.TempDir()
	firstData := deterministicBytes(1024, 0x111)
	_, firstChunks, err := Chunkify(firstData, 256)
	if err != nil { t.Fatal(err) }
	first, err := WriteChunkArchiveSnapshot(dir, firstChunks)
	if err != nil { t.Fatal(err) }
	secondData := deterministicBytes(1024, 0x222)
	_, secondChunks, err := Chunkify(secondData, 256)
	if err != nil { t.Fatal(err) }
	second, err := WriteChunkArchiveSnapshot(dir, secondChunks)
	if err != nil { t.Fatal(err) }
	if first == second { t.Fatal("distinct payloads reused generation") }
	gensDir := filepath.Join(dir, "archive-generations")
	if err := os.Chtimes(filepath.Join(gensDir, first), time.Unix(1,0), time.Unix(1,0)); err != nil { t.Fatal(err) }
	if err := os.Chtimes(filepath.Join(gensDir, second), time.Unix(2,0), time.Unix(2,0)); err != nil { t.Fatal(err) }
	removed, err := PruneChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	if len(removed) != 1 || removed[0] != first { t.Fatalf("unexpected prune result: %v", removed) }
	if _, err := os.Stat(filepath.Join(gensDir, first)); !os.IsNotExist(err) { t.Fatalf("old generation remains: %v", err) }
	if _, err := os.Stat(filepath.Join(gensDir, second)); err != nil { t.Fatalf("current generation removed: %v", err) }
	if _, _, got, err := LoadChunkArchiveSnapshot(dir); err != nil || got != second { t.Fatalf("current archive broken after prune: %s %v", got, err) }
}


func BenchmarkArchiveReaderOpenVsFullAudit(b *testing.B) {
	data := deterministicBytes(8<<20, 0x7301)
	_, chunks, err := Chunkify(data, 4096)
	if err != nil { b.Fatal(err) }
	dir := b.TempDir()
	if _, err := WriteChunkArchiveSnapshot(dir, chunks); err != nil { b.Fatal(err) }

	b.Run("metadata_reader_open", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			snapshot, err := OpenChunkArchiveSnapshot(dir)
			if err != nil { b.Fatal(err) }
			if err := snapshot.Close(); err != nil { b.Fatal(err) }
		}
	})
	b.Run("full_payload_integrity_audit", func(b *testing.B) {
		b.ReportAllocs()
		b.SetBytes(int64(len(data)))
		for i := 0; i < b.N; i++ {
			if _, _, _, err := LoadChunkArchiveSnapshot(dir); err != nil { b.Fatal(err) }
		}
	})
}

