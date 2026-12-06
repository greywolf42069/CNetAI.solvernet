package opening

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"strings"
)

var (
	ErrOpeningStoreClosed = errors.New("opening: file object store is closed")
	ErrOpeningStoreRoot = errors.New("opening: file object store root is not private")
	ErrOpeningStoreCommitIndeterminate = errors.New("opening: immutable object publication may be committed")
	ErrOpeningStoreCleanup = errors.New("opening: immutable object published but temporary cleanup failed")
)

// FileOpeningStore is a local content-addressed implementation of
// ImmutableOpeningStore. The root must be pre-provisioned, absolute, owned and
// controlled by the service operator, and mode 0700. The store validates record
// framing but does not encrypt, unwrap, or authenticate the cryptographic payload.
type FileOpeningStore struct {
	mu                  sync.Mutex
	root                *os.Root
	syncDirectoryHook   func() error
}

// OpenFileOpeningStore opens an existing private directory. It does not create
// the root because creation and parent-directory trust belong to deployment.
func OpenFileOpeningStore(path string) (*FileOpeningStore, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, ErrOpeningStoreRoot
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("opening: inspect storage root: %w", err)
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 || (before.Mode().Perm()&0700) != 0700 || before.Mode().Perm()&0077 != 0 {
		return nil, ErrOpeningStoreRoot
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("opening: open storage root: %w", err)
	}
	after, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("opening: stat opened storage root: %w", err)
	}
	if !os.SameFile(before, after) || !after.IsDir() || (after.Mode().Perm()&0700) != 0700 || after.Mode().Perm()&0077 != 0 {
		_ = root.Close()
		return nil, ErrOpeningStoreRoot
	}
	return &FileOpeningStore{root: root}, nil
}

// Close closes the rooted directory handle. The store must not be used again.
func (s *FileOpeningStore) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil
	}
	err := s.root.Close()
	s.root = nil
	return err
}

// PutIfAbsent durably publishes one immutable object. A hard link provides
// create-if-absent publication without replacing an existing digest path.
// Every successful path syncs the containing directory before returning.
func (s *FileOpeningStore) PutIfAbsent(ctx context.Context, digest [32]byte, encoded []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(encoded) == 0 || len(encoded) > maxStoredRecordBytes || sha256.Sum256(encoded) != digest {
		return ErrAnchorMismatch
	}
	if _, err := DecodeStoredOpening(encoded); err != nil {
		return ErrStoredRecord
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return ErrOpeningStoreClosed
	}

	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("opening: create temporary object name: %w", err)
	}
	tempName := ".tmp-" + hex.EncodeToString(nonce[:])
	objectName := hex.EncodeToString(digest[:])

	file, err := s.root.OpenFile(tempName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("opening: create temporary object: %w", err)
	}
	writeErr := file.Chmod(0600)
	if writeErr == nil {
		writeErr = writeAll(file, encoded)
	}
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		cleanupErr := s.root.Remove(tempName)
		if writeErr != nil {
			return errors.Join(fmt.Errorf("opening: write and sync temporary object: %w", writeErr), closeErr, cleanupErr)
		}
		return errors.Join(fmt.Errorf("opening: close temporary object: %w", closeErr), cleanupErr)
	}

	linkErr := s.root.Link(tempName, objectName)
	switch {
	case linkErr == nil:
		// The new immutable name is now visible.
	case errors.Is(linkErr, fs.ErrExist):
		existing, readErr := s.readObjectLocked(objectName, digest)
		if readErr != nil || !bytes.Equal(existing, encoded) {
			cleanupErr := s.root.Remove(tempName)
			return errors.Join(ErrOpeningObjectConflict, readErr, cleanupErr)
		}
	case linkErr != nil:
		cleanupErr := s.root.Remove(tempName)
		return errors.Join(fmt.Errorf("opening: publish immutable object: %w", linkErr), cleanupErr)
	}

	cleanupErr := s.root.Remove(tempName)
	syncErr := s.syncDirectoryLocked()
	if syncErr != nil {
		return errors.Join(ErrOpeningStoreCommitIndeterminate, syncErr, cleanupErr)
	}
	if cleanupErr != nil {
		return errors.Join(ErrOpeningStoreCleanup, cleanupErr)
	}
	return nil
}

// Get reads a bounded regular file and verifies its content address before
// returning bytes to the repository coordinator.
func (s *FileOpeningStore) Get(ctx context.Context, digest [32]byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return nil, ErrOpeningStoreClosed
	}
	return s.readObjectLocked(hex.EncodeToString(digest[:]), digest)
}

func (s *FileOpeningStore) readObjectLocked(name string, digest [32]byte) ([]byte, error) {
	file, err := s.root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("opening: open immutable object: %w", err)
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, fmt.Errorf("opening: stat immutable object: %w", statErr)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 ||
		info.Size() <= 0 || info.Size() > maxStoredRecordBytes {
		_ = file.Close()
		return nil, ErrStoredRecord
	}
	encoded, readErr := io.ReadAll(io.LimitReader(file, maxStoredRecordBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return nil, errors.Join(readErr, closeErr)
	}
	if len(encoded) == 0 || len(encoded) > maxStoredRecordBytes || sha256.Sum256(encoded) != digest {
		return nil, ErrAnchorMismatch
	}
	if _, err := DecodeStoredOpening(encoded); err != nil {
		return nil, ErrStoredRecord
	}
	return encoded, nil
}


 
// CleanupAbandonedTemporaryObjects removes stale .tmp-* names left by a
// process crash. The caller must externally ensure that no process is
// currently writing through this store; the in-process mutex cannot establish
// cross-process quiescence. It never removes content-addressed object names.
func (s *FileOpeningStore) CleanupAbandonedTemporaryObjects(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.root == nil {
		return ErrOpeningStoreClosed
	}
	dir, err := s.root.Open(".")
	if err != nil {
		return err
	}
	entries, readErr := dir.ReadDir(-1)
	closeErr := dir.Close()
	if readErr != nil || closeErr != nil {
		return errors.Join(readErr, closeErr)
	}
	var cleanupErr error
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".tmp-") {
			continue
		}
		info, err := s.root.Lstat(entry.Name())
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, err)
			continue
		}
		if info.IsDir() {
			continue
		}
		cleanupErr = errors.Join(cleanupErr, s.root.Remove(entry.Name()))
	}
	if cleanupErr != nil {
		return cleanupErr
	}
	return s.syncDirectoryLocked()
}

func (s *FileOpeningStore) syncDirectoryLocked() error {
	if s.syncDirectoryHook != nil {
		return s.syncDirectoryHook()
	}
	dir, err := s.root.Open(".")
	if err != nil {
		return err
	}
	syncErr := dir.Sync()
	closeErr := dir.Close()
	return errors.Join(syncErr, closeErr)
}

func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}

var _ ImmutableOpeningStore = (*FileOpeningStore)(nil)
