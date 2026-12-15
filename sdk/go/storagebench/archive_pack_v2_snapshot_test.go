package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

func TestArchivePackV2SnapshotReadsSelectedChunksAndFullAudits(t *testing.T) {
	base := t.TempDir()
	a := []byte("snapshot chunk A")
	b := []byte("snapshot chunk B")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	if _, err := PublishArchivePackV2Generation(base, "", archive); err != nil { t.Fatal(err) }
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	got, bytesRead, err := snapshot.ReadChunks([]ChunkID{chunkID(b), chunkID(a), chunkID(a)})
	if err != nil { t.Fatal(err) }
	if bytesRead != uint64(len(a)+len(b)) { t.Fatalf("read %d bytes", bytesRead) }
	if !bytes.Equal(got[chunkID(a)], a) || !bytes.Equal(got[chunkID(b)], b) { t.Fatal("snapshot returned incorrect chunk bytes") }
	if err := snapshot.FullAudit(); err != nil { t.Fatalf("full pack audit: %v", err) }
	if _, _, err := snapshot.ReadChunks([]ChunkID{chunkID([]byte("missing"))}); !errors.Is(err, ErrChunkMissing) {
		t.Fatalf("missing chunk did not fail closed: %v", err)
	}
}

func TestArchivePackV2SnapshotProvidesVerifiedPredecessorCandidates(t *testing.T) {
	base := t.TempDir()
	a := []byte("candidate reuse A")
	b := []byte("candidate reuse B")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}}, nil)
	if err != nil { t.Fatal(err) }
	if _, err := PublishArchivePackV2Generation(base, "", first); err != nil { t.Fatal(err) }
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	candidates, err := snapshot.PredecessorCandidates([]Chunk{
		{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b},
	})
	if err != nil { t.Fatal(err) }
	if len(candidates) != 1 || !bytes.Equal(candidates[chunkID(a)].Data, a) {
		t.Fatalf("unexpected verified predecessor candidates: %+v", candidates)
	}
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, candidates)
	if err != nil { t.Fatal(err) }
	if second.ReusedChunkCount != 1 || second.NewChunkCount != 1 { t.Fatalf("reuse not applied: %+v", second) }
}

func TestArchivePackV2SnapshotPinsOldGenerationAcrossPublication(t *testing.T) {
	base := t.TempDir()
	a := []byte("leased old snapshot chunk A")
	b := []byte("leased old snapshot chunk B")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	firstName, err := PublishArchivePackV2Generation(base, "", first)
	if err != nil { t.Fatal(err) }
	old, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer old.Close()
	oldPack, err := ReadArchivePackV2File(base, first.ID, first.Locations)
	if err != nil { t.Fatal(err) }
	predecessor := map[ChunkID]ArchivePackCandidate{
		chunkID(a):{Location:first.Locations[chunkID(a)], Data:a},
		chunkID(b):{Location:first.Locations[chunkID(b)], Data:b},
	}
	c := []byte("new generation chunk")
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(c), Data:c}}, predecessor)
	if err != nil { t.Fatal(err) }
	if _, err := PublishArchivePackV2Generation(base, firstName, second); err != nil { t.Fatal(err) }
	got, _, err := old.ReadChunks([]ChunkID{chunkID(b), chunkID(a)})
	if err != nil { t.Fatalf("old leased snapshot lost access after publish: %v", err) }
	if !bytes.Equal(got[chunkID(a)], a) || !bytes.Equal(got[chunkID(b)], b) { t.Fatal("old snapshot contents changed") }
	if err := old.FullAudit(); err != nil { t.Fatalf("old snapshot full audit after publish: %v", err) }
	_ = oldPack
}

func TestArchivePackV2SnapshotSupportsEmptyGeneration(t *testing.T) {
	base := t.TempDir()
	empty := ArchivePackV2{Locations:map[ChunkID]ArchivePackLocation{}}
	if _, err := PublishArchivePackV2Generation(base, "", empty); err != nil { t.Fatal(err) }
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	if snapshot.LocationCount() != 0 { t.Fatalf("empty generation has %d locations", snapshot.LocationCount()) }
	if err := snapshot.FullAudit(); err != nil { t.Fatal(err) }
}
