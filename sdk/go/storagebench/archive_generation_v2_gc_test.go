package storagebench

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestPruneArchivePackV2GenerationsRetainsLeasedPacksThenCollects(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("old generation only payload")
	oldArchive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(oldData), Data:oldData}}, nil)
	if err != nil { t.Fatal(err) }
	oldName, err := PublishArchivePackV2Generation(base, "", oldArchive)
	if err != nil { t.Fatal(err) }
	oldSnapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	oldPackPath := filepath.Join(base, "packs", hex.EncodeToString(oldArchive.ID[:])+".dat")
	if _, err := os.Stat(oldPackPath); err != nil { t.Fatal(err) }

	newData := []byte("new current generation payload")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(newData), Data:newData}}, nil)
	if err != nil { t.Fatal(err) }
	newName, err := PublishArchivePackV2Generation(base, oldName, newArchive)
	if err != nil { t.Fatal(err) }
	removed, err := PruneArchivePackV2Generations(base, 1)
	if err != nil { t.Fatal(err) }
	if _, err := os.Stat(oldPackPath); err != nil { t.Fatalf("GC removed a pack pinned by an old snapshot: %v (removed=%v)", err, removed) }
	oldRead, _, err := oldSnapshot.ReadChunks([]ChunkID{chunkID(oldData)})
	if err != nil || string(oldRead[chunkID(oldData)]) != string(oldData) {
		t.Fatalf("leased old snapshot lost read after GC: %v", err)
	}
	if err := oldSnapshot.Close(); err != nil { t.Fatal(err) }
	removed, err = PruneArchivePackV2Generations(base, 1)
	if err != nil { t.Fatal(err) }
	if _, err := os.Stat(oldPackPath); !os.IsNotExist(err) {
		t.Fatalf("unreachable old pack still exists (removed=%v, stat=%v)", removed, err)
	}
	if _, err := os.Stat(oldPackPath+".refs"); !os.IsNotExist(err) {
		t.Fatalf("unreachable old pack sidecar still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "generations", oldName)); !os.IsNotExist(err) {
		t.Fatalf("unretained old generation still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "generations", newName)); err != nil {
		t.Fatalf("current generation was collected: %v", err)
	}
	current, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer current.Close()
	if _, _, err := current.ReadChunks([]ChunkID{chunkID(newData)}); err != nil {
		t.Fatalf("current generation unreadable after GC: %v", err)
	}
}

func TestPruneArchivePackV2GenerationsPreservesPacksSharedByRetainedGeneration(t *testing.T) {
	base := t.TempDir()
	a := []byte("shared pack retained chunk")
	b := []byte("shared pack now unreferenced chunk")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	firstName, err := PublishArchivePackV2Generation(base, "", first)
	if err != nil { t.Fatal(err) }
	predecessor := map[ChunkID]ArchivePackCandidate{
		chunkID(a):{Location:first.Locations[chunkID(a)], Data:a},
		chunkID(b):{Location:first.Locations[chunkID(b)], Data:b},
	}
	c := []byte("new chunk")
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(c), Data:c}}, predecessor)
	if err != nil { t.Fatal(err) }
	if _, err := PublishArchivePackV2Generation(base, firstName, second); err != nil { t.Fatal(err) }
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	oldPackPath := filepath.Join(base, "packs", hex.EncodeToString(first.ID[:])+".dat")
	if _, err := os.Stat(oldPackPath); err != nil { t.Fatalf("shared inherited pack was incorrectly collected: %v", err) }
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(a), chunkID(c)})
	if err != nil { t.Fatal(err) }
	if string(got[chunkID(a)]) != string(a) || string(got[chunkID(c)]) != string(c) { t.Fatal("retained generation returned incorrect data") }
}
