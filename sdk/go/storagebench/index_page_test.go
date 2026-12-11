package storagebench

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

func TestChunkIndexPagesRoundTripAtEveryLevel(t *testing.T) {
	const count = chunkIndexEntriesPerPage*chunkIndexChildrenPerPage + 1
	chunks := make([]Chunk, count)
	for i := range chunks {
		data := make([]byte, 8)
		data[0] = byte(i >> 24)
		data[1] = byte(i >> 16)
		data[2] = byte(i >> 8)
		data[3] = byte(i)
		data[4] = 0xa5
		chunks[i] = Chunk{ID: chunkID(data), Data: data}
	}
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	if index.RootLevel != 2 { t.Fatalf("root level=%d want 2", index.RootLevel) }

	rootBytes, err := EncodeChunkIndexRoot(index)
	if err != nil { t.Fatal(err) }
	rootID, root, err := DecodeChunkIndexPage(rootBytes)
	if err != nil { t.Fatal(err) }
	if rootID != 0 || root.Level != index.RootLevel || !reflect.DeepEqual(root.Fences, index.RootFences) {
		t.Fatal("root page round trip differs")
	}
	reencodedRoot, err := encodeChunkIndexPage(rootID, root, true)
	if err != nil || !bytes.Equal(reencodedRoot, rootBytes) { t.Fatalf("root re-encoding: %v", err) }

	seenLevels := map[uint8]bool{}
	for pageID, page := range index.Pages {
		encoded, err := EncodeChunkIndexPage(pageID, page)
		if err != nil { t.Fatalf("encode page %d: %v", pageID, err) }
		decodedID, decoded, err := DecodeChunkIndexPage(encoded)
		if err != nil { t.Fatalf("decode page %d: %v", pageID, err) }
		if decodedID != pageID || !reflect.DeepEqual(decoded, page) { t.Fatalf("page %d round trip differs", pageID) }
		reencoded, err := EncodeChunkIndexPage(decodedID, decoded)
		if err != nil || !bytes.Equal(reencoded, encoded) { t.Fatalf("page %d re-encoding: %v", pageID, err) }
		seenLevels[page.Level] = true
	}
	if !seenLevels[0] || !seenLevels[1] { t.Fatalf("missing leaf/internal page levels: %+v", seenLevels) }
}

func TestCompleteChunkIndexTreeEncodingRoundTrips(t *testing.T) {
	const count = chunkIndexEntriesPerPage*chunkIndexChildrenPerPage + 1
	chunks := make([]Chunk, count)
	for i := range chunks {
		data := make([]byte, 8)
		data[0] = byte(i >> 24)
		data[1] = byte(i >> 16)
		data[2] = byte(i >> 8)
		data[3] = byte(i)
		data[4] = 0x5a
		chunks[i] = Chunk{ID: chunkID(data), Data: data}
	}
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	root, pages, err := EncodeChunkIndex(index)
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeChunkIndex(root, pages)
	if err != nil { t.Fatal(err) }
	if !reflect.DeepEqual(decoded, index) { t.Fatal("complete tree round trip differs") }
	if err := ValidateChunkIndex(decoded); err != nil { t.Fatalf("decoded tree invalid: %v", err) }

	missing := make(map[uint32][]byte, len(pages)-1)
	skipped := false
	for id, page := range pages {
		if !skipped { skipped = true; continue }
		missing[id] = page
	}
	if _, err := DecodeChunkIndex(root, missing); !errors.Is(err, ErrChunkIndexTree) {
		t.Fatalf("missing child page: %v", err)
	}
	extra := make(map[uint32][]byte, len(pages)+1)
	for id, page := range pages { extra[id] = page }
	extra[0xffffffff] = append([]byte(nil), pages[1]...)
	if _, err := DecodeChunkIndex(root, extra); !errors.Is(err, ErrChunkIndexTree) {
		t.Fatalf("unreferenced page: %v", err)
	}
	corrupt := make(map[uint32][]byte, len(pages))
	for id, page := range pages { corrupt[id] = append([]byte(nil), page...) }
	for id := range corrupt { corrupt[id][ChunkIndexPageSize-1] ^= 1; break }
	if _, err := DecodeChunkIndex(root, corrupt); !errors.Is(err, ErrChunkIndexPageChecksum) {
		t.Fatalf("corrupt child page: %v", err)
	}
}

func TestValidateChunkIndexRejectsBrokenTreeRelationships(t *testing.T) {
	data := deterministicBytes(200*1024, 0xface)
	_, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	if err := ValidateChunkIndex(index); err != nil { t.Fatal(err) }

	badRoot := index
	badRoot.RootFences = append([]ChunkIndexFence(nil), index.RootFences...)
	badRoot.RootFences[0].FirstID[0] ^= 1
	if err := ValidateChunkIndex(badRoot); !errors.Is(err, ErrChunkIndexTree) {
		t.Fatalf("wrong root fence: %v", err)
	}
	badPages := index
	badPages.Pages = make(map[uint32]ChunkIndexPage, len(index.Pages))
	for id, page := range index.Pages { badPages.Pages[id] = page }
	for id, page := range badPages.Pages {
		page.Level++
		badPages.Pages[id] = page
		break
	}
	if err := ValidateChunkIndex(badPages); !errors.Is(err, ErrChunkIndexTree) {
		t.Fatalf("wrong child level: %v", err)
	}
	badEntries := index
	badEntries.Entries = append([]ChunkIndexEntry(nil), index.Entries...)
	badEntries.Entries[0].StoredLength++
	if err := ValidateChunkIndex(badEntries); !errors.Is(err, ErrChunkIndexTree) {
		t.Fatalf("entry array mismatch: %v", err)
	}
}

