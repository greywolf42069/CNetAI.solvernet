package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveGenerationV2HeadAndManifestRoundTrip(t *testing.T) {
	var previous, refsHash [32]byte
	previous[0] = 1
	refsHash[0] = 2
	manifest, generation, err := EncodeArchiveGenerationV2Manifest(ArchiveGenerationV2Manifest{
		Previous:previous, ReferencesHash:refsHash, ReferencesSize:48,
	})
	if err != nil { t.Fatal(err) }
	decoded, decodedGeneration, err := DecodeArchiveGenerationV2Manifest(manifest)
	if err != nil { t.Fatal(err) }
	if decoded != (ArchiveGenerationV2Manifest{Previous:previous, ReferencesHash:refsHash, ReferencesSize:48}) || decodedGeneration != generation {
		t.Fatalf("manifest round trip mismatch: %+v %x", decoded, decodedGeneration)
	}
	head, err := EncodeArchiveGenerationV2Head(ArchiveGenerationV2Head{
		Generation:generation, ManifestHash:sha256Bytes(manifest),
	})
	if err != nil { t.Fatal(err) }
	got, err := DecodeArchiveGenerationV2Head(head)
	if err != nil { t.Fatal(err) }
	if got.Generation != generation || got.ManifestHash != sha256Bytes(manifest) { t.Fatal("head round trip mismatch") }
	head[len(head)-1] ^= 1
	if _, err := DecodeArchiveGenerationV2Head(head); !errors.Is(err, ErrArchiveGenerationV2) { t.Fatalf("corrupt head accepted: %v", err) }
}

func TestPublishAndLoadArchiveGenerationV2(t *testing.T) {
	base := t.TempDir()
	a := []byte("generation v2 payload A")
	b := []byte("generation v2 payload B")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil { t.Fatal(err) }
	if len(name) != 64 { t.Fatalf("generation name length = %d", len(name)) }
	snapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if hex.EncodeToString(snapshot.Generation[:]) != name { t.Fatalf("loaded generation %x != %s", snapshot.Generation, name) }
	if snapshot.Previous != ([32]byte{}) || len(snapshot.Locations) != 2 { t.Fatalf("unexpected snapshot: previous=%x locations=%d", snapshot.Previous, len(snapshot.Locations)) }
	loaded, err := ReadArchivePackV2File(base, archive.ID, snapshot.Locations)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(loaded, archive.NewPack) { t.Fatal("loaded payload pack differs") }
	// A descendant generation may retain only one record from this two-record
	// pack. The pack-local sidecar, not the descendant reference subset, proves
	// the original immutable pack commitment.
	predecessor := make(map[ChunkID]ArchivePackCandidate)
	for id, location := range snapshot.Locations {
		start, end := location.Offset, location.Offset+uint64(location.StoredLength)
		predecessor[id] = ArchivePackCandidate{Location:location, Data:append([]byte(nil), loaded[start:end]...)}
	}
	newData := []byte("third generation payload")
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(newData), Data:newData}}, predecessor)
	if err != nil { t.Fatal(err) }
	secondName, err := PublishArchivePackV2GenerationLegacy(base, name, second)
	if err != nil { t.Fatalf("publish subset descendant: %v", err) }
	secondSnapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if hex.EncodeToString(secondSnapshot.Generation[:]) != secondName || len(secondSnapshot.Locations) != 2 {
		t.Fatalf("unexpected descendant generation %s with %d locations", secondName, len(secondSnapshot.Locations))
	}
	if _, err := ReadArchivePackV2File(base, archive.ID, secondSnapshot.Locations); err != nil {
		t.Fatalf("read inherited pack through subset descendant: %v", err)
	}
	if _, err := PublishArchivePackV2GenerationLegacy(base, "", archive); !errors.Is(err, ErrArchiveGenerationV2Conflict) {
		t.Fatalf("stale parent publication accepted: %v", err)
	}
}

func TestPublishArchiveGenerationV2RequiresImmediateParentLocation(t *testing.T) {
	base := t.TempDir()
	a := []byte("parent chunk")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}}, nil)
	if err != nil { t.Fatal(err) }
	parent, err := PublishArchivePackV2GenerationLegacy(base, "", first)
	if err != nil { t.Fatal(err) }
	b := []byte("new chunk")
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	// Inject a reference to a valid pack from an unrelated archive lineage.
	outside := []byte("unrelated lineage chunk")
	other, err := BuildArchivePackV2([]Chunk{{ID:chunkID(outside), Data:outside}}, nil)
	if err != nil { t.Fatal(err) }
	if _, err := WriteArchivePackV2File(base, other.ID, other.NewPack, other.Locations); err != nil { t.Fatal(err) }
	second.Locations[chunkID(outside)] = other.Locations[chunkID(outside)]
	if _, err := PublishArchivePackV2GenerationLegacy(base, parent, second); !errors.Is(err, ErrArchiveGenerationV2) {
		t.Fatalf("untracked predecessor pack reference accepted: %v", err)
	}
}

