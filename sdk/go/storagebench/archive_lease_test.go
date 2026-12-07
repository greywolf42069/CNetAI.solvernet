package storagebench

import (
	"bytes"
	"errors"
	"fmt"
	"sync"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLeasedSnapshotPinsGenerationAcrossHeadSwitchAndPrune(t *testing.T) {
	dir := t.TempDir()
	oldData := deterministicBytes(4096, 0x5101)
	manifest, oldChunks, err := Chunkify(oldData, 512)
	if err != nil { t.Fatal(err) }
	oldGeneration, err := WriteChunkArchiveSnapshot(dir, oldChunks)
	if err != nil { t.Fatal(err) }
	if err := os.Chtimes(filepath.Join(dir, "archive-generations", oldGeneration), time.Unix(1,0), time.Unix(1,0)); err != nil { t.Fatal(err) }
	snapshot, err := OpenChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if snapshot.Generation != oldGeneration { t.Fatalf("opened %s, want %s", snapshot.Generation, oldGeneration) }
	newData := deterministicBytes(4096, 0x5102)
	_, newChunks, err := Chunkify(newData, 512)
	if err != nil { t.Fatal(err) }
	newGeneration, err := WriteChunkArchiveSnapshot(dir, newChunks)
	if err != nil { t.Fatal(err) }
	if newGeneration == oldGeneration { t.Fatal("different payloads reused generation") }

	ids := manifest.Chunks[1:3]
	got, _, bytesRead, err := snapshot.ReadChunks(ids)
	if err != nil { t.Fatal(err) }
	if bytesRead != 1024 { t.Fatalf("read %d bytes, want 1024", bytesRead) }
	for i, id := range ids {
		want := oldData[(i+1)*512:(i+2)*512]
		if !bytes.Equal(got[id], want) { t.Fatalf("leased read returned wrong bytes for %x", id) }
	}
	removed, err := PruneChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	for _, name := range removed { if name == oldGeneration { t.Fatal("GC removed a generation pinned by an active reader") } }
	if _, err := os.Stat(filepath.Join(dir, "archive-generations", oldGeneration)); err != nil { t.Fatalf("leased generation disappeared: %v", err) }
	if err := snapshot.Close(); err != nil { t.Fatal(err) }
	removed, err = PruneChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	found := false
	for _, name := range removed { if name == oldGeneration { found = true } }
	if !found { t.Fatalf("released generation was not collected: %v", removed) }
	if _, err := os.Stat(filepath.Join(dir, "archive-generations", newGeneration)); err != nil { t.Fatalf("current generation removed: %v", err) }
	if _, _, _, err := snapshot.ReadChunks(ids); err == nil { t.Fatal("read succeeded after snapshot Close") }
}



func TestLeasedSnapshotDefersPayloadIntegrityToSelectedChunks(t *testing.T) {
	dir := t.TempDir()
	data := deterministicBytes(2048, 0x7201)
	_, chunks, err := Chunkify(data, 512)
	if err != nil { t.Fatal(err) }
	if _, err := WriteChunkArchiveSnapshot(dir, chunks); err != nil { t.Fatal(err) }

	index, payloadPath, _, err := LoadChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if len(index.Entries) < 2 { t.Fatal("fixture requires at least two chunks") }
	corrupt := index.Entries[0]
	file, err := os.OpenFile(payloadPath, os.O_RDWR, 0)
	if err != nil { t.Fatal(err) }
	original := []byte{0}
	if _, err := file.ReadAt(original, int64(corrupt.Offset)); err != nil { _ = file.Close(); t.Fatal(err) }
	original[0] ^= 0xff
	if _, err := file.WriteAt(original, int64(corrupt.Offset)); err != nil { _ = file.Close(); t.Fatal(err) }
	if err := file.Close(); err != nil { t.Fatal(err) }

	snapshot, err := OpenChunkArchiveSnapshot(dir)
	if err != nil { t.Fatalf("metadata-only open scanned/rejected unrelated payload corruption: %v", err) }
	defer snapshot.Close()

	intact := index.Entries[1].ID
	if _, _, _, err := snapshot.ReadChunks([]ChunkID{intact}); err != nil {
		t.Fatalf("intact selected chunk rejected: %v", err)
	}
	if _, _, _, err := snapshot.ReadChunks([]ChunkID{corrupt.ID}); !errors.Is(err, ErrChunkHashMismatch) {
		t.Fatalf("corrupt selected chunk was not rejected by content ID: %v", err)
	}
	if _, _, _, err := LoadChunkArchiveSnapshot(dir); !errors.Is(err, ErrChunkArchiveGeneration) {
		t.Fatalf("full archive audit failed to detect payload corruption: %v", err)
	}
}

func TestChunkArchiveConcurrentReadersPublisherAndPruner(t *testing.T) {
	dir := t.TempDir()
	initial := deterministicBytes(4096, 0x7100)
	_, chunks, err := Chunkify(initial, 256)
	if err != nil { t.Fatal(err) }
	if _, err := WriteChunkArchiveSnapshot(dir, chunks); err != nil { t.Fatal(err) }

	const readers = 6
	const publications = 12
	start := make(chan struct{})
	stop := make(chan struct{})
	errs := make(chan error, readers*32+publications*2)
	var wg sync.WaitGroup

	for reader := 0; reader < readers; reader++ {
		wg.Add(1)
		go func(seed int) {
			defer wg.Done()
			<-start
			for {
				select {
				case <-stop:
					return
				default:
				}
				snapshot, err := OpenChunkArchiveSnapshot(dir)
				if err != nil {
					errs <- fmt.Errorf("open snapshot: %w", err)
					return
				}
				if len(snapshot.Index.Entries) == 0 {
					_ = snapshot.Close()
					errs <- errors.New("published snapshot has no chunks")
					return
				}
				id := snapshot.Index.Entries[(seed+int(snapshot.Index.Entries[0].Offset))%len(snapshot.Index.Entries)].ID
				got, _, _, err := snapshot.ReadChunks([]ChunkID{id})
				if err == nil && chunkID(got[id]) != id {
					err = errors.New("leased reader returned bytes with wrong content ID")
				}
				closeErr := snapshot.Close()
				if err == nil { err = closeErr }
				if err != nil {
					errs <- fmt.Errorf("leased read: %w", err)
					return
				}
			}
		}(reader)
	}

	close(start)
	for generation := 1; generation <= publications; generation++ {
		data := deterministicBytes(4096, uint32(0x7100+generation))
		_, nextChunks, err := Chunkify(data, 256)
		if err != nil { t.Fatal(err) }
		if _, err := WriteChunkArchiveSnapshot(dir, nextChunks); err != nil {
			t.Fatalf("publish generation %d: %v", generation, err)
		}
		if _, err := PruneLeasedChunkArchiveGenerations(dir, 1); err != nil {
			t.Fatalf("prune after generation %d: %v", generation, err)
		}
	}
	close(stop)
	wg.Wait()
	close(errs)
	for err := range errs { t.Error(err) }

	if _, _, _, err := LoadChunkArchiveSnapshot(dir); err != nil {
		t.Fatalf("final HEAD does not resolve to a valid generation: %v", err)
	}
	if removed, err := PruneLeasedChunkArchiveGenerations(dir, 1); err != nil {
		t.Fatalf("final prune: %v", err)
	} else if len(removed) == 0 {
		// No requirement that a generation remains to collect; the important
		// invariant is that the active HEAD remains readable after concurrent GC.
		if _, _, _, err := LoadChunkArchiveSnapshot(dir); err != nil { t.Fatalf("HEAD lost after final prune: %v", err) }
	}
}

func TestArchiveLeaseChild(t *testing.T) {
	dir := os.Getenv("SOLVERNET_ARCHIVE_LEASE_DIR")
	if dir == "" { return }
	snapshot, err := OpenChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	if err := os.WriteFile(filepath.Join(dir, "lease-child.ready"), []byte(snapshot.Generation), 0o600); err != nil { t.Fatal(err) }
	for {
		if _, err := os.Stat(filepath.Join(dir, "lease-child.release")); err == nil { return }
		time.Sleep(10 * time.Millisecond)
	}
}

func TestChunkArchiveLeaseReleasedAfterProcessDeath(t *testing.T) {
	dir := t.TempDir()
	firstData := deterministicBytes(2048, 0x6101)
	_, firstChunks, err := Chunkify(firstData, 256)
	if err != nil { t.Fatal(err) }
	first, err := WriteChunkArchiveSnapshot(dir, firstChunks)
	if err != nil { t.Fatal(err) }
	if err := os.Chtimes(filepath.Join(dir, "archive-generations", first), time.Unix(1,0), time.Unix(1,0)); err != nil { t.Fatal(err) }
	cmd := exec.Command(os.Args[0], "-test.run=^TestArchiveLeaseChild$")
	cmd.Env = append(os.Environ(), "SOLVERNET_ARCHIVE_LEASE_DIR="+dir)
	if err := cmd.Start(); err != nil { t.Fatal(err) }
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	ready := filepath.Join(dir, "lease-child.ready")
	deadline := time.Now().Add(5*time.Second)
	for {
		if _, err := os.Stat(ready); err == nil { break }
		if time.Now().After(deadline) { _ = cmd.Process.Kill(); _ = cmd.Wait(); t.Fatal("child did not acquire generation lease") }
		time.Sleep(10*time.Millisecond)
	}
	secondData := deterministicBytes(2048, 0x6102)
	_, secondChunks, err := Chunkify(secondData, 256)
	if err != nil { t.Fatal(err) }
	if _, err := WriteChunkArchiveSnapshot(dir, secondChunks); err != nil { t.Fatal(err) }
	removed, err := PruneLeasedChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	for _, name := range removed { if name == first { t.Fatal("cross-process active lease was ignored") } }
	if err := cmd.Process.Kill(); err != nil { t.Fatal(err) }
	_ = cmd.Wait()
	removed, err = PruneLeasedChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	found := false
	for _, name := range removed { if name == first { found = true } }
	if !found { t.Fatalf("kernel did not release child lease after process death: %v", removed) }
}
