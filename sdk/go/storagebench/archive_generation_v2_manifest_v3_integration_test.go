package storagebench

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"fmt"
	"strings"
	"path/filepath"
	"testing"
)

func TestPublishArchivePackV2GenerationV3UsesSingleHeadAndAuthoritativeIndex(t *testing.T) {
	base := t.TempDir()
	a := []byte("v3 first chunk")
	b := []byte("v3 second chunk")
	archive, err := BuildArchivePackV2([]Chunk{{ID: chunkID(a), Data: a}, {ID: chunkID(b), Data: b}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2Generation(base, "", archive)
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
	legacyName, err := PublishArchivePackV2GenerationLegacy(base, "", legacy)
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
	committedName, err := publishArchivePackV2GenerationV3WithHook(base, "", archive, func(stage string) error {
		if stage == "v2_v3_head_published" { return injected }
		return nil
	})
	if !errors.Is(err, injected) || committedName == "" {
		t.Fatalf("expected injected post-HEAD interruption: name=%s err=%v", committedName, err)
	}
	if _, err := LoadArchiveGenerationV2Snapshot(base); err != nil { t.Fatal(err) }
	retry, err := PublishArchivePackV2GenerationV3(base, "", archive)
	if err != nil || retry != committedName { t.Fatalf("post-HEAD retry = %s, %v; want %s", retry, err, committedName) }
}

func TestV3PublisherReusesUntouchedPrefixPages(t *testing.T) {
	base := t.TempDir()
	chunks := make([]Chunk, 1000)
	for i := range chunks {
		data := []byte(fmt.Sprintf("v3-persistent-page-reuse-%08d", i))
		chunks[i] = Chunk{ID: chunkID(data), Data: data}
	}
	firstArchive, err := BuildArchivePackV2(chunks, nil)
	if err != nil { t.Fatal(err) }
	first, err := PublishArchivePackV2Generation(base, "", firstArchive)
	if err != nil { t.Fatal(err) }
	pageDir := filepath.Join(base, archiveIndexV2IPageDirectory)
	beforeEntries, err := os.ReadDir(pageDir)
	if err != nil { t.Fatal(err) }
	before := make(map[string]bool, len(beforeEntries))
	for _, entry := range beforeEntries { before[entry.Name()] = true }

	newData := []byte("v3-persistent-page-reuse-new-record")
	updatedChunks := append(append([]Chunk(nil), chunks...), Chunk{ID: chunkID(newData), Data: newData})
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	candidates, err := snapshot.PredecessorCandidates(updatedChunks)
	closeErr := snapshot.Close()
	if err != nil { t.Fatal(err) }
	if closeErr != nil { t.Fatal(closeErr) }
	nextArchive, err := BuildArchivePackV2(updatedChunks, candidates)
	if err != nil { t.Fatal(err) }
	second, err := PublishArchivePackV2Generation(base, first, nextArchive)
	if err != nil { t.Fatal(err) }
	afterEntries, err := os.ReadDir(pageDir)
	if err != nil { t.Fatal(err) }
	newPages := 0
	for _, entry := range afterEntries {
		if !before[entry.Name()] && strings.HasSuffix(entry.Name(), ".page") { newPages++ }
	}
	if newPages != 2 {
		t.Fatalf("single-record update wrote %d new index pages, want one changed leaf and one root", newPages)
	}
	generationDir := filepath.Join(base, "generations", second)
	if _, err := os.Stat(filepath.Join(generationDir, "pack-refs.bin")); !os.IsNotExist(err) {
		t.Fatalf("V3 generation wrote flat refs: %v", err)
	}
	latest, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer latest.Close()
	got, _, err := latest.ReadChunks([]ChunkID{chunkID(newData)})
	if err != nil || !bytes.Equal(got[chunkID(newData)], newData) {
		t.Fatalf("newly indexed chunk unreadable after page reuse: %v", err)
	}
}

func publishLegacyV2IForV3GCTest(t *testing.T, base, legacyGeneration string) string {
	t.Helper()
	metadata, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	records, dictionary, err := BuildArchiveIndexV2IRecords(metadata.Locations, ArchiveIndexV2IPackDictionary{})
	if err != nil { t.Fatal(err) }
	tree, err := BuildArchiveIndexV2ITree(records, uint32(len(dictionary.PackIDs)))
	if err != nil { t.Fatal(err) }
	raw, err := hex.DecodeString(legacyGeneration)
	if err != nil || len(raw) != 32 { t.Fatalf("invalid legacy generation name: %v", err) }
	var archiveID [32]byte
	copy(archiveID[:], raw)
	name, err := PublishArchiveIndexV2IGeneration(base, "", archiveID, tree, dictionary)
	if err != nil { t.Fatal(err) }
	return name
}

func TestV3GCRemovesStaleLegacyV2IHeadAndGeneration(t *testing.T) {
	base := t.TempDir()
	data := []byte("legacy payload superseded by V3")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	legacy, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil { t.Fatal(err) }
	legacyV2I := publishLegacyV2IForV3GCTest(t, base, legacy)
	current, err := PublishArchivePackV2Generation(base, legacy, archive)
	if err != nil { t.Fatal(err) }

	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, archiveIndexV2IHeadName)); !os.IsNotExist(err) {
		t.Fatalf("stale legacy V2I HEAD survived V3 authority: %v", err)
	}
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustV2IGenerationID(t, legacyV2I))); !os.IsNotExist(err) {
		t.Fatalf("unleased legacy V2I generation survived V3 GC: %v", err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "generations", legacy)); !os.IsNotExist(err) {
		t.Fatalf("obsolete legacy V2 generation survived V3 GC: %v", err)
	}
	snapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil { t.Fatal(err) }
	defer snapshot.Close()
	if snapshot.Generation != current { t.Fatalf("opened generation %s, want %s", snapshot.Generation, current) }
	got, _, err := snapshot.ReadChunks([]ChunkID{chunkID(data)})
	if err != nil || !bytes.Equal(got[chunkID(data)], data) { t.Fatalf("V3 read failed after legacy GC: %v", err) }
}

