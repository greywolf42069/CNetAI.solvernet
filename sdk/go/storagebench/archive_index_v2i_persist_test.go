package storagebench

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func publishTestV2I(t *testing.T, base, archiveGeneration string, locations map[ChunkID]ArchivePackLocation, previous ArchiveIndexV2IPackDictionary, expectedParent string) (string, ArchiveIndexV2IPackDictionary, ArchiveIndexV2ITree) {
	t.Helper()
	raw, err := hex.DecodeString(archiveGeneration)
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid archive generation %q: %v", archiveGeneration, err)
	}
	var archiveID [32]byte
	copy(archiveID[:], raw)
	records, dictionary, err := BuildArchiveIndexV2IRecords(locations, previous)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil {
		t.Fatal(err)
	}
	name, err := PublishArchiveIndexV2IGeneration(base, expectedParent, archiveID, tree, dictionary)
	if err != nil {
		t.Fatal(err)
	}
	return name, dictionary, tree
}

func TestPublishAndOpenArchiveIndexV2ISnapshot(t *testing.T) {
	base := t.TempDir()
	a := []byte("V2I snapshot payload A")
	b := []byte("V2I snapshot payload B")
	chunks := []Chunk{{ID: chunkID(a), Data: a}, {ID: chunkID(b), Data: b}}
	archive, err := BuildArchivePackV2(chunks, nil)
	if err != nil {
		t.Fatal(err)
	}
	archiveGeneration, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil {
		t.Fatal(err)
	}
	v2Snapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	v2iGeneration, dictionary, tree := publishTestV2I(t, base, archiveGeneration, v2Snapshot.Locations, ArchiveIndexV2IPackDictionary{}, "")
	if len(v2iGeneration) != 64 || tree.EntryCount != 2 || len(dictionary.PackIDs) != 1 {
		t.Fatalf("unexpected V2I generation: %s tree=%+v dictionary=%+v", v2iGeneration, tree, dictionary)
	}

	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	if snapshot.Generation != v2iGeneration || snapshot.LocationCount() != 2 {
		t.Fatalf("unexpected opened snapshot: generation=%s count=%d", snapshot.Generation, snapshot.LocationCount())
	}
	leaf, err := snapshot.Lookup(chunkID(a))
	if err != nil || leaf.PackIndex != 0 || leaf.PlainLength != uint32(len(a)) {
		t.Fatalf("V2I lookup mismatch: %+v %v", leaf, err)
	}
	got, bytesRead, err := snapshot.ReadChunks([]ChunkID{chunkID(a), chunkID(b), chunkID(a)})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[chunkID(a)], a) || !bytes.Equal(got[chunkID(b)], b) || bytesRead != uint64(len(a)+len(b)) {
		t.Fatalf("V2I read mismatch: bytes=%d", bytesRead)
	}
	if err := snapshot.FullAudit(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := snapshot.ReadChunks([]ChunkID{ChunkID{99}}); !errors.Is(err, ErrArchiveIndexV2IMissing) {
		t.Fatalf("missing key error=%v", err)
	}
}

