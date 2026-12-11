package storagebench

import (
	"bytes"
	"testing"
	"os"
	"path/filepath"
)

func TestPublishArchivePackV2WithV2IIndex(t *testing.T) {
	base := t.TempDir()
	firstData := []byte("combined V2 and V2I first generation")
	firstArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(firstData), Data: firstData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	firstV2, firstV2I, err := PublishArchivePackV2WithIndex(base, "", "", firstArchive)
	if err != nil {
		t.Fatal(err)
	}
	firstSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	firstRead, _, err := firstSnapshot.ReadChunks([]ChunkID{chunkID(firstData)})
	if err != nil || !bytes.Equal(firstRead[chunkID(firstData)], firstData) {
		_ = firstSnapshot.Close()
		t.Fatalf("first combined generation read failed: %v", err)
	}
	if err := firstSnapshot.Close(); err != nil {
		t.Fatal(err)
	}

	secondData := []byte("combined V2 and V2I second generation")
	secondArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(secondData), Data: secondData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	secondV2, secondV2I, err := PublishArchivePackV2WithIndex(base, firstV2, firstV2I, secondArchive)
	if err != nil {
		t.Fatal(err)
	}
	if secondV2 == firstV2 || secondV2I == firstV2I {
		t.Fatal("combined publication did not advance both generations")
	}
	secondSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer secondSnapshot.Close()
	secondRead, _, err := secondSnapshot.ReadChunks([]ChunkID{chunkID(secondData)})
	if err != nil || !bytes.Equal(secondRead[chunkID(secondData)], secondData) {
		t.Fatalf("second combined generation read failed: %v", err)
	}
}

func TestPublishArchivePackV2WithV2IIndexUsesSingleV3Head(t *testing.T) {
	base := t.TempDir()
	data := []byte("combined V2 v3 single-head generation")
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(data), Data: data}}, nil)
	if err != nil { t.Fatal(err) }
	v2Name, v2iCompatName, err := PublishArchivePackV2WithIndex(base, "", "obsolete-parent-token", archive)
	if err != nil { t.Fatal(err) }
	if v2Name == "" || v2Name != v2iCompatName {
		t.Fatalf("compatibility identities differ despite single manifest: %q / %q", v2Name, v2iCompatName)
	}
	if _, err := os.Stat(filepath.Join(base, "ARCHIVE_INDEX_HEAD_V2I")); !os.IsNotExist(err) {
		t.Fatalf("new publication created a second HEAD: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "generations", v2Name, "pack-refs.bin")); !os.IsNotExist(err) {
		t.Fatalf("new publication wrote flat pack refs: %v", err)
	}
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(data)})
	if err != nil || !bytes.Equal(got[chunkID(data)], data) {
		t.Fatalf("single-HEAD V3 read failed: %v", err)
	}
}
