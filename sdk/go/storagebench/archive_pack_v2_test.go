package storagebench

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"encoding/hex"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildArchivePackV2ReusesVerifiedPredecessorChunks(t *testing.T) {
	oldA := []byte("unchanged historical chunk A")
	oldB := []byte("unchanged historical chunk B")
	newC := []byte("newly introduced chunk C")
	previous, err := BuildArchivePackV2([]Chunk{{ID:chunkID(oldA), Data:oldA}, {ID:chunkID(oldB), Data:oldB}}, nil)
	if err != nil { t.Fatal(err) }
	predecessor := make(map[ChunkID]ArchivePackCandidate, len(previous.Locations))
	for id, location := range previous.Locations {
		var data []byte
		if location.Offset+uint64(location.StoredLength) > uint64(len(previous.NewPack)) { t.Fatalf("invalid previous location: %+v", location) }
		data = append([]byte(nil), previous.NewPack[location.Offset:location.Offset+uint64(location.StoredLength)]...)
		predecessor[id] = ArchivePackCandidate{Location:location, Data:data}
	}
	current, err := BuildArchivePackV2([]Chunk{{ID:chunkID(oldB), Data:oldB}, {ID:chunkID(newC), Data:newC}, {ID:chunkID(oldA), Data:oldA}}, predecessor)
	if err != nil { t.Fatal(err) }
	if current.NewChunkCount != 1 || current.ReusedChunkCount != 2 { t.Fatalf("unexpected reuse counts: new=%d reused=%d", current.NewChunkCount, current.ReusedChunkCount) }
	if !bytes.Equal(current.NewPack, newC) { t.Fatalf("new pack contains reused payload or wrong bytes: %q", current.NewPack) }
	if current.ID == (ArchivePackID{}) { t.Fatal("new pack has zero ID") }
	if err := VerifyArchivePackV2(current.ID, current.NewPack, current.Locations); err != nil { t.Fatalf("verify newly built pack: %v", err) }
	corruptPack := append([]byte(nil), current.NewPack...)
	corruptPack[0] ^= 0x01
	if err := VerifyArchivePackV2(current.ID, corruptPack, current.Locations); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("corrupt pack accepted: %v", err) }
	for _, oldID := range []ChunkID{chunkID(oldA), chunkID(oldB)} {
		if current.Locations[oldID] != previous.Locations[oldID] { t.Fatalf("reused location changed for %x", oldID) }
	}
	newLocation := current.Locations[chunkID(newC)]
	if newLocation.PackID != current.ID || newLocation.Offset != 0 || newLocation.StoredLength != uint32(len(newC)) { t.Fatalf("bad new location: %+v", newLocation) }
}

func TestArchivePackV2FilePublicationAndReadVerification(t *testing.T) {
	base := t.TempDir()
	a := []byte("durable pack chunk A")
	b := []byte("durable pack chunk B")
	pack, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	path, err := WriteArchivePackV2File(base, pack.ID, pack.NewPack, pack.Locations)
	if err != nil { t.Fatal(err) }
	if _, err := os.Stat(path); err != nil { t.Fatalf("published pack missing: %v", err) }
	loaded, err := ReadArchivePackV2File(base, pack.ID, pack.Locations)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(loaded, pack.NewPack) { t.Fatal("loaded pack bytes differ") }
	// Re-publishing identical content is idempotent and does not change identity.
	again, err := WriteArchivePackV2File(base, pack.ID, pack.NewPack, pack.Locations)
	if err != nil { t.Fatal(err) }
	if again != path { t.Fatalf("idempotent publication path %q != %q", again, path) }
	// Pack paths are content-derived; tampering is detected on read.
	if err := os.WriteFile(path, []byte("tampered"), 0o600); err != nil { t.Fatal(err) }
	if _, err := ReadArchivePackV2File(base, pack.ID, pack.Locations); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("tampered pack accepted: %v", err) }
	if err := os.Remove(path); err != nil { t.Fatal(err) }
	target := filepath.Join(base, "target")
	if err := os.WriteFile(target, pack.NewPack, 0o600); err != nil { t.Fatal(err) }
	if err := os.Symlink(target, path); err != nil { t.Fatal(err) }
	if _, err := ReadArchivePackV2File(base, pack.ID, pack.Locations); err == nil { t.Fatal("symlinked pack read was accepted") }
}

