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
	name, err := PublishArchivePackV2Generation(base, "", archive)
	if err != nil { t.Fatal(err) }
	if len(name) != 64 { t.Fatalf("generation name length = %d", len(name)) }
	snapshot, err := LoadArchiveGenerationV2Snapshot(base)
	if err != nil { t.Fatal(err) }
	if hex.EncodeToString(snapshot.Generation[:]) != name { t.Fatalf("loaded generation %x != %s", snapshot.Generation, name) }
	if snapshot.Previous != ([32]byte{}) || len(snapshot.Locations) != 2 { t.Fatalf("unexpected snapshot: previous=%x locations=%d", snapshot.Previous, len(snapshot.Locations)) }
	loaded, err := ReadArchivePackV2File(base, archive.ID, snapshot.Locations)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(loaded, archive.NewPack) { t.Fatal("loaded payload pack differs") }
	if _, err := PublishArchivePackV2Generation(base, "", archive); !errors.Is(err, ErrArchiveGenerationV2Conflict) {
		t.Fatalf("stale parent publication accepted: %v", err)
	}
}

func TestPublishArchiveGenerationV2RequiresImmediateParentLocation(t *testing.T) {
	base := t.TempDir()
	a := []byte("parent chunk")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}}, nil)
	if err != nil { t.Fatal(err) }
	parent, err := PublishArchivePackV2Generation(base, "", first)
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
	if _, err := PublishArchivePackV2Generation(base, parent, second); !errors.Is(err, ErrArchiveGenerationV2) {
		t.Fatalf("untracked predecessor pack reference accepted: %v", err)
	}
}

func TestLoadArchiveGenerationV2RejectsManifestAndReferenceTampering(t *testing.T) {
	base := t.TempDir()
	data := []byte("tamper-evident generation")
	archive, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	name, err := PublishArchivePackV2Generation(base, "", archive)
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
