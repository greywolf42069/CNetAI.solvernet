package storagebench

import (
	"bytes"
	"sort"
)

// BuildArchiveIndexV2IRecords converts the canonical V2 pack-location map into
// compact leaf records. Existing dictionary positions are preserved; newly
// referenced pack IDs are appended in bytewise order.
func BuildArchiveIndexV2IRecords(locations map[ChunkID]ArchivePackLocation, previous ArchiveIndexV2IDictionary) ([]ArchiveIndexV2ILeaf, ArchiveIndexV2IDictionary, error) {
	dictionary := ArchiveIndexV2IDictionary{Packs:append([]ArchivePackID(nil), previous.Packs...)}
	if err := dictionary.ValidateAppendOf(previous); err != nil { return nil, ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
	indices := make(map[ArchivePackID]uint32, len(dictionary.Packs))
	for i, id := range dictionary.Packs {
		if uint64(i) >= uint64(^uint32(0)) { return nil, ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		indices[id] = uint32(i)
	}
	newPacks := make([]ArchivePackID, 0)
	for _, location := range locations {
		if location.PackID == (ArchivePackID{}) || location.StoredLength == 0 || location.PlainLength == 0 ||
			uint64(location.StoredLength) > ^uint64(0)-location.Offset { return nil, ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		if _, ok := indices[location.PackID]; !ok {
			if _, exists := indices[location.PackID]; !exists { newPacks = append(newPacks, location.PackID); indices[location.PackID] = 0 }
		}
	}
	sort.Slice(newPacks, func(i,j int) bool { return bytes.Compare(newPacks[i][:], newPacks[j][:]) < 0 })
	for i, id := range newPacks {
		if i > 0 && id == newPacks[i-1] { continue }
		if uint64(len(dictionary.Packs)) >= uint64(^uint32(0)) { return nil, ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		indices[id] = uint32(len(dictionary.Packs))
		dictionary.Packs = append(dictionary.Packs, id)
	}
	if err := dictionary.ValidateAppendOf(previous); err != nil { return nil, ArchiveIndexV2IDictionary{}, err }
	records := make([]ArchiveIndexV2ILeaf, 0, len(locations))
	for id, location := range locations {
		packIndex, ok := indices[location.PackID]
		if !ok { return nil, ArchiveIndexV2IDictionary{}, ErrArchiveIndexV2I }
		records = append(records, ArchiveIndexV2ILeaf{ID:id, PackIndex:packIndex, Offset:location.Offset, StoredLength:location.StoredLength, PlainLength:location.PlainLength})
	}
	return records, dictionary, nil
}
