package storagebench

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

var (
	ErrArchiveIndexV2IPageStore = errors.New("invalid V2I immutable page store data")
	ErrArchiveIndexV2IPageCollision = errors.New("V2I page content-address collision")
)

const archiveIndexV2IPageDirectory = "index-v2i-pages"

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
	if id == (ArchiveIndexV2IPageID{}) {
		return "", ErrArchiveIndexV2IPageStore
	}
	_, decodedID, err := DecodeArchiveIndexV2IPage(encoded)
	if err != nil || decodedID != id {
		return "", ErrArchiveIndexV2IPageStore
	}
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := validateArchiveV2Directory(dir); err != nil {
		return "", err
	}
	if err := syncDirectory(baseDir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, hex.EncodeToString(id[:])+".page")
	if _, err := os.Lstat(path); err == nil {
		existing, readErr := readArchiveV2RegularFile(path)
		if readErr != nil {
			return "", readErr
		}
		if !bytes.Equal(existing, encoded) {
			return "", ErrArchiveIndexV2IPageCollision
		}
		if _, got, decodeErr := DecodeArchiveIndexV2IPage(existing); decodeErr != nil || got != id {
			return "", ErrArchiveIndexV2IPageStore
		}
		if err := syncDirectory(dir); err != nil {
			return "", err
		}
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", err
	}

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
	n, writeErr := stage.Write(encoded)
	if writeErr != nil {
		_ = stage.Close()
		return "", writeErr
	}
	if n != len(encoded) {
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
			existing, readErr := readArchiveV2RegularFile(path)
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

func readArchiveIndexV2IPageInto(baseDir string, id ArchiveIndexV2IPageID, data []byte) error {
	if len(data) != ArchiveIndexV2IPageSize {
		return ErrArchiveIndexV2IPageStore
	}
	dir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if err := validateArchiveV2Directory(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, hex.EncodeToString(id[:])+".page")
	file, err := openChunkArchiveRegularFile(path)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != ArchiveIndexV2IPageSize {
		_ = file.Close()
		return ErrArchiveIndexV2IPageStore
	}
	_, readErr := io.ReadFull(file, data)
	closeErr := file.Close()
	if readErr != nil {
		return readErr
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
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
	for id := range tree.Pages {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	for _, id := range ids {
		if _, err := writeArchiveIndexV2IPageLocked(baseDir, id, tree.Pages[id]); err != nil {
			return err
		}
	}
	return nil
}
