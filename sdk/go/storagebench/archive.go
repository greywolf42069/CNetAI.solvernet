package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var (
	ErrChunkArchiveHead = errors.New("invalid chunk archive HEAD")
	ErrChunkArchiveGeneration = errors.New("chunk archive generation mismatch")
	ErrChunkArchiveLock = errors.New("invalid chunk archive lock")
)

const chunkArchiveHeadSize = 136

type chunkArchiveHead struct {
	Generation [32]byte
	IndexRoot [32]byte
	PayloadHash [32]byte
}

// WriteChunkArchiveSnapshot persists deduplicated raw chunk payloads in sorted
// ChunkID order, builds matching index offsets, and atomically publishes HEAD.
// The archive is immutable and single-writer; this is a local prototype.
func WriteChunkArchiveSnapshot(baseDir string, chunks []Chunk) (string, error) {
	return writeChunkArchiveSnapshotWithHook(baseDir, chunks, nil)
}

func writeChunkArchiveSnapshotWithHook(baseDir string, chunks []Chunk, hook func(string) error) (string, error) {
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return "", err }
	ids := make([]ChunkID, 0, len(unique))
	for id := range unique { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { return "", err }
	root, pages, err := EncodeChunkIndex(index)
	if err != nil { return "", err }
	if err := os.MkdirAll(baseDir, 0o700); err != nil { return "", err }
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil { return "", err }
	defer unlock()
	gens := filepath.Join(baseDir, "archive-generations")
	if err := os.MkdirAll(gens, 0o700); err != nil { return "", err }
	info, err := os.Lstat(gens)
	if err != nil || !info.IsDir() { return "", ErrChunkArchiveGeneration }
	stage, err := os.MkdirTemp(gens, ".stage-")
	if err != nil { return "", err }
	keep := false
	defer func() { if !keep { _ = os.RemoveAll(stage) } }()
	if err := writeSyncedFile(filepath.Join(stage, "root.bin"), root); err != nil { return "", err }
	pageIDs := make([]uint32, 0, len(pages))
	for id := range pages { pageIDs = append(pageIDs, id) }
	sort.Slice(pageIDs, func(i, j int) bool { return pageIDs[i] < pageIDs[j] })
	for _, id := range pageIDs {
		if err := writeSyncedFile(filepath.Join(stage, fmt.Sprintf("page-%010d.bin", id)), pages[id]); err != nil { return "", err }
	}
	payloadHash, payloadSize, err := writeChunkArchivePayload(filepath.Join(stage, "chunks.dat"), ids, unique)
	if err != nil { return "", err }
	generation := chunkArchiveDigest(root, pages, payloadHash, payloadSize)
	name := hex.EncodeToString(generation[:])
	if err := syncDirectory(stage); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "generation_synced"); err != nil { return "", err }
	final := filepath.Join(gens, name)
	if _, err := os.Lstat(final); err == nil {
		existingRoot, existingPages, _, existingPayloadHash, existingPayloadSize, readErr := readChunkArchiveGeneration(final)
		if readErr != nil || existingPayloadHash != payloadHash || chunkArchiveDigest(existingRoot, existingPages, existingPayloadHash, existingPayloadSize) != generation { return "", ErrChunkArchiveGeneration }
		if err := os.RemoveAll(stage); err != nil { return "", err }
		keep = true
	} else if !os.IsNotExist(err) { return "", err
	} else {
		if err := os.Rename(stage, final); err != nil { return "", err }
		keep = true
		if err := syncDirectory(gens); err != nil { return "", err }
	}
	if err := runChunkArchiveHook(hook, "generation_published"); err != nil { return "", err }
	head := encodeChunkArchiveHead(chunkArchiveHead{Generation:generation, IndexRoot:sha256.Sum256(root), PayloadHash:payloadHash})
	tmp, err := os.CreateTemp(baseDir, ".ARCHIVE_HEAD-")
	if err != nil { return "", err }
	tmpName := tmp.Name()
	published := false
	defer func() { if !published { _ = os.Remove(tmpName) } }()
	n, err := tmp.Write(head)
	if err != nil { _ = tmp.Close(); return "", err }
	if n != len(head) { _ = tmp.Close(); return "", io.ErrShortWrite }
	if err := tmp.Sync(); err != nil { _ = tmp.Close(); return "", err }
	if err := tmp.Close(); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "head_temp_synced"); err != nil { return "", err }
	if err := os.Rename(tmpName, filepath.Join(baseDir, "ARCHIVE_HEAD")); err != nil { return "", err }
	published = true
	if err := syncDirectory(baseDir); err != nil { return "", err }
	if err := runChunkArchiveHook(hook, "head_published"); err != nil { return "", err }
	return name, nil
}

