package storagebench

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"testing"
)

func TestArchiveIndexV2IGenerationManifestAndHeadRoundTrip(t *testing.T) {
	var m ArchiveIndexV2IGenerationManifest
	m.ArchiveGeneration[0] = 1
	m.DictionaryHash[0] = 2
	m.Root[0] = 3
	m.Previous[0] = 4
	m.DictionarySize = 48 + 3*32
	m.EntryCount = 100
	m.PageCount = 3
	m.Depth = 2
	encoded, id, err := EncodeArchiveIndexV2IGenerationManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != archiveIndexV2IManifestSize || id == ([32]byte{}) {
		t.Fatalf("bad manifest framing or ID: len=%d id=%x", len(encoded), id)
	}
	decoded, gotID, err := DecodeArchiveIndexV2IGenerationManifest(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != m || gotID != id {
		t.Fatalf("manifest round trip mismatch: got=%+v id=%x", decoded, gotID)
	}
	headBytes, err := EncodeArchiveIndexV2IGenerationHead(ArchiveIndexV2IGenerationHead{
		Generation: id,
		ManifestHash: sha256.Sum256(encoded),
	})
	if err != nil {
		t.Fatal(err)
	}
	head, err := DecodeArchiveIndexV2IGenerationHead(headBytes)
	if err != nil {
		t.Fatal(err)
	}
	if head.Generation != id || head.ManifestHash != sha256.Sum256(encoded) {
		t.Fatal("head round trip mismatch")
	}
}

func TestArchiveIndexV2IGenerationManifestCanonicalEmptyTree(t *testing.T) {
	var m ArchiveIndexV2IGenerationManifest
	m.ArchiveGeneration[0] = 1
	m.DictionaryHash[0] = 1
	m.DictionarySize = 48
	encoded, _, err := EncodeArchiveIndexV2IGenerationManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	decoded, _, err := DecodeArchiveIndexV2IGenerationManifest(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Root != (ArchiveIndexV2IPageID{}) || decoded.EntryCount != 0 || decoded.PageCount != 0 || decoded.Depth != 0 {
		t.Fatal("empty tree commitment is not canonical")
	}
	m.Depth = 1
	if _, _, err := EncodeArchiveIndexV2IGenerationManifest(m); !errors.Is(err, ErrArchiveIndexV2IGeneration) {
		t.Fatalf("empty root with nonzero depth accepted: %v", err)
	}
}

func TestArchiveIndexV2IGenerationManifestRejectsCorruptionAndInvalidFields(t *testing.T) {
	var m ArchiveIndexV2IGenerationManifest
	m.ArchiveGeneration[0] = 1
	m.DictionaryHash[0] = 2
	m.Root[0] = 3
	m.DictionarySize = 48
	m.EntryCount = 1
	m.PageCount = 1
	m.Depth = 1
	encoded, _, err := EncodeArchiveIndexV2IGenerationManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := append([]byte(nil), encoded...)
	corrupt[100] ^= 1
	if _, _, err := DecodeArchiveIndexV2IGenerationManifest(corrupt); !errors.Is(err, ErrArchiveIndexV2IGenerationChecksum) {
		t.Fatalf("manifest corruption not detected: %v", err)
	}
	if _, err := DecodeArchiveIndexV2IGenerationHead([]byte("SLIH")); !errors.Is(err, ErrArchiveIndexV2IGeneration) {
		t.Fatalf("truncated head accepted: %v", err)
	}
	m.DictionaryHash = [32]byte{}
	if _, _, err := EncodeArchiveIndexV2IGenerationManifest(m); !errors.Is(err, ErrArchiveIndexV2IGeneration) {
		t.Fatalf("zero dictionary hash accepted: %v", err)
	}
}

func TestArchiveIndexV2IGenerationHeadRejectsChecksumCorruption(t *testing.T) {
	var head ArchiveIndexV2IGenerationHead
	head.Generation[0] = 1
	head.ManifestHash[0] = 2
	encoded, err := EncodeArchiveIndexV2IGenerationHead(head)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := append([]byte(nil), encoded...)
	corrupt[40] ^= 1
	if _, err := DecodeArchiveIndexV2IGenerationHead(corrupt); !errors.Is(err, ErrArchiveIndexV2IGenerationChecksum) {
		t.Fatalf("head checksum corruption not detected: %v", err)
	}
	if !bytes.Equal(encoded[:4], []byte("SLIH")) {
		t.Fatal("unexpected head magic")
	}
}
