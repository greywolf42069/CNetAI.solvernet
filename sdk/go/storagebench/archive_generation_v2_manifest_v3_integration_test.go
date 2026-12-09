package storagebench

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishArchivePackV2GenerationV3UsesSingleHeadAndAuthoritativeIndex(t *testing.T) {
	base := t.TempDir()
	a := []byte("v3 first chunk")
	b := []byte("v3 second chunk")
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(a), Data: a}, {ID: chunkID(b), Data: b}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2GenerationV3(base, "", archive)
	if err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "ARCHIVE_INDEX_HEAD_V2I")); !os.IsNotExist(err) {
		t.Fatalf("separate V2I HEAD exists: %v", err)
	}
	generationDir := filepath.Join(base, "generations", name)
	if _, err := os.Stat(filepath.Join(generationDir, "pack-refs.bin")); !os.IsNotExist(err) {
		t.Fatalf("v3 generation wrote flat pack-refs.bin: %v", err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join(generationDir, "manifest.bin"))
	if err != nil { t.Fatal(err) }
	manifest, id, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
	if err != nil || hex.EncodeToString(id[:]) != name {
		t.Fatalf("invalid v3 manifest: id=%x err=%v", id, err)
	}
	if manifest.EntryCount != 2 || manifest.Root == (ArchiveIndexV2IPageID{}) {
		t.Fatalf("manifest did not commit authoritative tree: %+v", manifest)
	}
	archiveSnapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer archiveSnapshot.Close()
	got, _, err := archiveSnapshot.ReadChunks([]ChunkID{chunkID(a), chunkID(b)})
	if err != nil || !bytes.Equal(got[chunkID(a)], a) || !bytes.Equal(got[chunkID(b)], b) {
		t.Fatalf("V2 reader failed on v3 generation: %v", err)
	}
	indexSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil { t.Fatal(err) }
	defer indexSnapshot.Close()
	got, _, err = indexSnapshot.ReadChunks([]ChunkID{chunkID(b)})
	if err != nil || !bytes.Equal(got[chunkID(b)], b) {
		t.Fatalf("V2I reader failed on single-HEAD generation: %v", err)
	}
	if err := indexSnapshot.FullAudit(); err != nil { t.Fatalf("v3 full audit: %v", err) }
}

func TestV3GenerationCanFollowLegacyV2AndReuseItsPack(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("legacy v2 chunk to carry forward")
	legacy, err := BuildArchivePackV2([]Chunk{{ID: chunkID(oldData), Data: oldData}}, nil)
	if err != nil { t.Fatal(err) }
	legacyName, err := PublishArchivePackV2Generation(base, "", legacy)
	if err != nil { t.Fatal(err) }

	parent, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	oldPack, err := ReadArchivePackV2File(base, legacy.ID, parent.Locations)
	if err != nil { t.Fatal(err) }
	location := parent.Locations[chunkID(oldData)]
	candidates := map[ChunkID]ArchivePackCandidate{
		chunkID(oldData): {Location: location, Data: append([]byte(nil), oldPack[location.Offset:location.Offset+uint64(location.StoredLength)]...)},
	}
	newData := []byte("new v3 child chunk")
	child, err := BuildArchivePackV2([]Chunk{{ID: chunkID(oldData), Data: oldData}, {ID: chunkID(newData), Data: newData}}, candidates)
	if err != nil { t.Fatal(err) }
	childName, err := PublishArchivePackV2GenerationV3(base, legacyName, child)
	if err != nil { t.Fatal(err) }
	if childName == legacyName { t.Fatal("v3 child did not advance generation") }
	snapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if len(snapshot.Locations) != 2 { t.Fatalf("v3 child has %d locations", len(snapshot.Locations)) }
	if snapshot.Locations[chunkID(oldData)] != location { t.Fatal("legacy pack location changed during v3 migration") }
	if _, err := os.Stat(filepath.Join(base, "generations", legacyName, "pack-refs.bin")); err != nil {
		t.Fatalf("legacy generation lost its flat refs: %v", err)
	}
}

func TestV3GenerationSingleHeadCrashRecovery(t *testing.T) {
	base := t.TempDir()
	data := []byte("single head crash recovery")
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(data), Data: data}}, nil)
	if err != nil { t.Fatal(err) }
	injected := errors.New("injected before atomic HEAD")
	_, err = publishArchivePackV2GenerationV3WithHook(base, "", archive, func(stage string) error {
		if stage == "v2_v3_generation_published" { return injected }
		return nil
	})
	if !errors.Is(err, injected) { t.Fatalf("expected pre-HEAD interruption: %v", err) }
	if _, err := readArchiveGenerationV2Head(base); !os.IsNotExist(err) {
		t.Fatalf("pre-HEAD crash created visible HEAD: %v", err)
	}
	name, err := PublishArchivePackV2GenerationV3(base, "", archive)
	if err != nil { t.Fatalf("retry did not reuse staged generation: %v", err) }
	if _, err := LoadArchiveGenerationV2Snapshot(base); err != nil { t.Fatal(err) }
	if _, err = publishArchivePackV2GenerationV3WithHook(base, "", archive, func(stage string) error {
		if stage == "v2_v3_head_published" { return injected }
		return nil
	}); !errors.Is(err, injected) { t.Fatalf("expected post-HEAD interruption: %v", err) }
	retry, err := PublishArchivePackV2GenerationV3(base, "", archive)
	if err != nil || retry != name { t.Fatalf("post-HEAD retry = %s, %v; want %s", retry, err, name) }
}
