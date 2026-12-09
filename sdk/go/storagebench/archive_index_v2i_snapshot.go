package storagebench

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

var ErrArchiveIndexV2ISnapshotClosed = errors.New("V2I archive snapshot is closed")

type ArchiveIndexV2ISnapshot struct {
	Generation string
	manifest ArchiveIndexV2IGenerationManifest
	dictionary ArchiveIndexV2IPackDictionary
	tree ArchiveIndexV2ITree
	archive *ArchivePackV2Snapshot
	lease *os.File
	closed bool
	mu sync.RWMutex
}

// OpenArchiveIndexV2ISnapshot opens matching V2 payload and V2I metadata
// generations. It pins the V2 payload snapshot first, then acquires the V2I
// generation lease under the shared publication lock before reading metadata.
func OpenArchiveIndexV2ISnapshot(baseDir string) (*ArchiveIndexV2ISnapshot, error) {
	archive, err := OpenArchivePackV2Snapshot(baseDir)
	if err != nil {
		return nil, err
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
	tree, err := loadArchiveIndexV2ITreeFromDisk(baseDir, manifest)
	if err != nil {
		return fail(err)
	}
	if err := ValidateArchiveIndexV2ITree(tree, uint32(len(dictionary.PackIDs))); err != nil {
		return fail(err)
	}
	if tree.EntryCount != manifest.EntryCount || uint64(len(tree.Pages)) != manifest.PageCount || tree.Depth != manifest.Depth {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	if uint64(len(archive.locations)) != manifest.EntryCount {
		return fail(ErrArchiveIndexV2IGeneration)
	}
	for _, encoded := range tree.Pages {
		page, _, decodeErr := DecodeArchiveIndexV2IPage(encoded)
		if decodeErr != nil {
			return fail(decodeErr)
		}
		if page.Level != 0 {
			continue
		}
		for _, leaf := range page.Leaves {
			if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) {
				return fail(ErrArchiveIndexV2I)
			}
			location, ok := archive.locations[leaf.ID]
			want := ArchivePackLocation{
				PackID: dictionary.PackIDs[leaf.PackIndex],
				Offset: leaf.Offset,
				StoredLength: leaf.StoredLength,
				PlainLength: leaf.PlainLength,
			}
			if !ok || location != want {
				return fail(ErrArchiveIndexV2IGeneration)
			}
		}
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
		archive: archive,
		lease: lease,
	}, nil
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

// Lookup returns one validated leaf from the already full-tree-validated
// snapshot. The returned leaf is a value copy and cannot mutate the snapshot.
func (s *ArchiveIndexV2ISnapshot) Lookup(id ChunkID) (ArchiveIndexV2ILeaf, error) {
	if s == nil {
		return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ISnapshotClosed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return ArchiveIndexV2ILeaf{}, ErrArchiveIndexV2ISnapshotClosed
	}
	return LookupArchiveIndexV2ITree(s.tree.Root, s.tree.Pages, id)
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
	for _, id := range unique {
		leaf, err := LookupArchiveIndexV2ITree(s.tree.Root, s.tree.Pages, id)
		if err != nil {
			return nil, 0, err
		}
		if uint64(leaf.PackIndex) >= uint64(len(s.dictionary.PackIDs)) {
			return nil, 0, ErrArchiveIndexV2I
		}
		location, ok := s.archive.locations[id]
		want := ArchivePackLocation{
			PackID: s.dictionary.PackIDs[leaf.PackIndex],
			Offset: leaf.Offset,
			StoredLength: leaf.StoredLength,
			PlainLength: leaf.PlainLength,
		}
		if !ok || location != want {
			return nil, 0, ErrArchiveIndexV2IGeneration
		}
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
	if err := ValidateArchiveIndexV2ITree(s.tree, uint32(len(s.dictionary.PackIDs))); err != nil {
		return err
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