func TestArchiveIndexV2ISnapshotRejectsV2HeadMismatchAndPreservesOldLease(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("old V2I generation data")
	oldArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(oldData), Data: oldData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	oldV2, err := PublishArchivePackV2GenerationLegacy(base, "", oldArchive)
	if err != nil {
		t.Fatal(err)
	}
	oldMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	oldV2I, oldDictionary, _ := publishTestV2I(t, base, oldV2, oldMetadata.Locations, ArchiveIndexV2IPackDictionary{}, "")
	oldSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}

	newData := []byte("new V2I generation data")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newV2, err := PublishArchivePackV2GenerationLegacy(base, oldV2, newArchive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenArchiveIndexV2ISnapshot(base); !errors.Is(err, ErrArchiveIndexV2IConflict) {
		_ = oldSnapshot.Close()
		t.Fatalf("stale V2I HEAD opened against new V2 HEAD: %v", err)
	}
	newMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	newV2I, nextDictionary, _ := publishTestV2I(t, base, newV2, newMetadata.Locations, oldDictionary, oldV2I)
	if len(nextDictionary.PackIDs) != 2 || nextDictionary.PackIDs[0] != oldDictionary.PackIDs[0] {
		_ = oldSnapshot.Close()
		t.Fatalf("dictionary lineage changed: %+v", nextDictionary.PackIDs)
	}
	oldBytes, _, err := oldSnapshot.ReadChunks([]ChunkID{chunkID(oldData)})
	if err != nil || !bytes.Equal(oldBytes[chunkID(oldData)], oldData) {
		_ = oldSnapshot.Close()
		t.Fatalf("old leased V2I snapshot lost its data after publication: %v", err)
	}
	newSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	newBytes, _, err := newSnapshot.ReadChunks([]ChunkID{chunkID(newData)})
	if err != nil || !bytes.Equal(newBytes[chunkID(newData)], newData) {
		_ = newSnapshot.Close()
		_ = oldSnapshot.Close()
		t.Fatalf("new V2I snapshot read failed: %v", err)
	}
	if newSnapshot.Generation != newV2I {
		_ = newSnapshot.Close()
		_ = oldSnapshot.Close()
		t.Fatal("new V2I generation mismatch")
	}
	if err := newSnapshot.Close(); err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	if err := oldSnapshot.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestArchiveIndexV2ISnapshotRejectsTamperedPage(t *testing.T) {
	base := t.TempDir()
	data := []byte("tamper V2I page")
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(data), Data: data}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v2Name, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	_, dictionary, tree := publishTestV2I(t, base, v2Name, metadata.Locations, ArchiveIndexV2IPackDictionary{}, "")
	for id := range tree.Pages {
		path := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(id[:])+".page")
		page, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		page[100] ^= 1
		if err := os.WriteFile(path, page, 0o600); err != nil {
			t.Fatal(err)
		}
		break
	}
	if _, err := OpenArchiveIndexV2ISnapshot(base); err == nil {
		t.Fatal("tampered V2I page accepted")
	}
	if _, err := PublishArchiveIndexV2IGeneration(base, "", mustDecodeV2IGeneration(t, v2Name), tree, dictionary); err == nil {
		t.Fatal("idempotent V2I publication accepted a corrupted committed root")
	}
}

func TestArchiveIndexV2IPublicationCrashRecovery(t *testing.T) {
	stages := []string{
		"v2i_pages_persisted",
		"v2i_dictionary_persisted",
		"v2i_generation_published",
		"v2i_head_temp_synced",
		"v2i_head_published",
	}
	for _, crashStage := range stages {
		t.Run(crashStage, func(t *testing.T) {
			base := t.TempDir()
			data := []byte("V2I publication crash recovery " + crashStage)
			archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(data), Data: data}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			archiveName, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
			if err != nil {
				t.Fatal(err)
			}
			metadata, err := LoadArchiveGenerationV2Snapshot(base)
			if err != nil {
				t.Fatal(err)
			}
			records, dictionary, err := BuildArchiveIndexV2IRecords(metadata.Locations, ArchiveIndexV2IPackDictionary{})
			if err != nil {
				t.Fatal(err)
			}
			tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
			if err != nil {
				t.Fatal(err)
			}
			raw, err := hex.DecodeString(archiveName)
			if err != nil || len(raw) != 32 {
				t.Fatalf("invalid V2 generation name: %v", err)
			}
			var archiveID [32]byte
			copy(archiveID[:], raw)
			injected := errors.New("injected V2I publication interruption")
			name, err := publishArchiveIndexV2IGenerationWithHook(base, "", archiveID, tree, dictionary, func(stage string) error {
				if stage == crashStage {
					return injected
				}
				return nil
			})
			if !errors.Is(err, injected) {
				t.Fatalf("expected injected interruption at %s, got name=%s err=%v", crashStage, name, err)
			}
			if crashStage == "v2i_head_published" {
				if name == "" {
					t.Fatal("post-HEAD interruption did not report committed generation")
				}
				snapshot, err := OpenArchiveIndexV2ISnapshot(base)
				if err != nil {
					t.Fatalf("post-HEAD state is not readable: %v", err)
				}
				_ = snapshot.Close()
			} else {
				if _, err := readArchiveIndexV2IHead(base); !os.IsNotExist(err) {
					t.Fatalf("pre-HEAD interruption changed visible V2I HEAD: %v", err)
				}
			}
			recovered, err := PublishArchiveIndexV2IGeneration(base, "", archiveID, tree, dictionary)
			if err != nil {
				t.Fatalf("retry did not recover exact generation: %v", err)
			}
			if crashStage == "v2i_head_published" && recovered != name {
				t.Fatalf("post-HEAD retry changed generation: %s != %s", recovered, name)
			}
			snapshot, err := OpenArchiveIndexV2ISnapshot(base)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(data)})
			if err != nil || !bytes.Equal(got[chunkID(data)], data) {
				_ = snapshot.Close()
				t.Fatalf("recovered snapshot read failed: %v", err)
			}
			if err := snapshot.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
