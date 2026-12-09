package storagebench

import (
	"bytes"
	"errors"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveIndexV2IPageStoreRoundTripAndIdempotence(t *testing.T) {
	dir := t.TempDir()
	tree, err := BuildArchiveIndexV2ITree(makeV2IRecords(ArchiveIndexV2ILeafCapacity+2), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := PersistArchiveIndexV2ITree(dir, tree, 1); err != nil {
		t.Fatal(err)
	}
	for id, want := range tree.Pages {
		gotBytes, gotPage, err := ReadArchiveIndexV2IPage(dir, id)
		if err != nil {
			t.Fatalf("read page %x: %v", id, err)
		}
		if !bytes.Equal(gotBytes, want) {
			t.Fatalf("page %x bytes changed", id)
		}
		if _, decodedID, err := EncodeArchiveIndexV2IPage(gotPage); err != nil || decodedID != id {
			t.Fatalf("page %x did not round trip: %v", id, err)
		}
	}
	// Re-publication must be byte-identical and leave the same immutable files.
	if err := PersistArchiveIndexV2ITree(dir, tree, 1); err != nil {
		t.Fatalf("idempotent persistence failed: %v", err)
	}
}

func TestArchiveIndexV2IPageStoreRejectsWrongIdentityAndCorruption(t *testing.T) {
	dir := t.TempDir()
	encoded, id, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{
		Level: 0,
		Leaves: []ArchiveIndexV2ILeaf{{ID: ChunkID{1}, StoredLength: 1, PlainLength: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteArchiveIndexV2IPage(dir, ArchiveIndexV2IPageID{99}, encoded); !errors.Is(err, ErrArchiveIndexV2IPageStore) {
		t.Fatalf("wrong content ID accepted: %v", err)
	}
	path, err := WriteArchiveIndexV2IPage(dir, id, encoded)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := append([]byte(nil), encoded...)
	corrupt[100] ^= 1
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadArchiveIndexV2IPage(dir, id); err == nil {
		t.Fatal("corrupt persisted page accepted")
	}
	if _, err := WriteArchiveIndexV2IPage(dir, id, encoded); err == nil {
		t.Fatal("tampered content-addressed destination was overwritten")
	}
}

func TestArchiveIndexV2IPageStoreRejectsSymlinkDestination(t *testing.T) {
	dir := t.TempDir()
	encoded, id, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{
		Level: 0,
		Leaves: []ArchiveIndexV2ILeaf{{ID: ChunkID{2}, StoredLength: 1, PlainLength: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	pageDir := filepath.Join(dir, archiveIndexV2IPageDirectory)
	if err := os.Mkdir(pageDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "outside")
	if err := os.WriteFile(target, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(pageDir, filepath.Base(filepath.Join(pageDir, "x")))
	link = filepath.Join(pageDir, fmtPageID(id)+".page")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteArchiveIndexV2IPage(dir, id, encoded); err == nil {
		t.Fatal("symlink destination accepted")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "untouched" {
		t.Fatal("symlink target was modified")
	}
}

func fmtPageID(id ArchiveIndexV2IPageID) string {
	return hex.EncodeToString(id[:])
}
