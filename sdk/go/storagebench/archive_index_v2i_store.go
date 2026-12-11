package storagebench

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

var (
	ErrArchiveIndexV2IPageStore = errors.New("invalid V2I immutable page store data")
	ErrArchiveIndexV2IPageCollision = errors.New("V2I page content-address collision")
)

const (
	archiveIndexV2IPageDirectory = "index-v2i-pages"
	archiveIndexV2IPageCompressionMinSavings = 512
)

// WriteArchiveIndexV2IPage publishes one canonical page under its content ID.
// The page is validated before I/O, staged and synced before no-overwrite publication, and the
// containing directory is synced before success. Existing names are reusable
// only when their complete bytes match the requested page.
func WriteArchiveIndexV2IPage(baseDir string, id ArchiveIndexV2IPageID, encoded []byte) (string, error) {
	if id == (ArchiveIndexV2IPageID{}) {
		return "", ErrArchiveIndexV2IPageStore
	}
	_, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil || decodedID != id {
		return "", ErrArchiveIndexV2IPageStore
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", err
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return writeArchiveIndexV2IPageLocked(baseDir, id, encoded)
}

func writeArchiveIndexV2IPageLocked(baseDir string, id ArchiveIndexV2IPageID, encoded []byte) (string, error) {
	return writeArchiveIndexV2IPageWithSync(baseDir, id, encoded, true)
}

func writeArchiveIndexV2IPageBatchLocked(baseDir string, id ArchiveIndexV2IPageID, encoded []byte) (string, error) {
	return writeArchiveIndexV2IPageWithSync(baseDir, id, encoded, false)
}

func writeArchiveIndexV2IPageWithSync(baseDir string, id ArchiveIndexV2IPageID, encoded []byte, syncDirectories bool) (string, error) {
	if id == (ArchiveIndexV2IPageID{}) {
		return "", ErrArchiveIndexV2IPageStore
	}
	_, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil || decodedID != id {
		return "", ErrArchiveIndexV2IPageStore
	}
	storageBytes, err := encodeArchiveIndexV2IPageStorage(encoded)
	if err != nil { return "", err }
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := os.MkdirAll(dir, 0o700); err != nil { return "", err }
	if err := validateArchiveV2Directory(dir); err != nil { return "", err }
	if syncDirectories {
		if err := syncDirectory(baseDir); err != nil { return "", err }
	}
	path := filepath.Join(dir, hex.EncodeToString(id[:])+".page")
	if _, err := os.Lstat(path); err == nil {
		existing := make([]byte, ArchiveIndexV2IPageSize)
		if readErr := readArchiveIndexV2IPageInto(baseDir, id, existing); readErr != nil { return "", readErr }
		if !bytes.Equal(existing, encoded) { return "", ErrArchiveIndexV2IPageCollision }
		if syncDirectories {
			if err := syncDirectory(dir); err != nil { return "", err }
		}
		return path, nil
	} else if !os.IsNotExist(err) { return "", err }

	stage, err := os.CreateTemp(dir, ".stage-page-")
	if err != nil {
		return "", err
	}
	stageName := stage.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(stageName)
		}
	}()
	n, writeErr := stage.Write(storageBytes)
	if writeErr != nil {
		_ = stage.Close()
		return "", writeErr
	}
	if n != len(storageBytes) {
		_ = stage.Close()
		return "", io.ErrShortWrite
	}
	if err := stage.Sync(); err != nil {
		_ = stage.Close()
		return "", err
	}
	if err := stage.Close(); err != nil {
		return "", err
	}
	if err := os.Link(stageName, path); err != nil {
		if os.IsExist(err) {
			existing := make([]byte, ArchiveIndexV2IPageSize)
			readErr := readArchiveIndexV2IPageInto(baseDir, id, existing)
			if readErr != nil || !bytes.Equal(existing, encoded) {
				if readErr != nil { return "", readErr }
				return "", ErrArchiveIndexV2IPageCollision
			}
			if removeErr := os.Remove(stageName); removeErr != nil { return "", removeErr }
			published = true
		} else {
			return "", err
		}
	} else {
		if err := os.Remove(stageName); err != nil {
			return "", err
		}
		published = true
	}
	if err := syncDirectory(dir); err != nil {
		return "", err
	}
	return path, nil
}

// ReadArchiveIndexV2IPage opens a regular immutable page file and verifies both
// its canonical encoding and its filename-derived content address.

// encodeArchiveIndexV2IPageStorage compresses sparse page files without changing
// their content IDs: IDs always hash the canonical uncompressed 4 KiB page.
// Raw pages remain readable for stores created before page compression.
func encodeArchiveIndexV2IPageStorage(raw []byte) ([]byte, error) {
	if len(raw) != ArchiveIndexV2IPageSize { return nil, ErrArchiveIndexV2IPageStore }
	var compressed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	if err != nil { return nil, err }
	writer.Header.ModTime = time.Time{}
	writer.Header.OS = 255
	if _, err := writer.Write(raw); err != nil { _ = writer.Close(); return nil, err }
	if err := writer.Close(); err != nil { return nil, err }
	if compressed.Len()+archiveIndexV2IPageCompressionMinSavings >= len(raw) { return raw, nil }
	return compressed.Bytes(), nil
}

type archiveIndexV2IPageGzipReader struct {
	source *bytes.Reader
	reader *gzip.Reader
}

var archiveIndexV2IPageGzipPool sync.Pool

