package storagebench

import (
	"bytes"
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
	removed, err := PruneLeasedChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	for _, name := range removed { if name == oldGeneration { t.Fatal("GC removed a generation pinned by an active reader") } }
	if _, err := os.Stat(filepath.Join(dir, "archive-generations", oldGeneration)); err != nil { t.Fatalf("leased generation disappeared: %v", err) }
	if err := snapshot.Close(); err != nil { t.Fatal(err) }
	removed, err = PruneLeasedChunkArchiveGenerations(dir, 1)
	if err != nil { t.Fatal(err) }
	found := false
	for _, name := range removed { if name == oldGeneration { found = true } }
	if !found { t.Fatalf("released generation was not collected: %v", removed) }
	if _, err := os.Stat(filepath.Join(dir, "archive-generations", newGeneration)); err != nil { t.Fatalf("current generation removed: %v", err) }
	if _, _, _, err := snapshot.ReadChunks(ids); err == nil { t.Fatal("read succeeded after snapshot Close") }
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
