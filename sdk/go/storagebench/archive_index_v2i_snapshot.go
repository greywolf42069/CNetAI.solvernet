package storagebench

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var ErrArchiveIndexV2ISnapshotClosed = errors.New("V2I archive snapshot is closed")

const archiveIndexV2IPageCacheCapacity = 128

type archiveIndexV2IPageCacheEntry struct {
	id ArchiveIndexV2IPageID
	page ArchiveIndexV2IPage
}

type ArchiveIndexV2ISnapshot struct {
	Generation string
	manifest ArchiveIndexV2IGenerationManifest
	dictionary ArchiveIndexV2IPackDictionary
	tree ArchiveIndexV2ITree
	baseDir string
	archive *ArchivePackV2Snapshot
	lease *os.File
	closed bool
	mu sync.RWMutex
	cacheMu sync.Mutex
	pageCache map[ArchiveIndexV2IPageID]*list.Element
	pageLRU *list.List
}

// OpenArchiveIndexV2ISnapshot opens the V2I view of the current V2 generation.
// V3 uses the single V2 generation lease and the root/dictionary embedded in
// its manifest; legacy v2 uses the historical separate V2I lease. Both paths
// stream full-tree validation and keep only bounded page caches for reads.
func OpenArchiveIndexV2ISnapshot(baseDir string) (*ArchiveIndexV2ISnapshot, error) {
	archive, err := OpenArchivePackV2Snapshot(baseDir)
	if err != nil {
		return nil, err
	}
	if archive.v3Manifest != nil {
		manifest := ArchiveIndexV2IGenerationManifest{
			Root: archive.v3Manifest.Root, DictionaryHash: archive.v3Manifest.DictionaryHash,
			DictionarySize: archive.v3Manifest.DictionarySize, EntryCount: archive.v3Manifest.EntryCount,
			PageCount: archive.v3Manifest.PageCount, Depth: archive.v3Manifest.Depth,
		}
		tree := ArchiveIndexV2ITree{Root: manifest.Root, EntryCount: manifest.EntryCount, Depth: manifest.Depth}
		return &ArchiveIndexV2ISnapshot{
			Generation: archive.Generation, manifest: manifest, dictionary: archive.v3Dictionary,
			tree: tree, baseDir: baseDir, archive: archive,
			pageCache: make(map[ArchiveIndexV2IPageID]*list.Element), pageLRU: list.New(),
		}, nil
	}
	unlock, err := acquireChunkArchiveReadLock(baseDir)
	if err != nil {
		_ = archive.Close()
		return nil, err
	}
	lease := (*os.File)(nil)
	fail := func(cause error) (*ArchiveIndexV2ISnapshot, error) {
		if lease != nil {
			_ = releaseChunkArchiveLock(lease)
		}
		_ = unlock()
		_ = archive.Close()
		return nil, cause
	}
	head, err := readArchiveIndexV2IHead(baseDir)
	if err != nil {
		return fail(err)
	}
	generation := hex.EncodeToString(head.Generation[:])
	lease, err = acquireChunkArchiveGenerationLease(baseDir, "v2i-"+generation, false, false)
	if err != nil {
		return fail(err)
	}
	generationDir := archiveIndexV2IGenerationPath(baseDir, head.Generation)
	if err := validateArchiveV2Directory(generationDir); err != nil {
		return fail(err)
	}
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(generationDir, "manifest.bin"))
	if err != nil {
		return fail(err)
	}
	if sha256.Sum256(manifestBytes) != head.ManifestHash {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	manifest, id, err := DecodeArchiveIndexV2IGenerationManifest(manifestBytes)
	if err != nil || id != head.Generation {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	if archive.Generation != hex.EncodeToString(manifest.ArchiveGeneration[:]) {
		return fail(ErrArchiveIndexV2IConflict)
	}
	dictionariesDir := filepath.Join(baseDir, archiveIndexV2IDictionaryDirectory)
	if err := validateArchiveV2Directory(dictionariesDir); err != nil {
		return fail(err)
	}
	dictionaryPath := archiveIndexV2IDictionaryPath(baseDir, manifest.DictionaryHash)
	dictionaryBytes, err := readArchiveV2RegularFile(dictionaryPath)
	if err != nil {
		return fail(err)
	}
	if uint64(len(dictionaryBytes)) != manifest.DictionarySize || sha256.Sum256(dictionaryBytes) != manifest.DictionaryHash || len(dictionaryBytes) < 48 {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	maxPacks := uint32((len(dictionaryBytes) - 48) / 32)
	dictionary, err := DecodeArchiveIndexV2IPackDictionary(dictionaryBytes, maxPacks)
	if err != nil {
		return fail(err)
	}
	if uint64(archive.LocationCount()) != manifest.EntryCount {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	locationIndex := 0
	tree, _, err := validateArchiveIndexV2ITreeFromDisk(baseDir, manifest, uint32(len(dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
		if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) || locationIndex >= len(archive.locations) {
			return ErrArchiveIndexV2I
		}
		entry := archive.locations[locationIndex]
		want := ArchivePackLocation{
			PackID: dictionary.PackIDs[leaf.PackIndex],
			Offset: leaf.Offset,
			StoredLength: leaf.StoredLength,
			PlainLength: leaf.PlainLength,
		}
		if entry.ID != leaf.ID || entry.Location != want {
			return ErrArchiveIndexV2IGeneration
		}
		locationIndex++
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if locationIndex != len(archive.locations) {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	if tree.EntryCount != manifest.EntryCount || tree.Depth != manifest.Depth ||
		tree.LeafPageCount+tree.InternalPageCount != manifest.PageCount {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	if err := unlock(); err != nil {
		_ = releaseChunkArchiveLock(lease)
		_ = archive.Close()
		return nil, err
	}
	return &ArchiveIndexV2ISnapshot{
		Generation: generation,
		manifest: manifest,
		dictionary: dictionary,
		tree: tree,
		baseDir: baseDir,
		archive: archive,
		lease: lease,
		pageCache: make(map[ArchiveIndexV2IPageID]*list.Element),
		pageLRU: list.New(),
	}, nil
}

func (s *ArchiveIndexV2ISnapshot) loadPage(id ArchiveIndexV2IPageID) (ArchiveIndexV2IPage, error) {
	s.cacheMu.Lock()
	if element, ok := s.pageCache[id]; ok {
		s.pageLRU.MoveToFront(element)
		page := element.Value.(archiveIndexV2IPageCacheEntry).page
		s.cacheMu.Unlock()
		return page, nil
	}
	s.cacheMu.Unlock()

	_, page, err := ReadArchiveIndexV2IPage(s.baseDir, id)
	if err != nil {
		return ArchiveIndexV2IPage{}, err
	}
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

func (s *ArchiveIndexV2ISnapshot) LocationCount() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return 0
	}
	return int(s.manifest.EntryCount)
}

// Lookup returns one validated leaf from the disk-backed page tree. Pages are
// loaded on demand and held in a bounded LRU cache.
func (s *ArchiveIndexV2ISnapshot) Lookup(id ChunkID) (ArchiveIndexV2ILeaf, error) {
	if s == nil {
		return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ISnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ISnapshotClosed
	}
	return LookupArchiveIndexV2IPageReader(s.tree.Root, id, s.loadPage)
}

// ReadChunks uses V2I point lookups to validate the selected location records,
// then performs content-ID-checked positional reads through the pinned V2 pack
// snapshot. Missing IDs and dictionary mismatches fail closed.
func (s *ArchiveIndexV2ISnapshot) ReadChunks(ids []ChunkID) (map[ChunkID][]byte, uint64, error) {
	if s == nil {
		return nil, 0, ErrArchiveIndexV2ISnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return nil, 0, ErrArchiveIndexV2ISnapshotClosed
	}
	unique := uniqueChunkIDs(ids)
	if s.archive.v3Manifest != nil {
		// The V3 archive snapshot resolves locations through this same tree.
		// Delegate once so each requested ID traverses the V3 index only once.
		data, bytesRead, err := s.archive.ReadChunks(unique)
		if errors.Is(err, ErrChunkMissing) {
			return nil, bytesRead, ErrArchiveIndexV2IMissing
		}
		return data, bytesRead, err
	}
	// Legacy two-HEAD snapshots keep the historical per-read cross-check:
	// the separately committed V2I leaf must still agree with V2 flat refs.
	for _, id := range unique {
		leaf, err := LookupArchiveIndexV2IPageReader(s.tree.Root, id, s.loadPage)
		if errors.Is(err, ErrArchiveIndexV2IMissing) { return nil, 0, err }
		if err != nil { return nil, 0, err }
		if uint64(leaf.PackIndex) >= uint64(len(s.dictionary.PackIDs)) { return nil, 0, ErrArchiveIndexV2I }
		location, ok := s.archive.LookupLocation(id)
		want := ArchivePackLocation{
			PackID: s.dictionary.PackIDs[leaf.PackIndex], Offset: leaf.Offset,
			StoredLength: leaf.StoredLength, PlainLength: leaf.PlainLength,
		}
		if !ok || location != want { return nil, 0, ErrArchiveIndexV2IGeneration }
	}
	return s.archive.ReadChunks(unique)
}

func (s *ArchiveIndexV2ISnapshot) FullAudit() error {
	if s == nil {
		return ErrArchiveIndexV2ISnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ErrArchiveIndexV2ISnapshotClosed
	}
	if s.archive != nil && s.archive.v3Manifest != nil {
		return s.archive.FullAudit()
	}
	locationIndex := 0
	tree, _, err := validateArchiveIndexV2ITreeFromDisk(s.baseDir, s.manifest, uint32(len(s.dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
		if uint64(leaf.PackIndex) >= uint64(len(s.dictionary.PackIDs)) || locationIndex >= len(s.archive.locations) {
			return ErrArchiveIndexV2I
		}
		entry := s.archive.locations[locationIndex]
		want := ArchivePackLocation{
			PackID: s.dictionary.PackIDs[leaf.PackIndex],
			Offset: leaf.Offset,
			StoredLength: leaf.StoredLength,
			PlainLength: leaf.PlainLength,
		}
		if entry.ID != leaf.ID || entry.Location != want {
			return ErrArchiveIndexV2IGeneration
		}
		locationIndex++
		return nil
	})
	if err != nil {
		return err
	}
	if locationIndex != len(s.archive.locations) {
		return ErrArchiveIndexV2IGeneration
	}
	if tree.EntryCount != s.manifest.EntryCount || tree.Depth != s.manifest.Depth ||
		tree.LeafPageCount+tree.InternalPageCount != s.manifest.PageCount {
		return ErrArchiveIndexV2IGeneration
	}
	return s.archive.FullAudit()
}

func (s *ArchiveIndexV2ISnapshot) Close() error {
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
	if s.archive != nil {
		if err := s.archive.Close(); err != nil {
			first = err
		}
	}
	if s.lease != nil {
		if err := releaseChunkArchiveLock(s.lease); err != nil && first == nil {
			first = err
		}
	}
	return first
}