func acquireArchiveIndexV2IPageGzipReader(stored []byte) (*archiveIndexV2IPageGzipReader, error) {
	if pooled := archiveIndexV2IPageGzipPool.Get(); pooled != nil {
		state := pooled.(*archiveIndexV2IPageGzipReader)
		state.source.Reset(stored)
		if err := state.reader.Reset(state.source); err != nil {
			_ = state.reader.Close()
			return nil, err
		}
		state.reader.Multistream(false)
		return state, nil
	}
	source := bytes.NewReader(stored)
	reader, err := gzip.NewReader(source)
	if err != nil { return nil, err }
	reader.Multistream(false)
	return &archiveIndexV2IPageGzipReader{source:source, reader:reader}, nil
}

func decodeArchiveIndexV2IPageStorage(stored, raw []byte) error {
	if len(raw) != ArchiveIndexV2IPageSize { return ErrArchiveIndexV2IPageStore }
	if len(stored) == ArchiveIndexV2IPageSize && !(len(stored) >= 2 && stored[0] == 0x1f && stored[1] == 0x8b) {
		copy(raw, stored)
		return nil
	}
	if len(stored) < 18 || stored[0] != 0x1f || stored[1] != 0x8b {
		return ErrArchiveIndexV2IPageStore
	}
	state, err := acquireArchiveIndexV2IPageGzipReader(stored)
	if err != nil { return ErrArchiveIndexV2IPageStore }
	n, readErr := io.ReadFull(state.reader, raw)
	if readErr != nil || n != len(raw) {
		_ = state.reader.Close()
		return ErrArchiveIndexV2IPageStore
	}
	var extra [1]byte
	if n, tailErr := state.reader.Read(extra[:]); n != 0 || tailErr != io.EOF {
		_ = state.reader.Close()
		return ErrArchiveIndexV2IPageStore
	}
	closeErr := state.reader.Close()
	if closeErr != nil || state.source.Len() != 0 { return ErrArchiveIndexV2IPageStore }
	archiveIndexV2IPageGzipPool.Put(state)
	return nil
}

func readArchiveIndexV2IPageInto(baseDir string, id ArchiveIndexV2IPageID, data []byte) error {
	if len(data) != ArchiveIndexV2IPageSize { return ErrArchiveIndexV2IPageStore }
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := validateArchiveV2Directory(dir); err != nil { return err }
	path := filepath.Join(dir, hex.EncodeToString(id[:])+".page")
	file, err := openChunkArchiveRegularFile(path)
	if err != nil { return err }
	info, err := file.Stat()
	if err != nil { _ = file.Close(); return err }
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > ArchiveIndexV2IPageSize {
		_ = file.Close()
		return ErrArchiveIndexV2IPageStore
	}
	if info.Size() == ArchiveIndexV2IPageSize {
		_, readErr := io.ReadFull(file, data)
		closeErr := file.Close()
		if readErr != nil { return readErr }
		if closeErr != nil { return closeErr }
		return nil
	}
	stored := make([]byte, int(info.Size()))
	_, readErr := io.ReadFull(file, stored)
	closeErr := file.Close()
	if readErr != nil { return readErr }
	if closeErr != nil { return closeErr }
	return decodeArchiveIndexV2IPageStorage(stored, data)
}

func ReadArchiveIndexV2IPage(baseDir string, id ArchiveIndexV2IPageID) ([]byte, ArchiveIndexV2IPage, error) {
	if id == (ArchiveIndexV2IPageID{}) {
		return nil, ArchiveIndexV2IPage{}, ErrArchiveIndexV2IPageStore
	}
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := validateArchiveV2Directory(dir); err != nil {
		return nil, ArchiveIndexV2IPage{}, err
	}
	data := make([]byte, ArchiveIndexV2IPageSize)
	if err := readArchiveIndexV2IPageInto(baseDir, id, data); err != nil {
		return nil, ArchiveIndexV2IPage{}, err
	}
	page, got, err := DecodeArchiveIndexV2IPage(data)
	if err != nil || got != id {
		return nil, ArchiveIndexV2IPage{}, ErrArchiveIndexV2IPageStore
	}
	return data, page, nil
}

// PersistArchiveIndexV2ITree stores every page in a verified tree. It does not
// publish a generation root: callers may safely leave orphan pages if a later
// generation-publication step fails.
func PersistArchiveIndexV2ITree(baseDir string, tree ArchiveIndexV2ITree, packCount uint32) error {
	if err := ValidateArchiveIndexV2ITree(tree, packCount); err != nil {
		return err
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return err
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return err
	}
	defer unlock()
	return persistArchiveIndexV2ITreeLocked(baseDir, tree)
}

func persistArchiveIndexV2ITreeLocked(baseDir string, tree ArchiveIndexV2ITree) error {
	ids := make([]ArchiveIndexV2IPageID, 0, len(tree.Pages))
	for id := range tree.Pages { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := os.MkdirAll(dir, 0o700); err != nil { return err }
	if err := validateArchiveV2Directory(dir); err != nil { return err }
	if err := syncDirectory(baseDir); err != nil { return err }
	for _, id := range ids {
		if _, err := writeArchiveIndexV2IPageBatchLocked(baseDir, id, tree.Pages[id]); err != nil { return err }
	}
	// Each page file is synced before linking; batch the containing-directory
	// sync once so large generations do not fsync the same directory per page.
	if len(ids) > 0 {
		if err := syncDirectory(dir); err != nil { return err }
	}
	return nil
}
