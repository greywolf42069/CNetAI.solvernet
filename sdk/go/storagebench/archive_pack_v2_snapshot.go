package storagebench

import (
	"bytes"
	"container/list"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sort"
	"path/filepath"
	"sync"
)

var ErrArchivePackV2SnapshotClosed = errors.New("shared archive v2 snapshot is closed")

type ArchivePackV2Snapshot struct {
	Generation string
	locations []ArchivePackV2LocationEntry
	v3Manifest *ArchiveGenerationV2ManifestV3
	v3Dictionary ArchiveIndexV2IPackDictionary
	baseDir string
	packs map[ArchivePackID]*os.File
	lease *os.File
	closed bool
	mu sync.RWMutex
	cacheMu sync.Mutex
	pageCache map[ArchiveIndexV2IPageID]*list.Element
	pageLRU *list.List
}

// OpenArchivePackV2Snapshot resolves V2 HEAD, acquires a generation lease, and
// opens every referenced pack descriptor while holding the shared publication
// lock. Legacy v2 snapshots retain compact sorted location entries; v3 snapshots
// stream-validate the V2I tree and resolve locations through a bounded page cache.
func OpenArchivePackV2Snapshot(baseDir string) (*ArchivePackV2Snapshot, error) {
	unlock, err := acquireChunkArchiveReadLock(baseDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	metadata, err := loadArchiveGenerationV2SnapshotEntries(baseDir)
	if err != nil {
		return nil, err
	}
	generation := hex.EncodeToString(metadata.Generation[:])
	lease, err := acquireChunkArchiveGenerationLease(baseDir, "v2-"+generation, false, false)
	if err != nil {
		return nil, err
	}
	snapshot := &ArchivePackV2Snapshot{
		Generation: generation,
		locations: metadata.Locations,
		v3Manifest: metadata.V3Manifest,
		v3Dictionary: metadata.Dictionary,
		baseDir: baseDir,
		packs: make(map[ArchivePackID]*os.File),
		lease: lease,
		pageCache: make(map[ArchiveIndexV2IPageID]*list.Element),
		pageLRU: list.New(),
	}
	fail := func(cause error) (*ArchivePackV2Snapshot, error) {
		for _, file := range snapshot.packs {
			_ = file.Close()
		}
		_ = releaseChunkArchiveLock(lease)
		return nil, cause
	}
	packsDir := filepath.Join(baseDir, "packs")
	packIDs := make(map[ArchivePackID]struct{})
	if metadata.V3Manifest != nil {
		for _, packID := range metadata.PackIDs { packIDs[packID] = struct{}{} }
	} else {
		for _, entry := range metadata.Locations { packIDs[entry.Location.PackID] = struct{}{} }
	}
	if len(packIDs) > 0 {
		if err := validateArchiveV2Directory(packsDir); err != nil {
			return fail(err)
		}
	}
	packSizes := make(map[ArchivePackID]uint64, len(packIDs))
	for packID := range packIDs {
		name := hex.EncodeToString(packID[:]) + ".dat"
		path := filepath.Join(packsDir, name)
		file, err := openChunkArchiveRegularFile(path)
		if err != nil {
			return fail(err)
		}
		info, err := file.Stat()
		if err != nil {
			_ = file.Close()
			return fail(err)
		}
		if !info.Mode().IsRegular() {
			_ = file.Close()
			return fail(ErrArchivePackV2)
		}
		snapshot.packs[packID] = file
		packSizes[packID] = uint64(info.Size())
	}
	if metadata.V3Manifest == nil {
		lastEnds := make(map[ArchivePackID]uint64, len(packIDs))
		for _, entry := range metadata.Locations {
			location := entry.Location
			packSize, ok := packSizes[location.PackID]
			if !ok || location.StoredLength == 0 || location.StoredLength != location.PlainLength ||
				location.Offset < lastEnds[location.PackID] || location.Offset > packSize ||
				uint64(location.StoredLength) > packSize-location.Offset {
				return fail(ErrArchivePackV2)
			}
			lastEnds[location.PackID] = location.Offset + uint64(location.StoredLength)
		}
	}
	return snapshot, nil
}

func (s *ArchivePackV2Snapshot) loadV3Page(id ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error) {
	s.cacheMu.Lock()
	if element, ok := s.pageCache[id]; ok {
		s.pageLRU.MoveToFront(element)
		page := element.Value.(archiveIndexV2IPageCacheEntry).page
		s.cacheMu.Unlock()
		return page, nil
	}
	s.cacheMu.Unlock()
	_, page, err := ReadArchiveIndexV2IPage(s.baseDir, id)
	if err != nil { return ArchiveIndexV2IPage{}, err }
	s.cacheMu.Lock()
	if element, ok := s.pageCache[id]; ok {
		s.pageLRU.MoveToFront(element)
		page = element.Value.(archiveIndexV2IPageCacheEntry).page
		s.cacheMu.Unlock()
		return page, nil
	}
	element := s.pageLRU.PushFront(archiveIndexV2IPageCacheEntry{id: id, page: page})
	s.pageCache[id] = element
	if s.pageLRU.Len() > archiveIndexV2IPageCacheCapacity {
		oldest := s.pageLRU.Back()
		entry := oldest.Value.(archiveIndexV2IPageCacheEntry)
		delete(s.pageCache, entry.id)
		s.pageLRU.Remove(oldest)
	}
	s.cacheMu.Unlock()
	return page, nil
}

func (s *ArchivePackV2Snapshot) lookupLocationWithErrorLocked(id ChunkID) (ArchivePackLocation, bool, error) {
	if s.v3Manifest != nil {
		leaf, err := LookupArchiveIndexV2IPageReader(s.v3Manifest.Root, id, s.loadV3Page)
		if errors.Is(err, ErrArchiveIndexV2IMissing) { return ArchivePackLocation{}, false, nil }
		if err != nil { return ArchivePackLocation{}, false, err }
		if uint64(leaf.PackIndex) >= uint64(len(s.v3Dictionary.PackIDs)) { return ArchivePackLocation{}, false, ErrArchiveIndexV2I }
		return ArchivePackLocation{PackID:s.v3Dictionary.PackIDs[leaf.PackIndex], Offset:leaf.Offset, StoredLength:leaf.StoredLength, PlainLength:leaf.PlainLength}, true, nil
	}
	i := sort.Search(len(s.locations), func(i int) bool { return bytes.Compare(s.locations[i].ID[:], id[:]) >= 0 })
	if i == len(s.locations) || s.locations[i].ID != id { return ArchivePackLocation{}, false, nil }
	return s.locations[i].Location, true, nil
}

func (s *ArchivePackV2Snapshot) lookupLocationLocked(id ChunkID) (ArchivePackLocation, bool) {
	location, ok, _ := s.lookupLocationWithErrorLocked(id)
	return location, ok
}

// LookupLocation returns a copy of one immutable V2 location record.
func (s *ArchivePackV2Snapshot) LookupLocation(id ChunkID) (ArchivePackLocation, bool) {
	if s == nil {
		return ArchivePackLocation{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ArchivePackLocation{}, false
	}
	return s.lookupLocationLocked(id)
}

// LocationCount returns the number of chunk IDs in this immutable snapshot.
func (s *ArchivePackV2Snapshot) LocationCount() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return 0
	}
	if s.v3Manifest != nil { return int(s.v3Manifest.EntryCount) }
	return len(s.locations)
}

