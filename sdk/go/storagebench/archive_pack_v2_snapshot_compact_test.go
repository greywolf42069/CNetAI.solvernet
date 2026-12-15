package storagebench

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestArchivePackV2SnapshotReadDefersGCInventoryValidation(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("sidecar read-path predecessor")
	oldArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(oldData), Data: oldData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldGeneration, err := PublishArchivePackV2Generation(base, "", oldArchive)
	if err != nil {
		t.Fatal(err)
	}
	newData := []byte("sidecar read-path current payload")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := PublishArchivePackV2Generation(base, oldGeneration, newArchive); err != nil {
		t.Fatal(err)
	}
	sidecarPath := filepath.Join(base, "packs", hex.EncodeToString(newArchive.ID[:])+".dat.refs")
	sidecar, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatal(err)
	}
	sidecar[len(sidecar)-1] ^= 1
	if err := os.WriteFile(sidecarPath, sidecar, 0o600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil {
		t.Fatalf("read snapshot unnecessarily depended on GC sidecar: %v", err)
	}
	got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(newData)})
	if err != nil || !bytes.Equal(got[chunkID(newData)], newData) {
		_ = snapshot.Close()
		t.Fatalf("content-ID checked read failed with corrupt GC sidecar: %v", err)
	}
	if err := snapshot.FullAudit(); err == nil {
		_ = snapshot.Close()
		t.Fatal("full audit accepted corrupt pack-local GC inventory")
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := PruneArchivePackV2Generations(base, 1); err == nil {
		t.Fatal("V2 GC accepted corrupt retained pack inventory")
	}
	if _, err := os.Stat(filepath.Join(base, "generations", oldGeneration)); err != nil {
		t.Fatalf("V2 GC deleted predecessor before validating retained inventory: %v", err)
	}
}
