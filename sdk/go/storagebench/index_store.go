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
	"strconv"
	"strings"
)

var (
	ErrIndexSnapshotHead = errors.New("invalid chunk index snapshot HEAD")
	ErrIndexSnapshotGeneration = errors.New("chunk index snapshot generation mismatch")
)

const (
	indexSnapshotHeadMagic = "SLHD"
	indexSnapshotHeadSize = 104
	indexSnapshotVersion = 1
)

type indexSnapshotHead struct {
	GenerationID [32]byte
	RootHash [32]byte
}

// WriteIndexSnapshot writes an immutable generation, syncs every page and its
// directory, then atomically publishes HEAD. It is a single-writer prototype.
func WriteIndexSnapshot(baseDir string, index ChunkIndex) (string, error) {
	return writeIndexSnapshotWithHook(baseDir, index, nil)
}

// writeIndexSnapshotWithHook exposes deterministic interruption points for
// crash-consistency tests. A hook error simulates process termination at a
// publication boundary; it does not simulate a kernel or power-loss failure.
func writeIndexSnapshotWithHook(baseDir string, index ChunkIndex, hook func(string) error) (string, error) {
	rootBytes, pageBytes, err := EncodeChunkIndex(index)
	if err != nil { return "", err }
	generationID := indexGenerationDigest(rootBytes, pageBytes)
	generationName := hex.EncodeToString(generationID[:])

	if err := os.MkdirAll(baseDir, 0o700); err != nil { return "", err }
	generationsDir := filepath.Join(baseDir, "generations")
	if err := os.MkdirAll(generationsDir, 0o700); err != nil { return "", err }
	generationsInfo, err := os.Lstat(generationsDir)
	if err != nil { return "", err }
	if !generationsInfo.IsDir() { return "", ErrIndexSnapshotGeneration }

	tempGeneration, err := os.MkdirTemp(generationsDir, ".stage-")
	if err != nil { return "", err }
	keepTempGeneration := false
	defer func() {
		if !keepTempGeneration { _ = os.RemoveAll(tempGeneration) }
	}()

	if err := writeSyncedFile(filepath.Join(tempGeneration, "root.bin"), rootBytes); err != nil { return "", err }
	pageIDs := make([]uint32, 0, len(pageBytes))
	for id := range pageBytes { pageIDs = append(pageIDs, id) }
	sort.Slice(pageIDs, func(i, j int) bool { return pageIDs[i] < pageIDs[j] })
	for _, id := range pageIDs {
		name := fmt.Sprintf("page-%010d.bin", id)
		if err := writeSyncedFile(filepath.Join(tempGeneration, name), pageBytes[id]); err != nil { return "", err }
	}
	if err := syncDirectory(tempGeneration); err != nil { return "", err }
	if err := runIndexSnapshotHook(hook, "generation_synced"); err != nil { return "", err }

	finalGeneration := filepath.Join(generationsDir, generationName)
	if _, err := os.Stat(finalGeneration); err == nil {
		existingRoot, existingPages, readErr := readIndexGeneration(finalGeneration)
		if readErr != nil { return "", readErr }
		if indexGenerationDigest(existingRoot, existingPages) != generationID { return "", ErrIndexSnapshotGeneration }
		if err := os.RemoveAll(tempGeneration); err != nil { return "", err }
		keepTempGeneration = true
	} else if !os.IsNotExist(err) {
		return "", err
	} else {
		if err := os.Rename(tempGeneration, finalGeneration); err != nil { return "", err }
		keepTempGeneration = true
		if err := syncDirectory(generationsDir); err != nil { return "", err }
	}
	if err := runIndexSnapshotHook(hook, "generation_published"); err != nil { return "", err }

	headBytes := encodeIndexSnapshotHead(indexSnapshotHead{
		GenerationID: generationID,
		RootHash: sha256.Sum256(rootBytes),
	})
	headTemp, err := os.CreateTemp(baseDir, ".HEAD-")
	if err != nil { return "", err }
	headTempName := headTemp.Name()
	headPublished := false
	defer func() {
		if !headPublished { _ = os.Remove(headTempName) }
	}()
	n, writeErr := headTemp.Write(headBytes)
	if writeErr != nil { _ = headTemp.Close(); return "", writeErr }
	if n != len(headBytes) { _ = headTemp.Close(); return "", io.ErrShortWrite }
	if err := headTemp.Sync(); err != nil { _ = headTemp.Close(); return "", err }
	if err := headTemp.Close(); err != nil { return "", err }
	if err := runIndexSnapshotHook(hook, "head_temp_synced"); err != nil { return "", err }

	if err := os.Rename(headTempName, filepath.Join(baseDir, "HEAD")); err != nil { return "", err }
	headPublished = true
	if err := syncDirectory(baseDir); err != nil { return "", err }
	if err := runIndexSnapshotHook(hook, "head_published"); err != nil { return "", err }
	return generationName, nil
}