// ReadChunks verifies selected records by content ID through already-open pack
// descriptors. It does not reopen paths and remains safe while the generation
// lease pins every referenced pack against pack-aware GC.
func (s *ArchivePackV2Snapshot) ReadChunks(ids []ChunkID) (map[ChunkID][]byte, uint64, error) {
	if s == nil {
		return nil, 0, ErrArchivePackV2SnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, 0, ErrArchivePackV2SnapshotClosed
	}
	unique := uniqueChunkIDs(ids)
	out := make(map[ChunkID][]byte, len(unique))
	var bytesRead uint64
	for _, id := range unique {
		location, ok, lookupErr := s.lookupLocationWithErrorLocked(id)
		if lookupErr != nil { return nil, bytesRead, lookupErr }
		if !ok { return nil, bytesRead, ErrChunkMissing }
		file := s.packs[location.PackID]
		if file == nil || location.Offset > uint64(^uint64(0)>>1) ||
			uint64(location.StoredLength) > uint64(int(^uint(0)>>1)) ||
			uint64(location.StoredLength) > ^uint64(0)-location.Offset {
			return nil, bytesRead, ErrArchivePackV2
		}
		data := make([]byte, int(location.StoredLength))
		n, err := file.ReadAt(data, int64(location.Offset))
		if err != nil && err != io.EOF {
			return nil, bytesRead, err
		}
		if n != len(data) {
			return nil, bytesRead, io.ErrUnexpectedEOF
		}
		if chunkID(data) != id {
			return nil, bytesRead, ErrChunkHashMismatch
		}
		out[id] = data
		bytesRead += uint64(n)
	}
	return out, bytesRead, nil
}

