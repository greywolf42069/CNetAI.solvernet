package storagebench

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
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
	link := filepath.Join(pageDir, fmtPageID(id)+".page")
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

func TestArchiveIndexV2IPageStoreCompressesSparsePagesDeterministically(t *testing.T) {
	dir := t.TempDir()
	encoded, id, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{
		Level: 0,
		Leaves: []ArchiveIndexV2ILeaf{{ID: ChunkID{0xaa}, StoredLength: 1, PlainLength: 1}},
	})
	if err != nil { t.Fatal(err) }
	first, err := encodeArchiveIndexV2IPageStorage(encoded)
	if err != nil { t.Fatal(err) }
	second, err := encodeArchiveIndexV2IPageStorage(encoded)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(first, second) { t.Fatal("page storage compression is not deterministic") }
	if len(first) >= ArchiveIndexV2IPageSize { t.Fatalf("sparse page was not compressed: %d bytes", len(first)) }
	path, err := WriteArchiveIndexV2IPage(dir, id, encoded)
	if err != nil { t.Fatal(err) }
	info, err := os.Stat(path)
	if err != nil { t.Fatal(err) }
	if info.Size() != int64(len(first)) { t.Fatalf("stored size=%d, encoded storage=%d", info.Size(), len(first)) }
	got, _, err := ReadArchiveIndexV2IPage(dir, id)
	if err != nil || !bytes.Equal(got, encoded) { t.Fatalf("compressed page round trip failed: %v", err) }

	// Raw 4 KiB files from pre-compression V2I stores remain readable.
	legacyDir := t.TempDir()
	legacyPageDir := filepath.Join(legacyDir, archiveIndexV2IPageDirectory)
	if err := os.MkdirAll(legacyPageDir, 0o700); err != nil { t.Fatal(err) }
	legacyPath := filepath.Join(legacyPageDir, fmtPageID(id)+".page")
	if err := os.WriteFile(legacyPath, encoded, 0o600); err != nil { t.Fatal(err) }
	legacyGot, _, err := ReadArchiveIndexV2IPage(legacyDir, id)
	if err != nil || !bytes.Equal(legacyGot, encoded) { t.Fatalf("legacy raw page rejected: %v", err) }
}

func TestArchiveIndexV2IPageStoreRejectsCorruptCompressedPage(t *testing.T) {
	dir := t.TempDir()
	encoded, id, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{
		Level: 0,
		Leaves: []ArchiveIndexV2ILeaf{{ID: ChunkID{0xbb}, StoredLength: 1, PlainLength: 1}},
	})
	if err != nil { t.Fatal(err) }
	path, err := WriteArchiveIndexV2IPage(dir, id, encoded)
	if err != nil { t.Fatal(err) }
	stored, err := os.ReadFile(path)
	if err != nil { t.Fatal(err) }
	if len(stored) >= ArchiveIndexV2IPageSize { t.Fatal("test page unexpectedly stored raw") }
	stored[len(stored)/2] ^= 0x80
	if err := os.WriteFile(path, stored, 0o600); err != nil { t.Fatal(err) }
	if _, _, err := ReadArchiveIndexV2IPage(dir, id); err == nil {
		t.Fatal("corrupt compressed page accepted")
	}
}

func TestArchiveIndexV2IPageStorageSkipsMarginalCompression(t *testing.T) {
	leaves := make([]ArchiveIndexV2ILeaf, ArchiveIndexV2ILeafCapacity)
	for i := range leaves {
		id := sha256.Sum256([]byte(fmtPageID(ArchiveIndexV2IPageID{byte(i), byte(i >> 8)})))
		length := uint32(id[12])<<24 | uint32(id[13])<<16 | uint32(id[14])<<8 | uint32(id[15])
		if length == 0 { length = 1 }
		leaves[i] = ArchiveIndexV2ILeaf{
			ID: ChunkID(id), PackIndex: uint32(id[8])<<24 | uint32(id[9])<<16 | uint32(id[10])<<8 | uint32(id[11]),
			StoredLength: length, PlainLength: length,
		}
	}
	sort.Slice(leaves, func(i, j int) bool { return bytes.Compare(leaves[i].ID[:], leaves[j].ID[:]) < 0 })
	for i := range leaves {
		id := sha256.Sum256(leaves[i].ID[:])
		leaves[i].Offset = uint64(i)<<40 | uint64(id[0])<<24 | uint64(id[1])<<16 | uint64(id[2])<<8 | uint64(id[3])
	}
	raw, _, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level:0, Leaves:leaves})
	if err != nil { t.Fatal(err) }
	stored, err := encodeArchiveIndexV2IPageStorage(raw)
	if err != nil { t.Fatal(err) }
	if len(stored) != len(raw) {
		t.Fatalf("nearly-full random page compressed for marginal savings: raw=%d stored=%d", len(raw), len(stored))
	}
}
