package storagebench

import (
	"errors"
	"math"
)

// BuildArchiveIndexV2IRecords converts the canonical V2 pack-location map into
// compact leaves. The predecessor dictionary is extended without changing
// existing indices; new pack IDs are appended in bytewise-sorted order.
func BuildArchiveIndexV2IRecords(locations map[ChunkID]ArchivePackLocation, previous ArchiveIndexV2IPackDictionary) ([]ArchiveIndexV2ILeaf, ArchiveIndexV2IPackDictionary, error) {
	additions := make([]ArchivePackID, 0)
	seen := make(map[ArchivePackID]struct{})
	for _, location := range locations {
		if location.PackID == (ArchivePackID{}) || location.StoredLength == 0 || location.PlainLength == 0 ||
			uint64(location.StoredLength) > math.MaxUint64-location.Offset {
			return nil, ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I
		}
		if _, ok := seen[location.PackID]; !ok {
			seen[location.PackID] = struct{}{}
			additions = append(additions, location.PackID)
		}
	}
	dictionary, err := ExtendArchiveIndexV2IPackDictionary(previous, additions)
	if err != nil { return nil, ArchiveIndexV2IPackDictionary{}, err }
	indices := make(map[ArchivePackID]uint32, len(dictionary.PackIDs))
	for i, id := range dictionary.PackIDs {
		if uint64(i) > math.MaxUint32 { return nil, ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		indices[id] = uint32(i)
	}
	records := make([]ArchiveIndexV2ILeaf, 0, len(locations))
	for id, location := range locations {
		packIndex, ok := indices[location.PackID]
		if !ok { return nil, ArchiveIndexV2IPackDictionary{}, ErrArchiveIndexV2I }
		records = append(records, ArchiveIndexV2ILeaf{ID:id, PackIndex:packIndex, Offset:location.Offset, StoredLength:location.StoredLength, PlainLength:location.PlainLength})
	}
	return records, dictionary, nil
}

// ValidateArchiveIndexV2IPagePackDictionary validates leaf pack indices against
// the committed dictionary. Internal pages carry no pack references.
func ValidateArchiveIndexV2IPagePackDictionary(page ArchiveIndexV2IPage, dictionary ArchiveIndexV2IPackDictionary) error {
	if page.Level != 0 {
		if len(page.Leaves) != 0 { return ErrArchiveIndexV2I }
		return nil
	}
	for _, leaf := range page.Leaves {
		if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) { return ErrArchiveIndexV2I }
	}
	return nil
}

var _ = errors.Is