// PredecessorCandidates reads only IDs from incoming chunks that already
// exist in this leased generation and returns byte-verified reuse candidates.
func (s *ArchivePackV2Snapshot) PredecessorCandidates(chunks []Chunk) (map[ChunkID]ArchivePackCandidate, error) {
	if s == nil {
		return nil, ErrArchivePackV2SnapshotClosed
	}
	s.mu.RLock()
	if s.closed {
		s.mu.RUnlock()
		return nil, ErrArchivePackV2SnapshotClosed
	}
	ids := make([]ChunkID, 0, len(chunks))
	for _, chunk := range chunks {
		_, ok, lookupErr := s.lookupLocationWithErrorLocked(chunk.ID)
		if lookupErr != nil { s.mu.RUnlock(); return nil, lookupErr }
		if ok { ids = append(ids, chunk.ID) }
	}
	s.mu.RUnlock()
	unique := uniqueChunkIDs(ids)
	data, _, err := s.ReadChunks(unique)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, ErrArchivePackV2SnapshotClosed
	}
	candidates := make(map[ChunkID]ArchivePackCandidate, len(data))
	for id, chunkBytes := range data {
		location, ok, lookupErr := s.lookupLocationWithErrorLocked(id)
		if lookupErr != nil { return nil, lookupErr }
		if !ok { return nil, ErrArchivePackV2 }
		candidates[id] = ArchivePackCandidate{
			Location: location,
			Data: append([]byte(nil), chunkBytes...),
		}
	}
	return candidates, nil
}

// FullAudit hashes every referenced pack against its complete pack-local
// inventory sidecar. Selected reads remain cheaper and verify only requested chunks.
func (s *ArchivePackV2Snapshot) FullAudit() error {
	if s == nil {
		return ErrArchivePackV2SnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrArchivePackV2SnapshotClosed
	}
	if s.v3Manifest != nil {
		sidecars := make(map[ArchivePackID]map[ChunkID]ArchivePackLocation, len(s.packs))
		for packID, file := range s.packs {
			info, err := file.Stat()
			if err != nil { return err }
			pack, err := io.ReadAll(io.NewSectionReader(file, 0, info.Size()))
			if err != nil { return err }
			path := filepath.Join(filepath.Dir(file.Name()), hex.EncodeToString(packID[:])+".dat.refs")
			refs, err := readArchiveV2RegularFile(path)
			if err != nil { return err }
			locations, err := DecodeArchivePackV2Locations(refs, uint32(len(refs)/archivePackV2LocationSize))
			if err != nil { return err }
			if err := VerifyArchivePackV2(packID, pack, locations); err != nil { return err }
			sidecars[packID] = locations
		}
		manifest := ArchiveIndexV2IGenerationManifest{
			Root: s.v3Manifest.Root, DictionaryHash: s.v3Manifest.DictionaryHash,
			DictionarySize: s.v3Manifest.DictionarySize, EntryCount: s.v3Manifest.EntryCount,
			PageCount: s.v3Manifest.PageCount, Depth: s.v3Manifest.Depth,
		}
		_, _, err := validateArchiveIndexV2ITreeFromDisk(s.baseDir, manifest, uint32(len(s.v3Dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
			if uint64(leaf.PackIndex) >= uint64(len(s.v3Dictionary.PackIDs)) { return ErrArchiveIndexV2I }
			packID := s.v3Dictionary.PackIDs[leaf.PackIndex]
			want := ArchivePackLocation{PackID:packID, Offset:leaf.Offset, StoredLength:leaf.StoredLength, PlainLength:leaf.PlainLength}
			if got, ok := sidecars[packID][leaf.ID]; !ok || got != want { return ErrArchivePackV2 }
			return nil
		})
		return err
	}
	for packID, file := range s.packs {
		info, err := file.Stat()
		if err != nil {
			return err
		}
		pack, err := io.ReadAll(io.NewSectionReader(file, 0, info.Size()))
		if err != nil {
			return err
		}
		path := filepath.Join(filepath.Dir(file.Name()), hex.EncodeToString(packID[:])+".dat.refs")
		refs, err := readArchiveV2RegularFile(path)
		if err != nil {
			return err
		}
		locations, err := DecodeArchivePackV2Locations(refs, uint32(len(refs)/archivePackV2LocationSize))
		if err != nil {
			return err
		}
		if err := VerifyArchivePackV2(packID, pack, locations); err != nil {
			return err
		}
		for _, entry := range s.locations {
			if entry.Location.PackID == packID && locations[entry.ID] != entry.Location {
				return ErrArchivePackV2
			}
		}
	}
	return nil
}

// Close closes all pinned pack descriptors and releases the generation lease.
// It is safe to call more than once.
func (s *ArchivePackV2Snapshot) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	s.cacheMu.Lock()
	s.pageCache = nil
	s.pageLRU = nil
	s.cacheMu.Unlock()
	var first error
	for _, file := range s.packs {
		if err := file.Close(); err != nil && first == nil {
			first = err
		}
	}
	if err := releaseChunkArchiveLock(s.lease); err != nil && first == nil {
		first = err
	}
	return first
}