func TestV3GCDefersLegacyV2IReclamationUntilLeaseCloses(t *testing.T) {
	base := t.TempDir()
	data := []byte("leased legacy payload superseded by V3")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	legacy, err := PublishArchivePackV2GenerationLegacy(base, "", archive)
	if err != nil { t.Fatal(err) }
	legacyV2I := publishLegacyV2IForV3GCTest(t, base, legacy)
	legacySnapshot, err := OpenArchiveIndexV2ISnapshot(base)
	if err != nil { t.Fatal(err) }
	current, err := PublishArchivePackV2Generation(base, legacy, archive)
	if err != nil { _ = legacySnapshot.Close(); t.Fatal(err) }

	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { _ = legacySnapshot.Close(); t.Fatal(err) }
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustV2IGenerationID(t, legacyV2I))); err != nil {
		_ = legacySnapshot.Close()
		t.Fatalf("active legacy V2I snapshot was not retained: %v", err)
	}
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { _ = legacySnapshot.Close(); t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "generations", legacy)); err != nil {
		_ = legacySnapshot.Close()
		t.Fatalf("active legacy V2 snapshot did not pin payload generation: %v", err)
	}
	got, _, err := legacySnapshot.ReadChunks([]ChunkID{chunkID(data)})
	if err != nil || !bytes.Equal(got[chunkID(data)], data) {
		_ = legacySnapshot.Close()
		t.Fatalf("leased legacy read failed after V3 publication: %v", err)
	}
	if err := legacySnapshot.Close(); err != nil { t.Fatal(err) }
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(archiveIndexV2IGenerationPath(base, mustV2IGenerationID(t, legacyV2I))); !os.IsNotExist(err) {
		t.Fatalf("released legacy V2I generation was not reclaimed: %v", err)
	}
	currentSnapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	defer currentSnapshot.Close()
	if currentSnapshot.Generation != current { t.Fatalf("current V3 generation changed: got %s want %s", currentSnapshot.Generation, current) }
}

func mustV2IGenerationID(t *testing.T, name string) [32]byte {
	t.Helper()
	raw, err := hex.DecodeString(name)
	if err != nil || len(raw) != 32 { t.Fatalf("invalid V2I generation name: %v", err) }
	var id [32]byte
	copy(id[:], raw)
	return id
}

func TestV3PublisherSparseMutationReusesPagesAcrossAllKeyBuckets(t *testing.T) {
	base := t.TempDir()
	const baseEntries = 10000
	chunks := make([]Chunk, baseEntries)
	for i := range chunks {
		data := []byte(fmt.Sprintf("v3-scale-base-chunk-%08d", i))
		chunks[i] = Chunk{ID:chunkID(data), Data:data}
	}
	firstArchive, err := BuildArchivePackV2(chunks, nil)
	if err != nil { t.Fatal(err) }
	first, err := PublishArchivePackV2Generation(base, "", firstArchive)
	if err != nil { t.Fatal(err) }

	pageDir := filepath.Join(base, archiveIndexV2IPageDirectory)
	beforeEntries, err := os.ReadDir(pageDir)
	if err != nil { t.Fatal(err) }
	beforePages := 0
	for _, entry := range beforeEntries {
		if strings.HasSuffix(entry.Name(), ".page") { beforePages++ }
	}

	updated := append([]Chunk(nil), chunks...)
	for bucket := 0; bucket < 16; bucket++ {
		for ordinal := 0; ordinal < 2; ordinal++ {
			for nonce := 0; ; nonce++ {
				data := []byte(fmt.Sprintf("v3-scale-insert-%02x-%08d", bucket, nonce))
				id := chunkID(data)
				if int(id[0]>>4) != bucket { continue }
				updated = append(updated, Chunk{ID:id, Data:data})
				break
			}
		}
	}
	snapshot, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	candidates, err := snapshot.PredecessorCandidates(updated)
	closeErr := snapshot.Close()
	if err != nil { t.Fatal(err) }
	if closeErr != nil { t.Fatal(closeErr) }
	nextArchive, err := BuildArchivePackV2(updated, candidates)
	if err != nil { t.Fatal(err) }
	if _, err := PublishArchivePackV2Generation(base, first, nextArchive); err != nil { t.Fatal(err) }

	afterEntries, err := os.ReadDir(pageDir)
	if err != nil { t.Fatal(err) }
	newPages := 0
	for _, entry := range afterEntries {
		if strings.HasSuffix(entry.Name(), ".page") && !containsArchiveV2IPage(beforeEntries, entry.Name()) {
			newPages++
		}
	}
	reusedPages := beforePages - (newPages - (afterPageCount(afterEntries)-beforePages))
	_ = reusedPages
	if newPages >= beforePages {
		t.Fatalf("sparse 0.32%% insertions across all 16 key buckets reused no meaningful pages: before=%d new=%d", beforePages, newPages)
	}
}

func containsArchiveV2IPage(entries []os.DirEntry, name string) bool {
	for _, entry := range entries { if entry.Name() == name { return true } }
	return false
}

func afterPageCount(entries []os.DirEntry) int {
	count := 0
	for _, entry := range entries { if strings.HasSuffix(entry.Name(), ".page") { count++ } }
	return count
}