func TestArchivePackV2SidecarVerifiesSubsetReferencesAcrossGenerations(t *testing.T) {
	base := t.TempDir()
	a := []byte("first pack retained chunk")
	b := []byte("first pack later-removed chunk")
	c := []byte("second generation new chunk")
	first, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}, nil)
	if err != nil { t.Fatal(err) }
	if _, err := WriteArchivePackV2File(base, first.ID, first.NewPack, first.Locations); err != nil { t.Fatal(err) }
	predecessor := make(map[ChunkID]ArchivePackCandidate)
	for id, location := range first.Locations {
		start, end := location.Offset, location.Offset+uint64(location.StoredLength)
		predecessor[id] = ArchivePackCandidate{Location:location, Data:append([]byte(nil), first.NewPack[start:end]...)}
	}
	second, err := BuildArchivePackV2([]Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(c), Data:c}}, predecessor)
	if err != nil { t.Fatal(err) }
	if second.ReusedChunkCount != 1 || second.NewChunkCount != 1 { t.Fatalf("unexpected second generation reuse: %+v", second) }
	if _, err := WriteArchivePackV2File(base, second.ID, second.NewPack, second.Locations); err != nil { t.Fatal(err) }
	oldPack, err := ReadArchivePackV2File(base, first.ID, second.Locations)
	if err != nil { t.Fatalf("verify old pack through subset reference table: %v", err) }
	if !bytes.Equal(oldPack, first.NewPack) { t.Fatal("old pack bytes changed") }
}

func TestArchivePackV2FileRejectsSymlinkAndEmptyIdentity(t *testing.T) {
	base := t.TempDir()
	if path, err := WriteArchivePackV2File(base, ArchivePackID{}, nil, nil); err != nil || path != "" {
		t.Fatalf("empty pack no-op = (%q, %v)", path, err)
	}
	data := []byte("symlink target chunk")
	pack, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	packsDir := filepath.Join(base, "packs")
	if err := os.MkdirAll(packsDir, 0o700); err != nil { t.Fatal(err) }
	target := filepath.Join(base, "target")
	if err := os.WriteFile(target, pack.NewPack, 0o600); err != nil { t.Fatal(err) }
	final := filepath.Join(packsDir, hex.EncodeToString(pack.ID[:])+".dat")
	if err := os.Symlink(target, final); err != nil { t.Fatal(err) }
	if _, err := WriteArchivePackV2File(base, pack.ID, pack.NewPack, pack.Locations); !errors.Is(err, ErrArchivePackV2) {
		t.Fatalf("symlink pack target accepted: %v", err)
	}
}

func TestArchivePackV2RejectsTamperedInventorySidecar(t *testing.T) {
	base := t.TempDir()
	data := []byte("sidecar integrity chunk")
	pack, err := BuildArchivePackV2([]Chunk{{ID:chunkID(data), Data:data}}, nil)
	if err != nil { t.Fatal(err) }
	path, err := WriteArchivePackV2File(base, pack.ID, pack.NewPack, pack.Locations)
	if err != nil { t.Fatal(err) }
	sidecar := path+".refs"
	refs, err := os.ReadFile(sidecar)
	if err != nil { t.Fatal(err) }
	refs[len(refs)-1] ^= 1
	if err := os.WriteFile(sidecar, refs, 0o600); err != nil { t.Fatal(err) }
	if _, err := ReadArchivePackV2File(base, pack.ID, pack.Locations); !errors.Is(err, ErrArchivePackV2) {
		t.Fatalf("tampered pack inventory accepted: %v", err)
	}
}

func TestBuildArchivePackV2IsDeterministicAndRejectsEmptyChunks(t *testing.T) {
	a := []byte("deterministic A")
	b := []byte("deterministic B")
	chunks := []Chunk{{ID:chunkID(a), Data:a}, {ID:chunkID(b), Data:b}}
	first, err := BuildArchivePackV2(chunks, nil)
	if err != nil { t.Fatal(err) }
	second, err := BuildArchivePackV2([]Chunk{chunks[1], chunks[0]}, nil)
	if err != nil { t.Fatal(err) }
	if first.ID != second.ID || !bytes.Equal(first.NewPack, second.NewPack) { t.Fatal("pack output depends on input order") }
	empty := []byte{}
	_, err = BuildArchivePackV2([]Chunk{{ID:chunkID(empty), Data:empty}}, nil)
	if !errors.Is(err, ErrArchivePackV2) { t.Fatalf("empty chunk accepted: %v", err) }
}

func TestBuildArchivePackV2RejectsCorruptPredecessorCandidate(t *testing.T) {
	data := []byte("verified chunk")
	id := chunkID(data)
	candidate := ArchivePackCandidate{
		Location:ArchivePackLocation{PackID:ArchivePackID{1}, StoredLength:uint32(len(data)), PlainLength:uint32(len(data))},
		Data:[]byte("tampered chunk"),
	}
	_, err := BuildArchivePackV2([]Chunk{{ID:id, Data:data}}, map[ChunkID]ArchivePackCandidate{id:candidate})
	if !errors.Is(err, ErrArchivePackV2Collision) { t.Fatalf("expected collision rejection, got %v", err) }
}

