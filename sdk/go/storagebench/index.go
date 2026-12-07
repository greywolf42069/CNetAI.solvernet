package storagebench

import (
	"bytes"
	"errors"
	"sort"
)

const (
	ChunkIndexPageSize = 4096
	chunkIndexEntrySize = 48
	chunkIndexFenceSize = 40
	chunkIndexEntriesPerPage = ChunkIndexPageSize / chunkIndexEntrySize
	chunkIndexFencesPerRoot = ChunkIndexPageSize / chunkIndexFenceSize
)

var ErrChunkIndexTooLarge = errors.New("chunk index exceeds single-root-page prototype limit")

// ChunkIndexEntry is a fixed-width content-ID to storage-location record.
type ChunkIndexEntry struct {
	ID           ChunkID
	Offset       uint64
	StoredLength uint32
	PlainLength  uint32
}

// ChunkIndexFence is the first content ID in one sorted leaf page.
type ChunkIndexFence struct {
	FirstID ChunkID
	Page    uint32
}

// ChunkIndex is an in-memory model of a sorted, paged on-disk chunk index.
// It accounts for one root/fence page and each distinct leaf page touched.
// It is not a durable B-tree or a protocol format.
type ChunkIndex struct {
	Entries []ChunkIndexEntry
	Fences  []ChunkIndexFence
}

type IndexLookupStats struct {
	IndexPagesRead uint64
	IndexBytesRead uint64
	RecordsExamined uint64
}

// BuildChunkIndex creates deterministic packed leaf pages. If storedLengths is
// nil, entries point to raw chunk bytes; otherwise every unique chunk must have
// an explicit stored length (for example, its compressed payload length).
func BuildChunkIndex(chunks []Chunk, storedLengths map[ChunkID]uint32) (ChunkIndex, error) {
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return ChunkIndex{}, err }
	ids := make([]ChunkID, 0, len(unique))
	for id := range unique { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	pageCount := (len(ids)+chunkIndexEntriesPerPage-1)/chunkIndexEntriesPerPage
	if pageCount > chunkIndexFencesPerRoot { return ChunkIndex{}, ErrChunkIndexTooLarge }
	index := ChunkIndex{
		Entries: make([]ChunkIndexEntry, 0, len(ids)),
		Fences: make([]ChunkIndexFence, 0, pageCount),
	}
	var offset uint64
	for i, id := range ids {
		if i%chunkIndexEntriesPerPage == 0 {
			index.Fences = append(index.Fences, ChunkIndexFence{FirstID: id, Page: uint32(i/chunkIndexEntriesPerPage)})
		}
		plainLength := uint32(len(unique[id]))
		storedLength := plainLength
		if storedLengths != nil {
			var ok bool
			storedLength, ok = storedLengths[id]
			if !ok { return ChunkIndex{}, ErrChunkMissing }
		}
		if uint64(storedLength) > ^uint64(0)-offset { return ChunkIndex{}, ErrManifestLength }
		index.Entries = append(index.Entries, ChunkIndexEntry{
			ID: id, Offset: offset, StoredLength: storedLength, PlainLength: plainLength,
		})
		offset += uint64(storedLength)
	}
	return index, nil
}

// LookupMany performs batched point lookups. The root/fence page is charged once
// per batch and each distinct leaf page once, modeling a cold batch read.
func (index ChunkIndex) LookupMany(ids []ChunkID) (map[ChunkID]ChunkIndexEntry, IndexLookupStats) {
	found := make(map[ChunkID]ChunkIndexEntry, len(ids))
	stats := IndexLookupStats{}
	if len(ids) == 0 || len(index.Fences) == 0 { return found, stats }
	stats.IndexPagesRead = 1
	stats.IndexBytesRead = ChunkIndexPageSize
	pages := make(map[uint32]struct{})
	seen := make(map[ChunkID]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; duplicate { continue }
		seen[id] = struct{}{}
		fence := sort.Search(len(index.Fences), func(i int) bool {
			return bytes.Compare(index.Fences[i].FirstID[:], id[:]) > 0
		}) - 1
		if fence < 0 { continue }
		page := index.Fences[fence].Page
		pages[page] = struct{}{}
		start := int(page)*chunkIndexEntriesPerPage
		end := start+chunkIndexEntriesPerPage
		if end > len(index.Entries) { end = len(index.Entries) }
		i := sort.Search(end-start, func(i int) bool {
			stats.RecordsExamined++
			return bytes.Compare(index.Entries[start+i].ID[:], id[:]) >= 0
		})
		if start+i < end && index.Entries[start+i].ID == id {
			found[id] = index.Entries[start+i]
		}
	}
	stats.IndexPagesRead += uint64(len(pages))
	stats.IndexBytesRead += uint64(len(pages))*ChunkIndexPageSize
	return found, stats
}