// LoadChunkArchiveSnapshot verifies the archive head, immutable generation,
// payload digest, and complete index tree before returning the payload path.
func LoadChunkArchiveSnapshot(baseDir string) (ChunkIndex, string, string, error) {
	headPath := filepath.Join(baseDir, "ARCHIVE_HEAD")
	info, err := os.Lstat(headPath)
	if err != nil { return ChunkIndex{}, "", "", err }
	if !info.Mode().IsRegular() { return ChunkIndex{}, "", "", ErrChunkArchiveHead }
	data, err := os.ReadFile(headPath)
	if err != nil { return ChunkIndex{}, "", "", err }
	head, err := decodeChunkArchiveHead(data)
	if err != nil { return ChunkIndex{}, "", "", err }
	name := hex.EncodeToString(head.Generation[:])
	dir := filepath.Join(baseDir, "archive-generations", name)
	root, pages, payloadPath, payloadHash, payloadSize, err := readChunkArchiveGeneration(dir)
	if err != nil { return ChunkIndex{}, "", "", err }
	if sha256.Sum256(root) != head.IndexRoot || payloadHash != head.PayloadHash ||
		chunkArchiveDigest(root, pages, head.PayloadHash, payloadSize) != head.Generation {
		return ChunkIndex{}, "", "", ErrChunkArchiveGeneration
	}
	index, err := DecodeChunkIndex(root, pages)
	if err != nil { return ChunkIndex{}, "", "", err }
	var expected uint64
	for _, entry := range index.Entries {
		if entry.Offset != expected { return ChunkIndex{}, "", "", ErrChunkArchiveGeneration }
		expected += uint64(entry.StoredLength)
	}
	if expected != payloadSize { return ChunkIndex{}, "", "", ErrChunkArchiveGeneration }
	return index, payloadPath, name, nil
}

// ReadChunkArchiveChunks reads only the selected content-addressed chunks from
// the persisted archive and verifies their IDs and declared lengths.
func writeChunkArchivePayload(path string, ids []ChunkID, chunks map[ChunkID][]byte) ([32]byte, uint64, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil { return [32]byte{}, 0, err }
	h := sha256.New()
	var total uint64
	for _, id := range ids {
		data := chunks[id]
		n, writeErr := file.Write(data)
		if writeErr != nil { _ = file.Close(); _ = os.Remove(path); return [32]byte{}, 0, writeErr }
		if n != len(data) { _ = file.Close(); _ = os.Remove(path); return [32]byte{}, 0, io.ErrShortWrite }
		if _, err := h.Write(data); err != nil { _ = file.Close(); _ = os.Remove(path); return [32]byte{}, 0, err }
		total += uint64(n)
	}
	if err := file.Sync(); err != nil { _ = file.Close(); _ = os.Remove(path); return [32]byte{}, 0, err }
	if err := file.Close(); err != nil { _ = os.Remove(path); return [32]byte{}, 0, err }
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest, total, nil
}
func ReadChunkArchiveChunks(index ChunkIndex, archivePath string, ids []ChunkID) (map[ChunkID][]byte, IndexLookupStats, uint64, error) {
	entries, stats := index.LookupMany(ids)
	if len(entries) != len(uniqueChunkIDs(ids)) { return nil, stats, 0, ErrChunkMissing }
	info, err := os.Lstat(archivePath)
	if err != nil { return nil, stats, 0, err }
	if !info.Mode().IsRegular() { return nil, stats, 0, ErrChunkArchiveGeneration }
	file, err := os.Open(archivePath)
	if err != nil { return nil, stats, 0, err }
	defer file.Close()
	out := make(map[ChunkID][]byte, len(entries))
	var bytesRead uint64
	for _, id := range uniqueChunkIDs(ids) {
		entry := entries[id]
		if entry.Offset > uint64(^uint64(0)>>1) { return nil, stats, bytesRead, ErrChunkArchiveGeneration }
		if entry.StoredLength != entry.PlainLength { return nil, stats, bytesRead, ErrChunkArchiveGeneration }
		data := make([]byte, int(entry.StoredLength))
		n, err := file.ReadAt(data, int64(entry.Offset))
		if err != nil && err != io.EOF { return nil, stats, bytesRead, err }
		if n != len(data) { return nil, stats, bytesRead, io.ErrUnexpectedEOF }
		if chunkID(data) != id { return nil, stats, bytesRead, ErrChunkHashMismatch }
		out[id] = data
		bytesRead += uint64(n)
	}
	return out, stats, bytesRead, nil
}