func TestChunkIndexPageEncodingRejectsMalformedAndCorruptPages(t *testing.T) {
	data := deterministicBytes(4*1024, 0x1ced)
	_, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	var leafID uint32
	var leaf ChunkIndexPage
	for id, page := range index.Pages {
		if page.Level == 0 { leafID, leaf = id, page; break }
	}
	valid, err := EncodeChunkIndexPage(leafID, leaf)
	if err != nil { t.Fatal(err) }
	if _, _, err := DecodeChunkIndexPage(valid); err != nil { t.Fatal(err) }

	truncated := valid[:len(valid)-1]
	if _, _, err := DecodeChunkIndexPage(truncated); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("truncated page: %v", err)
	}
	badChecksum := append([]byte(nil), valid...)
	badChecksum[len(badChecksum)-1] ^= 1
	if _, _, err := DecodeChunkIndexPage(badChecksum); !errors.Is(err, ErrChunkIndexPageChecksum) {
		t.Fatalf("bad checksum: %v", err)
	}
	badMagic := append([]byte(nil), valid...)
	badMagic[0] ^= 1
	if _, _, err := DecodeChunkIndexPage(badMagic); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("bad magic: %v", err)
	}
	badVersion := append([]byte(nil), valid...)
	badVersion[4] = 2
	if _, _, err := DecodeChunkIndexPage(badVersion); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("bad version: %v", err)
	}
	badReserved := append([]byte(nil), valid...)
	badReserved[6] = 1
	if _, _, err := DecodeChunkIndexPage(badReserved); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("reserved header: %v", err)
	}
	badPadding := append([]byte(nil), valid...)
	badPadding[chunkIndexPageHeaderSize+len(leaf.Entries)*chunkIndexEntrySize] = 1
	resealChunkIndexPage(badPadding)
	if _, _, err := DecodeChunkIndexPage(badPadding); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("non-zero padding: %v", err)
	}
	badCount := append([]byte(nil), valid...)
	badCount[12], badCount[13], badCount[14], badCount[15] = 0, 0, 0, byte(chunkIndexEntriesPerPage+1)
	resealChunkIndexPage(badCount)
	if _, _, err := DecodeChunkIndexPage(badCount); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("oversized count: %v", err)
	}
}

func TestChunkIndexPageEncodingRejectsInvalidPageValues(t *testing.T) {
	var idA, idB ChunkID
	idA[0], idB[0] = 2, 1
	unsorted := ChunkIndexPage{Level: 0, Entries: []ChunkIndexEntry{
		{ID: idA, StoredLength: 1, PlainLength: 1},
		{ID: idB, StoredLength: 1, PlainLength: 1},
	}}
	if _, err := EncodeChunkIndexPage(1, unsorted); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("unsorted leaf: %v", err)
	}
	zeroChild := ChunkIndexPage{Level: 1, Fences: []ChunkIndexFence{{FirstID: idA, Page: 0}}}
	if _, err := EncodeChunkIndexPage(1, zeroChild); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("zero child page: %v", err)
	}
	selfReference := ChunkIndexPage{Level: 1, Fences: []ChunkIndexFence{{FirstID: idA, Page: 1}}}
	if _, err := EncodeChunkIndexPage(1, selfReference); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("self-referential page: %v", err)
	}
	if _, err := EncodeChunkIndexPage(0, ChunkIndexPage{Level: 0}); !errors.Is(err, ErrChunkIndexPageEncoding) {
		t.Fatalf("root helper required for page zero: %v", err)
	}
	emptyRoot, err := EncodeChunkIndexRoot(ChunkIndex{})
	if err != nil { t.Fatal(err) }
	id, page, err := DecodeChunkIndexPage(emptyRoot)
	if err != nil || id != 0 || page.Level != 0 || len(page.Entries) != 0 {
		t.Fatalf("empty root: id=%d page=%+v err=%v", id, page, err)
	}
}

func FuzzDecodeChunkIndexPageNeverPanics(f *testing.F) {
	seed, err := EncodeChunkIndexRoot(ChunkIndex{})
	if err != nil { f.Fatal(err) }
	f.Add(seed)
	f.Add([]byte("SLIX"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _, _ = DecodeChunkIndexPage(data)
	})
}

func resealChunkIndexPage(data []byte) {
	sum := chunkIndexPageChecksum(data[:ChunkIndexPageSize-chunkIndexPageChecksumSize])
	copy(data[ChunkIndexPageSize-chunkIndexPageChecksumSize:], sum[:])
}
