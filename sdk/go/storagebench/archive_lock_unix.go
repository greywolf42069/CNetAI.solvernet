//go:build unix

package storagebench

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func openChunkArchiveLock(path string, mode int, nonblock bool) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil { return nil, err }
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil { _ = file.Close(); return nil, err }
	if !info.Mode().IsRegular() { _ = file.Close(); return nil, ErrChunkArchiveLock }
	if nonblock { mode |= syscall.LOCK_NB }
	if err := syscall.Flock(int(file.Fd()), mode); err != nil { _ = file.Close(); return nil, err }
	return file, nil
}

func releaseChunkArchiveLock(file *os.File) error {
	unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
	closeErr := file.Close()
	if unlockErr != nil { return unlockErr }
	return closeErr
}

// acquireChunkArchiveLock is the exclusive publication/GC lock. The lock file
// is persistent: unlinking it could let processes lock different inodes.
func acquireChunkArchiveLock(baseDir string) (func() error, error) {
	file, err := openChunkArchiveLock(filepath.Join(baseDir, ".archive.lock"), syscall.LOCK_EX, false)
	if err != nil { return nil, err }
	return func() error { return releaseChunkArchiveLock(file) }, nil
}

// Readers hold the shared publication lock only until their generation lease
// and payload descriptor are established.
func acquireChunkArchiveReadLock(baseDir string) (func() error, error) {
	file, err := openChunkArchiveLock(filepath.Join(baseDir, ".archive.lock"), syscall.LOCK_SH, false)
	if err != nil { return nil, err }
	return func() error { return releaseChunkArchiveLock(file) }, nil
}

func acquireChunkArchiveGenerationLease(baseDir, generation string, exclusive, nonblock bool) (*os.File, error) {
	dir := filepath.Join(baseDir, "archive-leases")
	if err := os.MkdirAll(dir, 0o700); err != nil { return nil, err }
	mode := syscall.LOCK_SH
	if exclusive { mode = syscall.LOCK_EX }
	return openChunkArchiveLock(filepath.Join(dir, generation+".lock"), mode, nonblock)
}

func isChunkArchiveLeaseBusy(err error) bool {
	return errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN)
}

func openChunkArchiveRegularFile(path string) (*os.File, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil { return nil, err }
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil { _ = file.Close(); return nil, err }
	if !info.Mode().IsRegular() { _ = file.Close(); return nil, ErrChunkArchiveGeneration }
	return file, nil
}
