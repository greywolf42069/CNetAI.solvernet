package storagebench

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestArchiveIndexV2ILeafPageRoundTripAndCapacity(t *testing.T) {
	page := ArchiveIndexV2IPage{Level:0, Leaves:make([]ArchiveIndexV2ILeaf, ArchiveIndexV2ILeafCapacity)}
	for i := range page.Leaves {
		page.Leaves[i] = ArchiveIndexV2ILeaf{
			ID:ChunkID{byte(i+1)}, PackIndex:uint32(i%3), Offset:uint64(i)*128,
			StoredLength:64, PlainLength:64,
		}
	}
	encoded, id, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	if len(encoded) != ArchiveIndexV2IPageSize || id == (ArchiveIndexV2IPageID{}) { t.Fatalf("bad page framing/id: %d %x", len(encoded), id) }
	decoded, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil { t.Fatal(err) }
	if decodedID != id || decoded.Level != page.Level || len(decoded.Leaves) != len(page.Leaves) { t.Fatal("page round trip mismatch") }
	for i := range page.Leaves { if decoded.Leaves[i] != page.Leaves[i] { t.Fatalf("leaf %d mismatch", i) } }
	page.Leaves = append(page.Leaves, ArchiveIndexV2ILeaf{ID:ChunkID{250}, StoredLength:1, PlainLength:1})
	if _, _, err := EncodeArchiveIndexV2IPage(page); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("over-capacity leaf page accepted: %v", err) }
}

func TestArchiveIndexV2IInternalPageRoundTripAndOrdering(t *testing.T) {
	page := ArchiveIndexV2IPage{Level:1, Children:[]ArchiveIndexV2IChild{
		{FirstID:ChunkID{1}, PageID:ArchiveIndexV2IPageID{11}},
		{FirstID:ChunkID{2}, PageID:ArchiveIndexV2IPageID{12}},
	}}
	encoded, id, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	decoded, gotID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil { t.Fatal(err) }
	if id != gotID || len(decoded.Children) != 2 || decoded.Children[1] != page.Children[1] { t.Fatal("internal page round trip mismatch") }
	page.Children[1].FirstID = page.Children[0].FirstID
	if _, _, err := EncodeArchiveIndexV2IPage(page); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("duplicate fence accepted: %v", err) }
}

func TestArchiveIndexV2IRejectsChecksumPaddingAndFramingCorruption(t *testing.T) {
	encoded, _, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level:0, Leaves:[]ArchiveIndexV2ILeaf{{ID:ChunkID{1}, PackIndex:0, Offset:0, StoredLength:1, PlainLength:1}}})
	if err != nil { t.Fatal(err) }
	badChecksum := append([]byte(nil), encoded...)
	badChecksum[100] ^= 1
	if _, _, err := DecodeArchiveIndexV2IPage(badChecksum); !errors.Is(err, ErrArchiveIndexV2IChecksum) { t.Fatalf("checksum corruption not detected: %v", err) }
	badPadding := append([]byte(nil), encoded...)
	badPadding[100] = 1
	sum := archiveIndexV2IPageChecksum(badPadding[:ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize])
	copy(badPadding[ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize:], sum[:])
	if _, _, err := DecodeArchiveIndexV2IPage(badPadding); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("nonzero padding accepted: %v", err) }
	badReserved := append([]byte(nil), encoded...)
	badReserved[12] = 1
	sum = archiveIndexV2IPageChecksum(badReserved[:ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize])
	copy(badReserved[ArchiveIndexV2IPageSize-archiveIndexV2IChecksumSize:], sum[:])
	if _, _, err := DecodeArchiveIndexV2IPage(badReserved); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("reserved bytes accepted: %v", err) }
	if _, _, err := DecodeArchiveIndexV2IPage(encoded[:len(encoded)-1]); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("truncated page accepted: %v", err) }
}

