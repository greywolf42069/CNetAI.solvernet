package storagebench

import (
	"bytes"
	"errors"
	"testing"
)

func TestArchiveGenerationV2ManifestV3RoundTrip(t *testing.T) {
	var m ArchiveGenerationV2ManifestV3
	m.Previous[0] = 1
	m.Root[0] = 2
	m.DictionaryHash[0] = 3
	m.DictionarySize = 48
	m.EntryCount = 1
	m.PageCount = 1
	m.Depth = 1
	encoded, id, err := EncodeArchiveGenerationV2ManifestV3(m)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != archiveV2ManifestV3Size {
		t.Fatalf("manifest length = %d, want %d", len(encoded), archiveV2ManifestV3Size)
	}
	got, gotID, err := DecodeArchiveGenerationV2ManifestV3(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if got != m || gotID != id {
		t.Fatalf("round trip mismatch: got=%+v id=%x want=%+v id=%x", got, gotID, m, id)
	}
	again, againID, err := EncodeArchiveGenerationV2ManifestV3(got)
	if err != nil || !bytes.Equal(again, encoded) || againID != id {
		t.Fatalf("encoding is not canonical: %v", err)
	}
}

func TestArchiveGenerationV2ManifestV3RejectsMalformedInputs(t *testing.T) {
	var m ArchiveGenerationV2ManifestV3
	m.DictionaryHash[0] = 1
	m.DictionarySize = 48
	m.Root[0] = 2
	m.EntryCount = 1
	m.PageCount = 1
	m.Depth = 1
	encoded, _, err := EncodeArchiveGenerationV2ManifestV3(m)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		mutate func([]byte)
	}{
		{"magic", func(b []byte) { b[0] ^= 1 }},
		{"version", func(b []byte) { b[4] = 2 }},
		{"reserved", func(b []byte) { b[6] = 1 }},
		{"checksum", func(b []byte) { b[len(b)-1] ^= 1 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bad := append([]byte(nil), encoded...)
			tt.mutate(bad)
			if _, _, err := DecodeArchiveGenerationV2ManifestV3(bad); !errors.Is(err, ErrArchiveGenerationV2ManifestV3) {
				t.Fatalf("malformed manifest accepted: %v", err)
			}
		})
	}
	if _, _, err := EncodeArchiveGenerationV2ManifestV3(ArchiveGenerationV2ManifestV3{}); !errors.Is(err, ErrArchiveGenerationV2ManifestV3) {
		t.Fatalf("zero dictionary commitment accepted: %v", err)
	}
	empty := ArchiveGenerationV2ManifestV3{DictionaryHash: m.DictionaryHash, DictionarySize: 48}
	empty.Root[0] = 1
	if _, _, err := EncodeArchiveGenerationV2ManifestV3(empty); !errors.Is(err, ErrArchiveGenerationV2ManifestV3) {
		t.Fatalf("noncanonical empty tree accepted: %v", err)
	}
}

func TestArchiveGenerationV2ManifestV3IdentityBindsAllFields(t *testing.T) {
	base := ArchiveGenerationV2ManifestV3{DictionarySize: 48, EntryCount: 1, PageCount: 1, Depth: 1}
	base.Root[0], base.DictionaryHash[0] = 1, 2
	_, baseID, err := EncodeArchiveGenerationV2ManifestV3(base)
	if err != nil {
		t.Fatal(err)
	}
	mutations := []func(*ArchiveGenerationV2ManifestV3){
		func(m *ArchiveGenerationV2ManifestV3) { m.Previous[0] = 1 },
		func(m *ArchiveGenerationV2ManifestV3) { m.Root[0]++ },
		func(m *ArchiveGenerationV2ManifestV3) { m.DictionaryHash[0]++ },
		func(m *ArchiveGenerationV2ManifestV3) { m.DictionarySize++ },
		func(m *ArchiveGenerationV2ManifestV3) { m.EntryCount++ },
		func(m *ArchiveGenerationV2ManifestV3) { m.PageCount++ },
		func(m *ArchiveGenerationV2ManifestV3) { m.Depth++ },
	}
	for i, mutate := range mutations {
		next := base
		mutate(&next)
		_, id, err := EncodeArchiveGenerationV2ManifestV3(next)
		if err != nil {
			t.Fatalf("mutation %d invalid: %v", i, err)
		}
		if id == baseID {
			t.Fatalf("generation identity did not bind mutation %d", i)
		}
	}
}
