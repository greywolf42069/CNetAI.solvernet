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
	chunkIndexPageHeaderSize = 16
	chunkIndexPageChecksumSize = 32
	chunkIndexPagePayloadSize = ChunkIndexPageSize - chunkIndexPageHeaderSize - chunkIndexPageChecksumSize
	chunkIndexEntriesPerPage = chunkIndexPagePayloadSize / chunkIndexEntrySize
	chunkIndexChildrenPerPage = chunkIndexPagePayloadSize / chunkIndexFenceSize
)

var ErrChunkIndexTooLarge = errors.New("chunk index exceeds page-ID or tree-depth limit")

// ChunkIndexEntry is a fixed-width content-ID to storage-location record.
type ChunkIndexEntry struct {
	ID           ChunkID
	Offset       uint64
	StoredLength uint32
	PlainLength  uint32
}

// ChunkIndexFence is the first content ID in a child page.
type ChunkIndexFence struct {
	FirstID ChunkID
	Page    uint32
}

// ChunkIndexPage is one 4 KiB internal or leaf page. Level zero pages contain
// chunk records; higher levels contain fences to lower-level pages.
type ChunkIndexPage struct {
	Level   uint8
	Fences  []ChunkIndexFence
	Entries []ChunkIndexEntry
}

// ChunkIndex is an in-memory model of a multi-level paged chunk index. RootFences
// are the top-level page; Pages contains internal and leaf pages. This is not a
// durable B-tree, crash-safe database, or protocol format.
type ChunkIndex struct {
	Entries    []ChunkIndexEntry
	RootFences []ChunkIndexFence
	RootLevel  uint8
	Pages      map[uint32]ChunkIndexPage
}

type IndexLookupStats struct {
	IndexPagesRead  uint64
	IndexBytesRead  uint64
	RecordsExamined uint64
}

// BuildChunkIndex creates deterministic packed leaf and internal pages. If
// storedLengths is nil, entries point to raw chunk bytes; otherwise every unique
// chunk must have an explicit stored length (for example, its DEFLATE payload).
func BuildChunkIndex(chunks []Chunk, storedLengths map[ChunkID]uint32) (ChunkIndex, error) {
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return ChunkIndex{}, err }
	ids := make([]ChunkID, 0, len(unique))
	for id := range unique { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	index := ChunkIndex{
		Entries: make([]ChunkIndexEntry, 0, len(ids)),
		Pages: make(map[uint32]ChunkIndexPage),
	}
	if len(ids) == 0 { return index, nil }

	var offset uint64
	for _, id := range ids {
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

	nextPageID := uint64(1)
	allocPage := func() (uint32, error) {
		if nextPageID > uint64(^uint32(0)) { return 0, ErrChunkIndexTooLarge }
		id := uint32(nextPageID)
		nextPageID++
		return id, nil
	}

	// Build leaf pages from the globally sorted record array.
	levelNodes := make([]ChunkIndexFence, 0, (len(ids)+chunkIndexEntriesPerPage-1)/chunkIndexEntriesPerPage)
	for start := 0; start < len(index.Entries); start += chunkIndexEntriesPerPage {
		end := start+chunkIndexEntriesPerPage
		if end > len(index.Entries) { end = len(index.Entries) }
		pageID, err := allocPage()
		if err != nil { return ChunkIndex{}, err }
		entries := append([]ChunkIndexEntry(nil), index.Entries[start:end]...)
		index.Pages[pageID] = ChunkIndexPage{Level: 0, Entries: entries}
		levelNodes = append(levelNodes, ChunkIndexFence{FirstID: entries[0].ID, Page: pageID})
	}

	// Add internal levels until the root can address the remaining pages.
	var level uint16 = 1
	for len(levelNodes) > chunkIndexChildrenPerPage {
		if level > 255 { return ChunkIndex{}, ErrChunkIndexTooLarge }
		nextLevel := make([]ChunkIndexFence, 0, (len(levelNodes)+chunkIndexChildrenPerPage-1)/chunkIndexChildrenPerPage)
		for start := 0; start < len(levelNodes); start += chunkIndexChildrenPerPage {
			end := start+chunkIndexChildrenPerPage
			if end > len(levelNodes) { end = len(levelNodes) }
			pageID, err := allocPage()
			if err != nil { return ChunkIndex{}, err }
			fences := append([]ChunkIndexFence(nil), levelNodes[start:end]...)
			index.Pages[pageID] = ChunkIndexPage{Level: uint8(level), Fences: fences}
			nextLevel = append(nextLevel, ChunkIndexFence{FirstID: fences[0].FirstID, Page: pageID})
		}
		levelNodes = nextLevel
		level++
	}
	if level > 255 { return ChunkIndex{}, ErrChunkIndexTooLarge }
	index.RootFences = levelNodes
	index.RootLevel = uint8(level)
	return index, nil
}

// LookupMany performs batched point lookups. The root/fence page is charged once
// per batch and each distinct internal/leaf page touched once.
func (index ChunkIndex) LookupMany(ids []ChunkID) (map[ChunkID]ChunkIndexEntry, IndexLookupStats) {
	found := make(map[ChunkID]ChunkIndexEntry, len(ids))
	stats := IndexLookupStats{}
	if len(ids) == 0 || len(index.RootFences) == 0 { return found, stats }
	stats.IndexPagesRead = 1 // root/fence page
	stats.IndexBytesRead = ChunkIndexPageSize
	pages := make(map[uint32]struct{})
	seen := make(map[ChunkID]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; duplicate { continue }
		seen[id] = struct{}{}
		fence := findChunkFence(index.RootFences, id, &stats)
		if fence < 0 { continue }
		pageID := index.RootFences[fence].Page
		for {
			page, ok := index.Pages[pageID]
			if !ok { break }
			pages[pageID] = struct{}{}
			if page.Level == 0 {
				entry := sort.Search(len(page.Entries), func(i int) bool {
					stats.RecordsExamined++
					return bytes.Compare(page.Entries[i].ID[:], id[:]) >= 0
				})
				if entry < len(page.Entries) && page.Entries[entry].ID == id {
					found[id] = page.Entries[entry]
				}
				break
			}
			child := findChunkFence(page.Fences, id, &stats)
			if child < 0 { break }
			pageID = page.Fences[child].Page
		}
	}
	stats.IndexPagesRead += uint64(len(pages))
	stats.IndexBytesRead += uint64(len(pages))*ChunkIndexPageSize
	return found, stats
}

func findChunkFence(fences []ChunkIndexFence, id ChunkID, stats *IndexLookupStats) int {
	i := sort.Search(len(fences), func(i int) bool {
		stats.RecordsExamined++
		return bytes.Compare(fences[i].FirstID[:], id[:]) > 0
	})-1
	return i
}