func TestArchiveIndexV2IPackDictionaryRoundTripAndAppendOnly(t *testing.T) {
	a, b, c := ArchivePackID{1}, ArchivePackID{2}, ArchivePackID{3}
	previous := ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{a,b}}
	next, err := ExtendArchiveIndexV2IPackDictionary(previous, []ArchivePackID{c,b})
	if err != nil { t.Fatal(err) }
	if len(next.PackIDs) != 3 || next.PackIDs[0] != a || next.PackIDs[1] != b || next.PackIDs[2] != c {
		t.Fatalf("dictionary indices not stable: %+v", next.PackIDs)
	}
	encoded, err := EncodeArchiveIndexV2IPackDictionary(next)
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeArchiveIndexV2IPackDictionary(encoded, 8)
	if err != nil { t.Fatal(err) }
	if len(decoded.PackIDs) != len(next.PackIDs) { t.Fatal("dictionary count mismatch") }
	for i := range next.PackIDs { if decoded.PackIDs[i] != next.PackIDs[i] { t.Fatalf("dictionary index %d changed", i) } }
	if _, err := DecodeArchiveIndexV2IPackDictionary(encoded, 2); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("dictionary limit ignored: %v", err) }
}

func TestArchiveIndexV2IPackDictionaryRejectsCorruptionAndDuplicates(t *testing.T) {
	id := ArchivePackID{9}
	if _, err := EncodeArchiveIndexV2IPackDictionary(ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{id,id}}); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("duplicate pack IDs accepted: %v", err) }
	encoded, err := EncodeArchiveIndexV2IPackDictionary(ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{id}})
	if err != nil { t.Fatal(err) }
	corrupt := append([]byte(nil), encoded...)
	corrupt[16] ^= 1
	if _, err := DecodeArchiveIndexV2IPackDictionary(corrupt, 10); !errors.Is(err, ErrArchiveIndexV2IChecksum) { t.Fatalf("dictionary corruption accepted: %v", err) }
	oversized := append([]byte(nil), encoded...)
	binary.BigEndian.PutUint32(oversized[8:12], 99)
	if _, err := DecodeArchiveIndexV2IPackDictionary(oversized, 10); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("malformed dictionary count accepted: %v", err) }
}

func TestArchiveIndexV2IPageIdentityIsContentAddressed(t *testing.T) {
	page := ArchiveIndexV2IPage{Level:0, Leaves:[]ArchiveIndexV2ILeaf{{ID:ChunkID{1}, PackIndex:4, Offset:8, StoredLength:16, PlainLength:16}}}
	a, idA, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	b, idB, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	if idA != idB || !bytes.Equal(a,b) { t.Fatal("identical page encoding did not produce identical content ID") }
	page.Leaves[0].PackIndex++
	_, idC, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	if idC == idA { t.Fatal("different page content reused same identity") }
}


func TestArchiveIndexV2IPackDictionaryRejectsNonAdjacentDuplicates(t *testing.T) {
	a, b := ArchivePackID{1}, ArchivePackID{2}
	bad := ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{a,b,a}}
	if _, err := EncodeArchiveIndexV2IPackDictionary(bad); !errors.Is(err, ErrArchiveIndexV2I) {
		t.Fatalf("non-adjacent duplicate pack IDs accepted: %v", err)
	}
}


func FuzzDecodeArchiveIndexV2IPage(f *testing.F) {
	seed, _, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level:0, Leaves:[]ArchiveIndexV2ILeaf{{ID:ChunkID{1}, PackIndex:0, StoredLength:1, PlainLength:1}}})
	if err != nil { f.Fatal(err) }
	f.Add(seed)
	f.Add([]byte("SLIP"))
	f.Fuzz(func(t *testing.T, data []byte) {
		page, id, err := DecodeArchiveIndexV2IPage(data)
		if err != nil { return }
		reencoded, reencodedID, err := EncodeArchiveIndexV2IPage(page)
		if err != nil { t.Fatalf("decoder accepted unencodable page: %v", err) }
		if id != reencodedID || !bytes.Equal(data, reencoded) { t.Fatal("accepted page is not canonical") }
	})
}

func FuzzDecodeArchiveIndexV2IPackDictionary(f *testing.F) {
	seed, err := EncodeArchiveIndexV2IPackDictionary(ArchiveIndexV2IPackDictionary{PackIDs:[]ArchivePackID{{1}}})
	if err != nil { f.Fatal(err) }
	f.Add(seed)
	f.Add([]byte("SLID"))
	f.Fuzz(func(t *testing.T, data []byte) {
		dictionary, err := DecodeArchiveIndexV2IPackDictionary(data, 4096)
		if err != nil { return }
		reencoded, err := EncodeArchiveIndexV2IPackDictionary(dictionary)
		if err != nil || !bytes.Equal(data, reencoded) { t.Fatalf("accepted dictionary is not canonical: %v", err) }
	})
}