func TestArchivePackV2LocationEncodingRoundTripCanonical(t *testing.T) {
	a := []byte("chunk-a")
	b := []byte("chunk-b")
	idA, idB := chunkID(a), chunkID(b)
	locations := map[ChunkID]ArchivePackLocation{
		idA:{PackID:ArchivePackID{1}, Offset:7, StoredLength:uint32(len(a)), PlainLength:uint32(len(a))},
		idB:{PackID:ArchivePackID{2}, Offset:19, StoredLength:uint32(len(b)), PlainLength:uint32(len(b))},
	}
	encoded, err := EncodeArchivePackV2Locations(locations)
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeArchivePackV2Locations(encoded, 10)
	if err != nil { t.Fatal(err) }
	if len(decoded) != len(locations) { t.Fatalf("decoded %d locations, want %d", len(decoded), len(locations)) }
	for id, want := range locations { if got := decoded[id]; got != want { t.Fatalf("location %x = %+v, want %+v", id, got, want) } }
	again, err := EncodeArchivePackV2Locations(decoded)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(encoded, again) { t.Fatal("location encoding is not canonical") }
}

func TestArchivePackV2LocationDecoderRejectsCorruptionAndLimits(t *testing.T) {
	data := []byte("pack payload")
	id := chunkID(data)
	encoded, err := EncodeArchivePackV2Locations(map[ChunkID]ArchivePackLocation{id:{PackID:ArchivePackID{9}, Offset:0, StoredLength:uint32(len(data)), PlainLength:uint32(len(data))}})
	if err != nil { t.Fatal(err) }
	corrupt := append([]byte(nil), encoded...)
	corrupt[20] ^= 0x80
	if _, err := DecodeArchivePackV2Locations(corrupt, 10); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("corrupt checksum accepted: %v", err) }
	if _, err := DecodeArchivePackV2Locations(encoded, 0); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("location limit ignored: %v", err) }
	badOffset := map[ChunkID]ArchivePackLocation{id:{PackID:ArchivePackID{9}, Offset:math.MaxUint64-2, StoredLength:4, PlainLength:4}}
	if _, err := EncodeArchivePackV2Locations(badOffset); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("offset overflow accepted: %v", err) }
}

func TestArchivePackV2LocationDecoderRejectsNonCanonicalOrder(t *testing.T) {
	a, b := []byte("a"), []byte("b")
	idA, idB := chunkID(a), chunkID(b)
	locations := map[ChunkID]ArchivePackLocation{
		idA:{PackID:ArchivePackID{1}, StoredLength:1, PlainLength:1},
		idB:{PackID:ArchivePackID{1}, Offset:1, StoredLength:1, PlainLength:1},
	}
	encoded, err := EncodeArchivePackV2Locations(locations)
	if err != nil { t.Fatal(err) }
	// Swap the two fixed-width records and recompute the checksum. A valid
	// checksum must not make non-canonical record order acceptable.
	first := append([]byte(nil), encoded[archivePackV2HeaderSize:archivePackV2HeaderSize+archivePackV2LocationSize]...)
	second := append([]byte(nil), encoded[archivePackV2HeaderSize+archivePackV2LocationSize:archivePackV2HeaderSize+2*archivePackV2LocationSize]...)
	copy(encoded[archivePackV2HeaderSize:], second)
	copy(encoded[archivePackV2HeaderSize+archivePackV2LocationSize:], first)
	checksumAt := len(encoded)-32
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-PACK-REFS/V2\x00"), encoded[:checksumAt]...))
	copy(encoded[checksumAt:], sum[:])
	if _, err := DecodeArchivePackV2Locations(encoded, 10); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("non-canonical order accepted: %v", err) }
}

func TestArchivePackV2LocationDecoderRejectsTrailingBytes(t *testing.T) {
	data := []byte("trailing bytes")
	id := chunkID(data)
	encoded, err := EncodeArchivePackV2Locations(map[ChunkID]ArchivePackLocation{id:{PackID:ArchivePackID{1}, StoredLength:uint32(len(data)), PlainLength:uint32(len(data))}})
	if err != nil { t.Fatal(err) }
	encoded = append(encoded, 0)
	if _, err := DecodeArchivePackV2Locations(encoded, 10); !errors.Is(err, ErrArchivePackV2) { t.Fatalf("trailing byte accepted: %v", err) }
}