func TestArchiveGenerationV2PublicationCrashRecovery(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("old committed generation")
	oldArchive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(oldData), Data:oldData}}, nil)
	if err != nil { t.Fatal(err) }
	parent, err := PublishArchivePackV2GenerationLegacy(base, "", oldArchive)
	if err != nil { t.Fatal(err) }
	newData := []byte("new candidate generation")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(newData), Data:newData}}, nil)
	if err != nil { t.Fatal(err) }
	crash := errors.New("injected stop after generation directory publication")
	_, err = publishArchivePackV2GenerationWithHook(base, parent, newArchive, func(stage string) error {
		if stage == "v2_generation_published" { return crash }
		return nil
	})
	if !errors.Is(err, crash) { t.Fatalf("expected injected stop, got %v", err) }
	afterCrash, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if hex.EncodeToString(afterCrash.Generation[:]) != parent { t.Fatal("pre-HEAD crash changed visible HEAD") }
	// Retrying the exact generation must reuse the already-published immutable
	// directory and finish HEAD publication rather than failing on EEXIST.
	recovered, err := PublishArchivePackV2GenerationLegacy(base, parent, newArchive)
	if err != nil { t.Fatalf("resume publication: %v", err) }
	if recovered == parent { t.Fatal("recovery did not advance generation") }
	afterRecovery, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if hex.EncodeToString(afterRecovery.Generation[:]) != recovered { t.Fatal("recovery did not publish new HEAD") }
}

func TestArchiveGenerationV2PostHeadHookReportsCommittedState(t *testing.T) {
	base := t.TempDir()
	data := []byte("post HEAD hook payload")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	injected := errors.New("stop after head rename")
	committedName, err := publishArchivePackV2GenerationWithHook(base, "", archive, func(stage string) error {
		if stage == "v2_head_published" { return injected }
		return nil
	})
	if !errors.Is(err, injected) { t.Fatalf("expected injected post-commit error, got %v", err) }
	if committedName == "" { t.Fatal("post-commit hook did not return committed generation name") }
	if _, err := LoadArchiveGenerationV2Snapshot(base); err != nil {
		t.Fatalf("HEAD hook fired after commit but generation is unreadable: %v", err)
	}
	recoveredName, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil { t.Fatalf("post-HEAD retry was not idempotent: %v", err) }
	if recoveredName != committedName { t.Fatalf("retry changed committed generation: %s != %s", recoveredName, committedName) }
}

func TestLoadArchiveGenerationV2RejectsManifestAndReferenceTampering(t *testing.T) {
	base := t.TempDir()
	data := []byte("tamper-evident generation")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil { t.Fatal(err) }
	dir := filepath.Join(base, "generations", name)
	manifestPath := filepath.Join(dir, "manifest.bin")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil { t.Fatal(err) }
	manifest[10] ^= 1
	if err := os.WriteFile(manifestPath, manifest, 0o600); err != nil { t.Fatal(err) }
	if _, err := LoadArchiveGenerationV2Snapshot(base); !errors.Is(err, ErrArchiveGenerationV2) {
		t.Fatalf("tampered manifest accepted: %v", err)
	}
}

func sha256Bytes(data []byte) [32]byte { return sha256.Sum256(data) }

func TestArchiveGenerationV2PackStageInterruptionIsGCRecoverable(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("committed predecessor")
	oldArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(oldData), Data: oldData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := PublishArchivePackV2GenerationLegacy(base, "", oldArchive)
	if err != nil {
		t.Fatal(err)
	}
	newData := []byte("uncommitted pack staging candidate")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("stop after V2 pack publication")
	_, err = publishArchivePackV2GenerationWithHook(base, parent, newArchive, func(stage string) error {
		if stage == "v2_pack_published" {
			return injected
		}
		return nil
	})
	if !errors.Is(err, injected) {
		t.Fatalf("expected pack-stage interruption, got %v", err)
	}
	afterCrash, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(afterCrash.Generation[:]) != parent {
		t.Fatal("pack-stage interruption changed visible V2 HEAD")
	}
	newPackPath := filepath.Join(base, "packs", hex.EncodeToString(newArchive.ID[:])+".dat")
	if _, err := os.Stat(newPackPath); err != nil {
		t.Fatalf("expected uncommitted staged pack to exist before GC: %v", err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(newPackPath); !os.IsNotExist(err) {
		t.Fatalf("V2 GC did not reclaim uncommitted orphan pack: %v", err)
	}
	recovered, err := PublishArchivePackV2GenerationLegacy(base, parent, newArchive)
	if err != nil {
		t.Fatalf("retry after orphan-pack collection failed: %v", err)
	}
	if recovered == parent {
		t.Fatal("retry did not publish the new V2 generation")
	}
	if _, err := os.Stat(newPackPath); err != nil {
		t.Fatalf("retry did not recreate the immutable pack: %v", err)
	}
}