func uniqueChunkIDs(ids []ChunkID) []ChunkID {
	seen := make(map[ChunkID]struct{}, len(ids))
	out := make([]ChunkID, 0, len(ids))
	for _, id := range ids { if _, ok := seen[id]; !ok { seen[id]=struct{}{}; out=append(out,id) } }
	return out
}

func readChunkArchiveGeneration(dir string) ([]byte, map[uint32][]byte, string, [32]byte, uint64, error) {
	info, err := os.Lstat(dir)
	if err != nil { return nil, nil, "", [32]byte{}, 0, err }
	if !info.IsDir() { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
	entries, err := os.ReadDir(dir)
	if err != nil { return nil, nil, "", [32]byte{}, 0, err }
	var root []byte
	var payloadPath string
	var payloadHash [32]byte
	var payloadSize uint64
	pages := make(map[uint32][]byte)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
		switch entry.Name() {
		case "root.bin":
			if root != nil { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			root, err = os.ReadFile(path)
			if err != nil { return nil, nil, "", [32]byte{}, 0, err }
		case "chunks.dat":
			if payloadPath != "" { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			file, openErr := os.Open(path)
			if openErr != nil { return nil, nil, "", [32]byte{}, 0, openErr }
			h := sha256.New()
			written, copyErr := io.Copy(h, file)
			closeErr := file.Close()
			if copyErr != nil { return nil, nil, "", [32]byte{}, 0, copyErr }
			if closeErr != nil { return nil, nil, "", [32]byte{}, 0, closeErr }
			copy(payloadHash[:], h.Sum(nil))
			payloadSize = uint64(written)
			payloadPath = path
		default:
			name := entry.Name()
			if len(name) != len("page-0000000001.bin") || name[:5] != "page-" || name[len(name)-4:] != ".bin" { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			var id uint32
			if _, err := fmt.Sscanf(name, "page-%010d.bin", &id); err != nil || id == 0 { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			data, readErr := os.ReadFile(path)
			if readErr != nil { return nil, nil, "", [32]byte{}, 0, readErr }
			pageID, _, decodeErr := DecodeChunkIndexPage(data)
			if decodeErr != nil || pageID != id { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			if _, exists := pages[id]; exists { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
			pages[id] = data
		}
	}
	if root == nil || payloadPath == "" { return nil, nil, "", [32]byte{}, 0, ErrChunkArchiveGeneration }
	return root, pages, payloadPath, payloadHash, payloadSize, nil
}
func encodeChunkArchiveHead(h chunkArchiveHead) []byte {
	out := make([]byte, chunkArchiveHeadSize)
	copy(out[:4], "SLCH")
	out[4] = 1
	copy(out[8:40], h.Generation[:])
	copy(out[40:72], h.IndexRoot[:])
	copy(out[72:104], h.PayloadHash[:])
	sum := chunkArchiveHeadChecksum(out[:104])
	copy(out[104:136], sum[:])
	return out
}

func decodeChunkArchiveHead(data []byte) (chunkArchiveHead, error) {
	if len(data) != chunkArchiveHeadSize || !bytes.Equal(data[:4], []byte("SLCH")) || data[4] != 1 || data[5] != 0 || data[6] != 0 || data[7] != 0 { return chunkArchiveHead{}, ErrChunkArchiveHead }
	expected := chunkArchiveHeadChecksum(data[:104])
	if !bytes.Equal(data[104:136], expected[:]) { return chunkArchiveHead{}, ErrChunkArchiveHead }
	var h chunkArchiveHead
	copy(h.Generation[:], data[8:40])
	copy(h.IndexRoot[:], data[40:72])
	copy(h.PayloadHash[:], data[72:104])
	return h, nil
}

func chunkArchiveHeadChecksum(data []byte) [32]byte {
	return sha256.Sum256(append([]byte("SOLVERNET/CHUNK-ARCHIVE-HEAD/V1\x00"), data...))
}

func chunkArchiveDigest(root []byte, pages map[uint32][]byte, payloadHash [32]byte, payloadSize uint64) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/CHUNK-ARCHIVE-GENERATION/V1\x00"))
	var word [8]byte
	binary.BigEndian.PutUint64(word[:], uint64(len(root))); _, _ = h.Write(word[:]); _, _ = h.Write(root)
	ids := make([]uint32, 0, len(pages))
	for id := range pages { ids = append(ids,id) }
	sort.Slice(ids, func(i,j int) bool { return ids[i]<ids[j] })
	binary.BigEndian.PutUint64(word[:], uint64(len(ids))); _, _ = h.Write(word[:])
	for _, id := range ids {
		var b [4]byte; binary.BigEndian.PutUint32(b[:],id); _, _ = h.Write(b[:])
		binary.BigEndian.PutUint64(word[:],uint64(len(pages[id]))); _, _ = h.Write(word[:]); _, _ = h.Write(pages[id])
	}
	_, _ = h.Write(payloadHash[:])
	binary.BigEndian.PutUint64(word[:],payloadSize); _, _ = h.Write(word[:])
	var digest [32]byte; copy(digest[:],h.Sum(nil)); return digest
}

func runChunkArchiveHook(hook func(string) error, stage string) error {
	if hook == nil { return nil }
	return hook(stage)
}

// PruneChunkArchiveGenerations removes old immutable generations while holding
// the process writer lock. Callers MUST quiesce all archive readers first:
// path-based readers do not yet hold generation leases. keepGenerations counts
// the newest generations to retain; the current ARCHIVE_HEAD is always retained.
func PruneChunkArchiveGenerations(baseDir string, keepGenerations int) ([]string, error) {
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
	removed := make([]string,0)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".stage-") && entry.IsDir() {
			if err := os.RemoveAll(filepath.Join(gensDir,entry.Name())); err != nil { return removed, err }
			removed=append(removed,entry.Name())
		}
	}
	type generationInfo struct { name string; modTime time.Time }
	var generations []generationInfo
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != 64 { continue }
		if _, err := hex.DecodeString(entry.Name()); err != nil { continue }
		path := filepath.Join(gensDir, entry.Name())
		fi, err := os.Lstat(path)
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
	for _, gen := range generations {
		if keep[gen.name] { continue }
		if err := os.RemoveAll(filepath.Join(gensDir,gen.name)); err != nil { return removed, err }
		removed=append(removed,gen.name)
	}
	// Remove abandoned temporary HEAD files left by a crash before rename.
	baseEntries, err := os.ReadDir(baseDir)
	if err != nil { return removed, err }
	for _, entry := range baseEntries {
		if strings.HasPrefix(entry.Name(), ".ARCHIVE_HEAD-") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(baseDir,entry.Name())); err != nil { return removed, err }
			removed=append(removed,entry.Name())
		}
	}
	if len(removed)>0 {
		if err := syncDirectory(gensDir); err != nil { return removed, err }
		if err := syncDirectory(baseDir); err != nil { return removed, err }
	}
	return removed,nil
}
