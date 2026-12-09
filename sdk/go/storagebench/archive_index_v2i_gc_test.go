package storagebench

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestPruneArchiveIndexV2IGenerationsRespectsLeasesAndReclaimsPages(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("V2I GC old generation payload")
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
	oldV2I, oldDictionary, oldTree := publishTestV2I(t, base, oldV2, oldMetadata.Locations, ArchiveIndexV2IPackDictionary{}, "")
	oldSnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	oldManifestPath := filepath.Join(archiveIndexV2IGenerationPath(base, mustDecodeV2IGeneration(t, oldV2I)), "manifest.bin")
	oldManifest, err := os.ReadFile(oldManifestPath)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	oldDecoded, _, err := DecodeArchiveIndexV2IGenerationManifest(oldManifest)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	oldDictionaryPath := archiveIndexV2IDictionaryPath(base, oldDecoded.DictionaryHash)
	oldPagePaths := make([]string, 0, len(oldTree.Pages))
	for id := range oldTree.Pages {
		oldPagePaths = append(oldPagePaths, filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(id[:])+".page"))
	}

	newData := []byte("V2I GC new generation payload")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	newV2, err := PublishArchivePackV2GenerationLegacy(base, oldV2, newArchive)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	newMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	newV2I, _, newTree := publishTestV2I(t, base, newV2, newMetadata.Locations, oldDictionary, oldV2I)
	if newV2I == oldV2I || len(newTree.Pages) == 0 {
		_ = oldSnapshot.Close()
		t.Fatal("second V2I generation was not published")
	}

	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil {
		_ = oldSnapshot.Close()
		t.Fatal(err)
	}
	if _, err := os.Stat(oldManifestPath); err != nil {
		_ = oldSnapshot.Close()
		t.Fatalf("active lease did not retain old generation: %v", err)
	}
	oldBytes, _, err := oldSnapshot.ReadChunks([]ChunkID{chunkID(oldData)})
	if err != nil || !bytes.Equal(oldBytes[chunkID(oldData)], oldData) {
		_ = oldSnapshot.Close()
		t.Fatalf("old leased snapshot lost data during GC: %v", err)
	}
	if err := oldSnapshot.Close(); err != nil {
		t.Fatal(err)
	}
	removed, err := PruneArchiveIndexV2IGenerations(base, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldManifestPath); !os.IsNotExist(err) {
		t.Fatalf("old generation was not reclaimed: %v", err)
	}
	if _, err := os.Stat(oldDictionaryPath); !os.IsNotExist(err) {
		t.Fatalf("unreachable old dictionary was not reclaimed: %v", err)
	}
	for _, path := range oldPagePaths {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unreachable old page was not reclaimed: %s err=%v", path, err)
		}
	}
	if len(removed) == 0 {
		t.Fatal("GC reported no reclaimed objects")
	}
	current, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatalf("current V2I generation became unreadable after GC: %v", err)
	}
	defer current.Close()
	got, _, err := current.ReadChunks([]ChunkID{chunkID(newData)})
	if err != nil || !bytes.Equal(got[chunkID(newData)], newData) {
		t.Fatalf("current generation read failed after GC: %v", err)
	}
}

func TestPruneArchiveIndexV2IGenerationsPreservesSharedPages(t *testing.T) {
	base := t.TempDir()
	data := []byte("identical V2I tree across archive generations")
	chunks := []Chunk{{ID: chunkID(data), Data: data}}
	first, err := BuildArchivePackV2(chunks, nil)
	if err != nil {
		t.Fatal(err)
	}
	firstV2, err := PublishArchivePackV2GenerationLegacy(base, "", first)
	if err != nil {
		t.Fatal(err)
	}
	firstMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	firstV2I, dictionary, firstTree := publishTestV2I(t, base, firstV2, firstMetadata.Locations, ArchiveIndexV2IPackDictionary{}, "")

	archiveSnapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	candidates, err := archiveSnapshot.PredecessorCandidates(chunks)
	_ = archiveSnapshot.Close()
	if err != nil {
		t.Fatal(err)
	}
	second, err := BuildArchivePackV2(chunks, candidates)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != (ArchivePackID{}) || len(second.NewPack) != 0 {
		t.Fatal("identical second generation unexpectedly wrote a new pack")
	}
	secondV2, err := PublishArchivePackV2GenerationLegacy(base, firstV2, second)
	if err != nil {
		t.Fatal(err)
	}
	secondMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	secondV2I, _, secondTree := publishTestV2I(t, base, secondV2, secondMetadata.Locations, dictionary, firstV2I)
	if firstTree.Root != secondTree.Root || firstTree.Root == (ArchiveIndexV2IPageID{}) {
		t.Fatal("identical logical index did not reuse the root page")
	}
	rootPath := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(firstTree.Root[:])+".page")
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(rootPath); err != nil {
		t.Fatalf("page shared by retained root was deleted: %v", err)
	}
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustDecodeV2IGeneration(t, secondV2I))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustDecodeV2IGeneration(t, firstV2I))); !os.IsNotExist(err) {
		t.Fatalf("old generation was not removed: %v", err)
	}
}

