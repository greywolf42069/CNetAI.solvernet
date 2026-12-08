package storagebench

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestArchiveIndexV2ICodecRoundTripsAndContentAddresses(t *testing.T) {
	leaves := make([]ArchiveIndexV2ILeaf, archiveIndexV2ILeafCapacity)
	for i := range leaves {
		data := []byte{byte(i >> 8), byte(i), 0xa5}
		leaves[i] = ArchiveIndexV2ILeaf{ChunkID:chunkID(data), PackIndex:uint32(i%3), Offset:uint64(i*128), StoredLength:64, PlainLength:64}
	}
	// The page requires raw ChunkID ordering, independent of source order.
	for i := 1; i < len(leaves); i++ {
		for j := i; j > 0 && bytes.Compare(leaves[j].ChunkID[:], leaves[j-1].ChunkID[:]) < 0; j-- {
			leaves[j], leaves[j-1] = leaves[j-1], leaves[j]
		}
	}
	page := ArchiveIndexV2IPage{Level:0, Leaves:leaves}
	encoded, id, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	if len(encoded) != archiveIndexV2IPageSize { t.Fatalf("page size=%d", len(encoded)) }
	decoded, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil { t.Fatal(err) }
	if id != decodedID || !reflect.DeepEqual(page, decoded) { t.Fatal("page round trip or content identity differs") }
	again, againID, err := EncodeArchiveIndexV2IPage(decoded)
	if err != nil || againID != id || !bytes.Equal(again, encoded) { t.Fatalf("noncanonical re-encoding: %v", err) }
	encoded[100] ^= 1
	if _, _, err := DecodeArchiveIndexV2IPage(encoded); !errors.Is(err, ErrArchiveIndexV2IChecksum) { t.Fatalf("corruption error=%v", err) }
}

func TestArchiveIndexV2IInternalPageAndCapacity(t *testing.T) {
	fences := make([]ArchiveIndexV2IFence, archiveIndexV2IInternalCapacity)
	for i := range fences {
		data := []byte{byte(i >> 8), byte(i), 0x5a}
		fences[i].FirstID = chunkID(data)
		fences[i].Child[0] = byte(i+1)
	}
	for i := 1; i < len(fences); i++ {
		for j := i; j > 0 && bytes.Compare(fences[j].FirstID[:], fences[j-1].FirstID[:]) < 0; j-- {
			fences[j], fences[j-1] = fences[j-1], fences[j]
		}
	}
	page := ArchiveIndexV2IPage{Level:1, Fences:fences}
	encoded, id, err := EncodeArchiveIndexV2IPage(page)
	if err != nil { t.Fatal(err) }
	decoded, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil || id != decodedID || !reflect.DeepEqual(page, decoded) { t.Fatalf("internal round trip: %v", err) }
	page.Fences = append(page.Fences, ArchiveIndexV2IFence{FirstID:chunkID([]byte("overflow")), Child:ArchiveIndexV2IPageID{1}})
	if _, _, err := EncodeArchiveIndexV2IPage(page); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("over-capacity page: %v", err) }
}

func TestArchiveIndexV2IDictionaryCanonicalAndAppendOnly(t *testing.T) {
	var a, b ArchivePackID
	a[0], b[0] = 1, 2
	parent := ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{a}}
	child := ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{a,b}}
	if err := child.ValidateAppendOf(parent); err != nil { t.Fatal(err) }
	encoded, err := child.Encode()
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeArchiveIndexV2IDictionary(encoded)
	if err != nil || !reflect.DeepEqual(decoded, child) { t.Fatalf("dictionary round trip: %v", err) }
	bad := ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{b,a}}
	if err := bad.ValidateAppendOf(parent); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("reordered parent dictionary accepted: %v", err) }
	duplicate := ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{a,a}}
	if _, err := duplicate.Encode(); !errors.Is(err, ErrArchiveIndexV2I) { t.Fatalf("duplicate pack accepted: %v", err) }
	encoded[len(encoded)-1] ^= 1
	if _, err := DecodeArchiveIndexV2IDictionary(encoded); !errors.Is(err, ErrArchiveIndexV2IChecksum) { t.Fatalf("dictionary corruption error: %v", err) }
}

func FuzzDecodeArchiveIndexV2IPage(f *testing.F) {
	var id ChunkID
	id[0] = 1
	seed, _, err := EncodeArchiveIndexV2IPage(ArchiveIndexV2IPage{Level:0, Leaves:[]ArchiveIndexV2ILeaf{{ChunkID:id, PackIndex:0, StoredLength:1, PlainLength:1}}})
	if err != nil { f.Fatal(err) }
	f.Add(seed)
	f.Add([]byte("SLIP"))
	f.Fuzz(func(t *testing.T, data []byte) {
		page, pageID, err := DecodeArchiveIndexV2IPage(data)
		if err != nil { return }
		reencoded, reencodedID, err := EncodeArchiveIndexV2IPage(page)
		if err != nil { t.Fatalf("decoder accepted unencodable page: %v", err) }
		if pageID != reencodedID || !bytes.Equal(data, reencoded) { t.Fatal("accepted page is not canonical") }
	})
}

func FuzzDecodeArchiveIndexV2IDictionary(f *testing.F) {
	var id ArchivePackID
	id[0] = 1
	seed, err := (ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{id}}).Encode()
	if err != nil { f.Fatal(err) }
	f.Add(seed)
	f.Add([]byte("SLID"))
	f.Fuzz(func(t *testing.T, data []byte) {
		d, err := DecodeArchiveIndexV2IDictionary(data)
		if err != nil { return }
		reencoded, err := d.Encode()
		if err != nil || !bytes.Equal(data, reencoded) { t.Fatalf("accepted dictionary is not canonical: %v", err) }
	})
}


func TestArchiveIndexV2IRejectsOutOfRangePackReferences(t *testing.T) {
	var id ChunkID
	id[0] = 7
	page := ArchiveIndexV2IPage{Level:0, Leaves:[]ArchiveIndexV2ILeaf{{ChunkID:id, PackIndex:1, StoredLength:1, PlainLength:1}}}
	var pack ArchivePackID
	pack[0] = 1
	if err := ValidateArchiveIndexV2IPageDictionary(page, ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{pack}}); !errors.Is(err, ErrArchiveIndexV2I) {
		t.Fatalf("out-of-range pack index accepted: %v", err)
	}
	page.Leaves[0].PackIndex = 0
	if err := ValidateArchiveIndexV2IPageDictionary(page, ArchiveIndexV2IDictionary{Packs:[]ArchivePackID{pack}}); err != nil {
		t.Fatalf("valid pack index rejected: %v", err)
	}
}
