package storagebench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestV3IndexObjectsFollowV2GenerationGCReachability(t *testing.T) {
	base := t.TempDir()
	firstData := []byte("first generation content unique to its index")
	first, err := BuildArchivePackV2([]Chunk{{ID: chunkID(firstData), Data: firstData}}, nil)
	if err != nil { t.Fatal(err) }
	firstName, err := PublishArchivePackV2GenerationV3(base, "", first)
	if err != nil { t.Fatal(err) }
	firstManifestBytes, err := os.ReadFile(filepath.Join(base, "generations", firstName, "manifest.bin"))
	if err != nil { t.Fatal(err) }
	firstManifest, _, err := DecodeArchiveGenerationV2ManifestV3(firstManifestBytes)
	if err != nil { t.Fatal(err) }
	firstDictionaryPath := archiveIndexV2IDictionaryPath(base, firstManifest.DictionaryHash)
	if _, err := os.Stat(firstDictionaryPath); err != nil { t.Fatal(err) }

	secondData := []byte("second generation content and new pack")
	parent, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	candidates, err := OpenArchivePackV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	predecessor, err := candidates.PredecessorCandidates([]Chunk{{ID: chunkID(firstData), Data: firstData}, {ID: chunkID(secondData), Data: secondData}})
	if err != nil { _ = candidates.Close(); t.Fatal(err) }
	if err := candidates.Close(); err != nil { t.Fatal(err) }
	second, err := BuildArchivePackV2([]Chunk{{ID: chunkID(firstData), Data: firstData}, {ID: chunkID(secondData), Data: secondData}}, predecessor)
	if err != nil { t.Fatal(err) }
	secondName, err := PublishArchivePackV2GenerationV3(base, firstName, second)
	if err != nil { t.Fatal(err) }
	secondManifestBytes, err := os.ReadFile(filepath.Join(base, "generations", secondName, "manifest.bin"))
	if err != nil { t.Fatal(err) }
	secondManifest, _, err := DecodeArchiveGenerationV2ManifestV3(secondManifestBytes)
	if err != nil { t.Fatal(err) }
	if firstManifest.DictionaryHash == secondManifest.DictionaryHash {
		t.Fatal("expected append-only dictionary to change when a new pack is introduced")
	}

	// V2 generation pruning owns the generation lease domain. Once it removes
	// the old generation, V2I object GC can reclaim its now-unreachable objects.
	if _, err := PruneArchivePackV2Generations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(filepath.Join(base, "generations", firstName)); !os.IsNotExist(err) {
		t.Fatalf("old V2 generation remains: %v", err)
	}
	if _, err := PruneArchiveIndexV2IGenerations(base, 1); err != nil { t.Fatal(err) }
	if _, err := os.Stat(firstDictionaryPath); !os.IsNotExist(err) {
		t.Fatalf("unreachable predecessor dictionary remains: %v", err)
	}
	if _, err := os.Stat(archiveIndexV2IDictionaryPath(base, secondManifest.DictionaryHash)); err != nil {
		t.Fatalf("current dictionary was collected: %v", err)
	}
	if _, err := OpenArchiveIndexV2ISnapshot(base); err != nil {
		t.Fatalf("current V3 snapshot lost during GC: %v", err)
	}
	_ = parent
}