// validateArchivePackV2GenerationEntries validates the read-path subset
// without loading the pack-local GC sidecar. Generation references are sorted
// by ChunkID, and pack construction assigns monotonically increasing offsets
// in that same order. FullAudit and pack-aware GC validate the complete sidecar.
func validateArchivePackV2GenerationEntries(packID ArchivePackID, locations []ArchivePackV2LocationEntry, packSize uint64) error {
	if packID == (ArchivePackID{}) {
		return ErrArchivePackV2
	}
	var lastEnd uint64
	found := false
	for _, entry := range locations {
		location := entry.Location
		if location.PackID != packID {
			continue
		}
		if location.StoredLength == 0 || location.StoredLength != location.PlainLength ||
			location.Offset < lastEnd || location.Offset > packSize ||
			uint64(location.StoredLength) > packSize-location.Offset {
			return ErrArchivePackV2
		}
		lastEnd = location.Offset + uint64(location.StoredLength)
		found = true
	}
	if !found {
		return ErrArchivePackV2
	}
	return nil
}

func validateArchivePackV2LayoutEntries(packID ArchivePackID, locations []ArchivePackV2LocationEntry, packSize uint64) error {
	if len(locations) == 0 || packID == (ArchivePackID{}) {
		return ErrArchivePackV2
	}
	var expected uint64
	for _, entry := range locations {
		location := entry.Location
		if location.PackID != packID || location.Offset != expected || location.StoredLength == 0 ||
			location.StoredLength != location.PlainLength || uint64(location.StoredLength) > ^uint64(0)-expected {
			return ErrArchivePackV2
		}
		expected += uint64(location.StoredLength)
	}
	if expected != packSize {
		return ErrArchivePackV2
	}
	return nil
}

func validateArchivePackV2Layout(packID ArchivePackID, locations map[ChunkID]ArchivePackLocation, packSize uint64) error {
	ids := make([]ChunkID, 0, len(locations))
	for id, location := range locations {
		if location.PackID == packID {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || packID == (ArchivePackID{}) {
		return ErrArchivePackV2
	}
	sortChunkIDs(ids)
	entries := make([]ArchivePackV2LocationEntry, 0, len(ids))
	for _, id := range ids {
		entries = append(entries, ArchivePackV2LocationEntry{ID: id, Location: locations[id]})
	}
	return validateArchivePackV2LayoutEntries(packID, entries, packSize)
}

func sortChunkIDs(ids []ChunkID) {
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
}