func TestPruneArchiveIndexV2IGenerationsFailsClosedBeforeDeletingOnCorruption(t *testing.T) {
	base := t.TempDir()
	data := []byte("V2I GC fail closed")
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
	oldV2I, _, _ := publishTestV2I(t, base, v2Name, metadata.Locations, ArchiveIndexV2IPackDictionary{}, "")
	orphanTree, err := BuildArchiveIndexV2ITree([]ArchiveIndexV2ILeaf{{
		ID: ChunkID{250}, PackIndex: 0, Offset: 0, StoredLength: 1, PlainLength: 1,
	}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	for id, page := range orphanTree.Pages {
		if _, err := WriteArchiveIndexV2IPage(base, id, page); err != nil {
			t.Fatal(err)
		}
	}
	head, err := readArchiveIndexV2IHead(base)
	if err != nil {
		t.Fatal(err)
	}
	currentManifest, err := readArchiveV2RegularFile(filepath.Join(archiveIndexV2IGenerationPath(base, head.Generation), "manifest.bin"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, _, err := DecodeArchiveIndexV2IGenerationManifest(currentManifest)
	if err != nil {
		t.Fatal(err)
	}
	rootPath := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(manifest.Root[:])+".page")
	rootBytes, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	rootBytes[100] ^= 1
	if err := os.WriteFile(rootPath, rootBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	orphanID := orphanTree.Root
	orphanPath := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(orphanID[:])+".page")
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err == nil {
		t.Fatal("GC accepted corrupted retained root")
	}
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustDecodeV2IGeneration(t, oldV2I))); err != nil {
		t.Fatalf("GC deleted generation before completing validation: %v", err)
	}
	if _, err := os.Stat(orphanPath); err != nil {
		t.Fatalf("GC deleted orphan page before completing validation: %v", err)
	}
}

func mustDecodeV2IGeneration(t *testing.T, name string) [32]byte {
	t.Helper()
	raw, err := hex.DecodeString(name)
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid V2I generation name %q: %v", name, err)
	}
	var id [32]byte
	copy(id[:], raw)
	return id
}


func TestPruneArchivePackV2GenerationsRespectsV2IRootsUntilV2IGC(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("V2I coordinated GC old payload")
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

	newData := []byte("V2I coordinated GC new payload")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newV2, err := PublishArchivePackV2GenerationLegacy(base, oldV2, newArchive)
	if err != nil {
		t.Fatal(err)
	}
	newMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = publishTestV2I(t, base, newV2, newMetadata.Locations, oldDictionary, oldV2I)
	oldV2Dir := filepath.Join(base, "generations", oldV2)
	oldPackPath := filepath.Join(base, "packs", hex.EncodeToString(oldArchive.ID[:])+".dat")

	if _, err := PruneArchivePackV2Generations(base, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldV2Dir); err != nil {
		t.Fatalf("V2 GC removed an archive generation still named by V2I: %v", err)
	}
	if _, err := os.Stat(oldPackPath); err != nil {
		t.Fatalf("V2 GC removed a pack still reachable from V2I: %v", err)
	}

	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldV2Dir); !os.IsNotExist(err) {
		t.Fatalf("V2 GC did not reclaim generation after V2I root removal: %v", err)
	}
	if _, err := os.Stat(oldPackPath); !os.IsNotExist(err) {
		t.Fatalf("V2 GC did not reclaim pack after V2I root removal: %v", err)
	}
	current, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	got, _, err := current.ReadChunks([]ChunkID{chunkID(newData)})
	if err != nil || !bytes.Equal(got[chunkID(newData)], newData) {
		t.Fatalf("current V2I data unavailable after coordinated GC: %v", err)
	}
}

func TestPruneArchivePackV2GenerationsFailsClosedOnCorruptV2IRoot(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("V2I referenced predecessor")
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

	newData := []byte("V2I current generation")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newV2, err := PublishArchivePackV2GenerationLegacy(base, oldV2, newArchive)
	if err != nil {
		t.Fatal(err)
	}
	newMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	_, _, tree := publishTestV2I(t, base, newV2, newMetadata.Locations, oldDictionary, oldV2I)
	var root ArchiveIndexV2IPageID
	for id := range tree.Pages {
		root = id
		break
	}
	rootPath := filepath.Join(base, archiveIndexV2IPageDirectory, hex.EncodeToString(root[:])+".page")
	page, err := os.ReadFile(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	page[100] ^= 1
	if err := os.WriteFile(rootPath, page, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err == nil {
		t.Fatal("V2 GC accepted corrupted V2I retained root")
	}
	if _, err := os.Stat(filepath.Join(base, "generations", oldV2)); err != nil {
		t.Fatalf("V2 GC deleted predecessor before validating V2I roots: %v", err)
	}
}

func TestPruneArchivePackV2GenerationsFailsClosedOnCorruptV2IHead(t *testing.T) {
	base := t.TempDir()
	oldData := []byte("V2I head validation predecessor")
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
	newData := []byte("V2I head validation current")
	newArchive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(newData), Data: newData}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newV2, err := PublishArchivePackV2GenerationLegacy(base, oldV2, newArchive)
	if err != nil {
		t.Fatal(err)
	}
	newMetadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = publishTestV2I(t, base, newV2, newMetadata.Locations, oldDictionary, oldV2I)
	headPath := filepath.Join(base, archiveIndexV2IHeadName)
	head, err := os.ReadFile(headPath)
	if err != nil {
		t.Fatal(err)
	}
	head[len(head)-1] ^= 1
	if err := os.WriteFile(headPath, head, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err == nil {
		t.Fatal("V2 GC accepted a corrupt V2I HEAD")
	}
	if _, err := os.Stat(filepath.Join(base, "generations", oldV2)); err != nil {
		t.Fatalf("V2 GC deleted predecessor before validating V2I HEAD: %v", err)
	}
}
