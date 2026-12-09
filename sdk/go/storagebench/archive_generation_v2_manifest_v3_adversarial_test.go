package storagebench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func publishV3TestGeneration(t *testing.T, base, parent string, payload string) string {
	t.Helper()
	data := []byte(payload)
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(data), Data: data}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2GenerationV3(base, parent, archive)
	if err != nil { t.Fatal(err) }
	return name
}

func TestV3SnapshotLeasePinsPreviousGenerationAndIndexObjects(t *testing.T) {
	base := t.TempDir()
	firstData := []byte("lease-pinned first generation")
	firstArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(firstData), Data: firstData}}, nil)
	if err != nil { t.Fatal(err) }
	first, err := PublishArchivePackV2GenerationV3(base, "", firstArchive)
	if err != nil { t.Fatal(err) }
	firstSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil { t.Fatal(err) }
	defer firstSnapshot.Close()

	secondData := []byte("second generation after lease acquisition")
	secondArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(secondData), Data: secondData}}, nil)
	if err != nil { t.Fatal(err) }
	second, err := PublishArchivePackV2GenerationV3(base, first, secondArchive)
	if err != nil { t.Fatal(err) }
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "generations", first)); err != nil {
		t.Fatalf("active snapshot did not pin predecessor generation: %v", err)
	}
	got, _, err := firstSnapshot.ReadChunks([]ChunkID{chunkID(firstData)})
	if err != nil || string(got[chunkID(firstData)]) != string(firstData) {
		t.Fatalf("leased predecessor snapshot stopped reading: %v", err)
	}
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { t.Fatal(err) }
	firstManifestBytes, err := os.ReadFile(filepath.Join(base, "generations", first, "manifest.bin"))
	if err != nil { t.Fatal(err) }
	firstManifest, _, err := DecodeArchiveGenerationV2ManifestV3(firstManifestBytes)
	if err != nil { t.Fatal(err) }
	if _, err := os.Stat(archiveIndexV2IDictionaryPath(base, firstManifest.DictionaryHash)); err != nil {
		t.Fatalf("active V2 lease did not pin predecessor dictionary: %v", err)
	}
	if err := firstSnapshot.Close(); err != nil { t.Fatal(err) }
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "generations", first)); !os.IsNotExist(err) {
		t.Fatalf("released predecessor generation was not pruned: %v", err)
	}
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(archiveIndexV2IDictionaryPath(base, firstManifest.DictionaryHash)); !os.IsNotExist(err) {
		t.Fatalf("unreachable predecessor dictionary was not reclaimed: %v", err)
	}
	if _, err := LoadArchiveGenerationV2Snapshot(base); err != nil { t.Fatalf("current generation %s lost: %v", second, err) }
}

func TestV3CorruptRetainedRootStopsBothGCPathsBeforePackDeletion(t *testing.T) {
	base := t.TempDir()
	first := publishV3TestGeneration(t, base, "", "corruption test first payload")
	second := publishV3TestGeneration(t, base, first, "corruption test current payload")
	manifestBytes, err := os.ReadFile(filepath.Join(base, "generations", second, "manifest.bin"))
	if err != nil { t.Fatal(err) }
	manifest, _, err := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
	if err != nil { t.Fatal(err) }
	pagePath := filepath.Join(base, archiveIndexV2IPageDirectory, hexEncodePageID(manifest.Root)+".page")
	pageBytes, err := os.ReadFile(pagePath)
	if err != nil { t.Fatal(err) }
	pageBytes[100] ^= 0x40
	if err := os.WriteFile(pagePath, pageBytes, 0o600); err != nil { t.Fatal(err) }

	packsDir := filepath.Join(base, "packs")
	before, err := os.ReadDir(packsDir)
	if err != nil { t.Fatal(err) }
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err == nil {
		t.Fatal("V2I GC accepted a corrupt retained V3 root")
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err == nil {
		t.Fatal("V2 pack GC accepted a corrupt retained V3 root")
	}
	after, err := os.ReadDir(packsDir)
	if err != nil { t.Fatal(err) }
	if len(after) != len(before) {
		t.Fatalf("GC changed pack inventory after retained-root corruption: before=%d after=%d", len(before), len(after))
	}
	_ = errors.Is
}
