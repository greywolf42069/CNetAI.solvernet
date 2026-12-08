package storagebench

import (
	"errors"
	"testing"
)

func TestBuildArchiveIndexV2IRecordsPreservesDictionaryPrefix(t *testing.T) {
	var oldPack, newPackA, newPackB ArchivePackID
	oldPack[0], newPackA[0], newPackB[0] = 1, 3, 2
	previous := ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{oldPack}}
	locations := map[ChunkID]ArchivePackLocation{
		ChunkID{1}: {PackID:newPackA, Offset:10, StoredLength:4, PlainLength:8},
		ChunkID{2}: {PackID:oldPack, Offset:20, StoredLength:5, PlainLength:5},
		ChunkID{3}: {PackID:newPackB, Offset:30, StoredLength:6, PlainLength:6},
		ChunkID{4}: {PackID:newPackA, Offset:40, StoredLength:7, PlainLength:7},
	}
	records, dictionary, err := BuildArchiveIndexV2IRecords(locations, previous)
	if err != nil { t.Fatal(err) }
	if len(dictionary.PackIDs) != 3 || dictionary.PackIDs[0] != oldPack || dictionary.PackIDs[1] != newPackB || dictionary.PackIDs[2] != newPackA {
		t.Fatalf("dictionary prefix/order changed: %+v", dictionary.PackIDs)
	}
	if len(records) != len(locations) { t.Fatalf("records=%d locations=%d", len(records), len(locations)) }
	for _, record := range records {
		location := locations[record.ID]
		if dictionary.PackIDs[record.PackIndex] != location.PackID || record.Offset != location.Offset ||
			record.StoredLength != location.StoredLength || record.PlainLength != location.PlainLength {
			t.Fatalf("record conversion mismatch: %+v", record)
		}
	}
	if _, next, err := BuildArchiveIndexV2IRecords(locations, dictionary); err != nil || len(next.PackIDs) != len(dictionary.PackIDs) {
		t.Fatalf("idempotent dictionary extension failed: %v", err)
	}
}

func TestBuildArchiveIndexV2IRecordsRejectsInvalidLocationsAndDictionary(t *testing.T) {
	var pack ArchivePackID
	pack[0] = 1
	locations := map[ChunkID]ArchivePackLocation{ChunkID{1}:{PackID:pack, StoredLength:1, PlainLength:1}}
	badPrevious := ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{{}, pack}}
	if _, _, err := BuildArchiveIndexV2IRecords(locations, badPrevious); !errors.Is(err, ErrArchiveIndexV2I) {
		t.Fatalf("invalid previous dictionary accepted: %v", err)
	}
	locations[ChunkID{1}] = ArchivePackLocation{PackID:pack}
	if _, _, err := BuildArchiveIndexV2IRecords(locations, ArchiveIndexV2IPackDictionary{}); !errors.Is(err, ErrArchiveIndexV2I) {
		t.Fatalf("zero-length location accepted: %v", err)
	}
}
