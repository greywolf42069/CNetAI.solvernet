package storagebench

import (
	"bytes"
	"errors"
	"testing"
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

func TestPublishArchivePackV2WithV2IIndexRecoversBothHEADBoundaries(t *testing.T) {
	base := t.TempDir()
	firstData := []byte("combined crash recovery base")
	firstArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(firstData), Data: firstData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v2Parent, v2iParent, err := PublishArchivePackV2WithIndex(base, "", "", firstArchive)
	if err != nil {
		t.Fatal(err)
	}

	secondData := []byte("combined crash after V2 HEAD")
	secondArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(secondData), Data: secondData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("injected interruption between V2 and V2I HEADs")
	v2Name, v2iName, err := publishArchivePackV2WithIndexHooks(base, v2Parent, v2iParent, secondArchive, func(stage string) error {
		if stage == "v2_head_published" {
			return injected
		}
		return nil
	}, nil)
	if !errors.Is(err, injected) || v2Name == "" || v2iName != "" {
		t.Fatalf("expected committed V2 / uncommitted V2I state, names=%s/%s err=%v", v2Name, v2iName, err)
	}
	if _, err := OpenArchiveIndexV2ISnapshot(base); !errors.Is(err, ErrArchiveIndexV2IConflict) {
		t.Fatalf("V2I snapshot did not fail closed across HEAD mismatch: %v", err)
	}
	recoveredV2, recoveredV2I, err := PublishArchivePackV2WithIndex(base, v2Parent, v2iParent, secondArchive)
	if err != nil {
		t.Fatalf("combined retry did not recover V2I publication: %v", err)
	}
	if recoveredV2 != v2Name || recoveredV2I == "" {
		t.Fatalf("unexpected recovered generations: %s/%s", recoveredV2, recoveredV2I)
	}

	thirdData := []byte("combined crash after V2I HEAD")
	thirdArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(thirdData), Data: thirdData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	thirdV2, thirdV2I, err := publishArchivePackV2WithIndexHooks(base, recoveredV2, recoveredV2I, thirdArchive, nil, func(stage string) error {
		if stage == "v2i_head_published" {
			return injected
		}
		return nil
	})
	if !errors.Is(err, injected) || thirdV2 == "" || thirdV2I == "" {
		t.Fatalf("expected both generations committed before injected error: %s/%s err=%v", thirdV2, thirdV2I, err)
	}
	retryV2, retryV2I, err := PublishArchivePackV2WithIndex(base, recoveredV2, recoveredV2I, thirdArchive)
	if err != nil {
		t.Fatalf("retry after V2I HEAD commit failed: %v", err)
	}
	if retryV2 != thirdV2 || retryV2I != thirdV2I {
		t.Fatalf("post-commit retry changed generations: %s/%s != %s/%s", retryV2, retryV2I, thirdV2, thirdV2I)
	}
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(thirdData)})
	if err != nil || !bytes.Equal(got[chunkID(thirdData)], thirdData) {
		t.Fatalf("recovered combined snapshot read failed: %v", err)
	}
}