// LoadIndexSnapshot reads HEAD, verifies its checksum and generation binding,
// then decodes and validates the complete immutable page tree.
func LoadIndexSnapshot(baseDir string) (ChunkIndex, string, error) {
	headPath := filepath.Join(baseDir, "HEAD")
	info, err := os.Lstat(headPath)
	if err != nil { return ChunkIndex{}, "", err }
	if !info.Mode().IsRegular() { return ChunkIndex{}, "", ErrIndexSnapshotHead }
	headBytes, err := os.ReadFile(headPath)
	if err != nil { return ChunkIndex{}, "", err }
	head, err := decodeIndexSnapshotHead(headBytes)
	if err != nil { return ChunkIndex{}, "", err }
	generationName := hex.EncodeToString(head.GenerationID[:])
	generationDir := filepath.Join(baseDir, "generations", generationName)
	rootBytes, pages, err := readIndexGeneration(generationDir)
	if err != nil { return ChunkIndex{}, "", err }
	if sha256.Sum256(rootBytes) != head.RootHash || indexGenerationDigest(rootBytes, pages) != head.GenerationID {
		return ChunkIndex{}, "", ErrIndexSnapshotGeneration
	}
	index, err := DecodeChunkIndex(rootBytes, pages)
	if err != nil { return ChunkIndex{}, "", err }
	return index, generationName, nil
}

func readIndexGeneration(dir string) ([]byte, map[uint32][]byte, error) {
	dirInfo, err := os.Lstat(dir)
	if err != nil { return nil, nil, err }
	if !dirInfo.IsDir() { return nil, nil, ErrIndexSnapshotGeneration }
	entries, err := os.ReadDir(dir)
	if err != nil { return nil, nil, err }
	var root []byte
	pages := make(map[uint32][]byte)
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil { return nil, nil, err }
		if !info.Mode().IsRegular() { return nil, nil, ErrIndexSnapshotGeneration }
		data, err := os.ReadFile(path)
		if err != nil { return nil, nil, err }
		if entry.Name() == "root.bin" {
			if root != nil { return nil, nil, ErrIndexSnapshotGeneration }
			root = data
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "page-") || !strings.HasSuffix(name, ".bin") {
			return nil, nil, ErrIndexSnapshotGeneration
		}
		rawID := strings.TrimSuffix(strings.TrimPrefix(name, "page-"), ".bin")
		parsed, err := strconv.ParseUint(rawID, 10, 32)
		if err != nil || parsed == 0 || name != fmt.Sprintf("page-%010d.bin", uint32(parsed)) {
			return nil, nil, ErrIndexSnapshotGeneration
		}
		pageID, _, err := DecodeChunkIndexPage(data)
		if err != nil { return nil, nil, err }
		if pageID != uint32(parsed) { return nil, nil, ErrIndexSnapshotGeneration }
		if _, duplicate := pages[pageID]; duplicate { return nil, nil, ErrIndexSnapshotGeneration }
		pages[pageID] = data
	}
	if root == nil { return nil, nil, ErrIndexSnapshotGeneration }
	if _, _, err := DecodeChunkIndexPage(root); err != nil { return nil, nil, err }
	return root, pages, nil
}

func writeSyncedFile(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil { return err }
	n, writeErr := file.Write(data)
	if writeErr != nil { _ = file.Close(); _ = os.Remove(path); return writeErr }
	if n != len(data) { _ = file.Close(); _ = os.Remove(path); return io.ErrShortWrite }
	if err := file.Sync(); err != nil { _ = file.Close(); _ = os.Remove(path); return err }
	if err := file.Close(); err != nil { _ = os.Remove(path); return err }
	return nil
}

func syncDirectory(path string) error {
	dir, err := os.Open(path)
	if err != nil { return err }
	if err := dir.Sync(); err != nil { _ = dir.Close(); return err }
	return dir.Close()
}

func encodeIndexSnapshotHead(head indexSnapshotHead) []byte {
	out := make([]byte, indexSnapshotHeadSize)
	copy(out[:4], []byte(indexSnapshotHeadMagic))
	out[4] = indexSnapshotVersion
	copy(out[8:40], head.GenerationID[:])
	copy(out[40:72], head.RootHash[:])
	checksum := indexSnapshotHeadChecksum(out[:72])
	copy(out[72:104], checksum[:])
	return out
}

func decodeIndexSnapshotHead(data []byte) (indexSnapshotHead, error) {
	if len(data) != indexSnapshotHeadSize || !bytes.Equal(data[:4], []byte(indexSnapshotHeadMagic)) ||
		data[4] != indexSnapshotVersion || data[5] != 0 || data[6] != 0 || data[7] != 0 {
		return indexSnapshotHead{}, ErrIndexSnapshotHead
	}
	expected := indexSnapshotHeadChecksum(data[:72])
	if !bytes.Equal(data[72:104], expected[:]) { return indexSnapshotHead{}, ErrIndexSnapshotHead }
	var head indexSnapshotHead
	copy(head.GenerationID[:], data[8:40])
	copy(head.RootHash[:], data[40:72])
	return head, nil
}

func indexSnapshotHeadChecksum(data []byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/INDEX-HEAD/V1\x00"))
	_, _ = h.Write(data)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum
}

func indexGenerationDigest(root []byte, pages map[uint32][]byte) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/INDEX-GENERATION/V1\x00"))
	var word [4]byte
	binary.BigEndian.PutUint32(word[:], uint32(len(pages)))
	_, _ = h.Write(word[:])
	binary.BigEndian.PutUint32(word[:], uint32(len(root)))
	_, _ = h.Write(word[:])
	_, _ = h.Write(root)
	ids := make([]uint32, 0, len(pages))
	for id := range pages { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		binary.BigEndian.PutUint32(word[:], id)
		_, _ = h.Write(word[:])
		binary.BigEndian.PutUint32(word[:], uint32(len(pages[id])))
		_, _ = h.Write(word[:])
		_, _ = h.Write(pages[id])
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

func runIndexSnapshotHook(hook func(string) error, stage string) error {
	if hook == nil { return nil }
	return hook(stage)
}
