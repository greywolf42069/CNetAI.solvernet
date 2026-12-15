package storagebench

import (
	"errors"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ChunkArchiveSnapshot pins one immutable generation for the lifetime of the
// handle. Call Close when finished; process death also releases the kernel
// lease. Index is an immutable decoded snapshot owned by this handle.
type ChunkArchiveSnapshot struct {
	Index ChunkIndex
	Generation string
	payload *os.File
	lease *os.File
	closed bool
	mu sync.RWMutex
}

// OpenChunkArchiveSnapshot resolves ARCHIVE_HEAD and acquires a shared
// generation lease while holding the shared publication lock. This lock order
// closes the HEAD-resolution/GC race: GC cannot remove the generation between
// resolving HEAD and acquiring its lease.
func OpenChunkArchiveSnapshot(baseDir string) (*ChunkArchiveSnapshot, error) {
	unlock, err := acquireChunkArchiveReadLock(baseDir)
	if err != nil { return nil, err }
	defer unlock()
	index, payloadPath, generation, err := LoadChunkArchiveSnapshotMetadata(baseDir)
	if err != nil { return nil, err }
	lease, err := acquireChunkArchiveGenerationLease(baseDir, generation, false, false)
	if err != nil { return nil, err }
	payload, err := os.Open(payloadPath)
	if err != nil { _ = releaseChunkArchiveLock(lease); return nil, err }
	info, err := payload.Stat()
	if err != nil { _ = payload.Close(); _ = releaseChunkArchiveLock(lease); return nil, err }
	if !info.Mode().IsRegular() {
		_ = payload.Close(); _ = releaseChunkArchiveLock(lease)
		return nil, ErrChunkArchiveGeneration
	}
	return &ChunkArchiveSnapshot{Index:index, Generation:generation, payload:payload, lease:lease}, nil
}

// Close releases the generation lease and payload descriptor. It is safe to
// call more than once.
func (s *ChunkArchiveSnapshot) Close() error {
	if s == nil { return nil }
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed { return nil }
	s.closed = true
	var payloadErr, leaseErr error
	if s.payload != nil { payloadErr = s.payload.Close() }
	if s.lease != nil { leaseErr = releaseChunkArchiveLock(s.lease) }
	if payloadErr != nil { return payloadErr }
	return leaseErr
}

// ReadChunks performs verified positional reads through the already-open,
// leased payload descriptor. It never reopens a path that GC could unlink.
func (s *ChunkArchiveSnapshot) ReadChunks(ids []ChunkID) (map[ChunkID][]byte, IndexLookupStats, uint64, error) {
	if s == nil { return nil, IndexLookupStats{}, 0, errors.New("chunk archive snapshot is closed") }
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed || s.payload == nil { return nil, IndexLookupStats{}, 0, errors.New("chunk archive snapshot is closed") }
	unique := uniqueChunkIDs(ids)
	entries, stats := s.Index.LookupMany(unique)
	if len(entries) != len(unique) { return nil, stats, 0, ErrChunkMissing }
	out := make(map[ChunkID][]byte, len(entries))
	var bytesRead uint64
	for _, id := range unique {
		entry := entries[id]
		if entry.Offset > uint64(^uint64(0)>>1) || uint64(entry.StoredLength) > uint64(int(^uint(0)>>1)) || entry.StoredLength != entry.PlainLength {
			return nil, stats, bytesRead, ErrChunkArchiveGeneration
		}
		data := make([]byte, int(entry.StoredLength))
		n, err := s.payload.ReadAt(data, int64(entry.Offset))
		if err != nil && err != io.EOF { return nil, stats, bytesRead, err }
		if n != len(data) { return nil, stats, bytesRead, io.ErrUnexpectedEOF }
		if chunkID(data) != id { return nil, stats, bytesRead, ErrChunkHashMismatch }
		out[id] = data
		bytesRead += uint64(n)
	}
	return out, stats, bytesRead, nil
}

// PruneLeasedChunkArchiveGenerations performs online-safe generation GC.
// The exclusive publication lock prevents new readers from entering the
// HEAD-to-lease critical section. A generation is removed only if its
// exclusive lease can be acquired non-blockingly; active readers pin it.
func PruneLeasedChunkArchiveGenerations(baseDir string, keepGenerations int) ([]string, error) {
	if keepGenerations < 1 { return nil, errors.New("keepGenerations must be at least one") }
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil { return nil, err }
	defer unlock()
	_, _, current, err := LoadChunkArchiveSnapshot(baseDir)
	if err != nil { return nil, err }
	gensDir := filepath.Join(baseDir, "archive-generations")
	info, err := os.Lstat(gensDir)
	if err != nil { return nil, err }
	if !info.IsDir() { return nil, ErrChunkArchiveGeneration }
	entries, err := os.ReadDir(gensDir)
	if err != nil { return nil, err }
	type generationInfo struct { name string; modTime time.Time }
	var generations []generationInfo
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".stage-") && entry.IsDir() {
			// Staging directories are never visible to readers or HEAD.
			if err := os.RemoveAll(filepath.Join(gensDir, entry.Name())); err != nil { return nil, err }
			continue
		}
		if !entry.IsDir() || len(entry.Name()) != 64 { continue }
		if _, err := hex.DecodeString(entry.Name()); err != nil { continue }
		fi, err := os.Lstat(filepath.Join(gensDir, entry.Name()))
		if err != nil { return nil, err }
		if !fi.IsDir() { return nil, ErrChunkArchiveGeneration }
		generations = append(generations, generationInfo{name:entry.Name(), modTime:fi.ModTime()})
	}
	sort.Slice(generations, func(i,j int) bool {
		if generations[i].modTime.Equal(generations[j].modTime) { return generations[i].name > generations[j].name }
		return generations[i].modTime.After(generations[j].modTime)
	})
	keep := make(map[string]bool, keepGenerations+1)
	for i:=0; i<len(generations) && i<keepGenerations; i++ { keep[generations[i].name]=true }
	keep[current]=true
	removed := make([]string, 0)
	leasesDir := filepath.Join(baseDir, "archive-leases")
	for _, gen := range generations {
		if keep[gen.name] { continue }
		lease, err := acquireChunkArchiveGenerationLease(baseDir, gen.name, true, true)
		if err != nil {
			// EWOULDBLOCK/EAGAIN means a live reader owns this generation.
			if isChunkArchiveLeaseBusy(err) { continue }
			return removed, err
		}
		removeErr := os.RemoveAll(filepath.Join(gensDir, gen.name))
		if removeErr == nil {
			_ = os.Remove(filepath.Join(leasesDir, gen.name+".lock"))
			removed = append(removed, gen.name)
		}
		closeErr := releaseChunkArchiveLock(lease)
		if removeErr != nil { return removed, removeErr }
		if closeErr != nil { return removed, closeErr }
	}
	// Remove abandoned temporary HEAD files left by a crash before rename.
	baseEntries, err := os.ReadDir(baseDir)
	if err != nil { return removed, err }
	for _, entry := range baseEntries {
		if strings.HasPrefix(entry.Name(), ".ARCHIVE_HEAD-") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(baseDir, entry.Name())); err != nil { return removed, err }
			removed = append(removed, entry.Name())
		}
	}
	if len(removed)>0 {
		if err := syncDirectory(gensDir); err != nil { return removed, err }
		if info, statErr := os.Stat(leasesDir); statErr == nil && info.IsDir() {
			if err := syncDirectory(leasesDir); err != nil { return removed, err }
		}
		if err := syncDirectory(baseDir); err != nil { return removed, err }
	}
	return removed, nil
}
