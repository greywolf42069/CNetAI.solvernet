//go:build !unix

package storagebench

import (
	"errors"
	"os"
)

func acquireChunkArchiveLock(baseDir string) (func() error, error) {
	return nil, errors.New("cross-process archive locking is unsupported on this platform")
}

func acquireChunkArchiveReadLock(baseDir string) (func() error, error) {
	return nil, errors.New("cross-process archive locking is unsupported on this platform")
}

func acquireChunkArchiveGenerationLease(baseDir, generation string, exclusive, nonblock bool) (*os.File, error) {
	return nil, errors.New("cross-process archive locking is unsupported on this platform")
}

func releaseChunkArchiveLock(file *os.File) error {
	if file != nil { return file.Close() }
	return nil
}

func isChunkArchiveLeaseBusy(err error) bool { return false }

func openChunkArchiveRegularFile(path string) (*os.File, error) {
	file, err := os.Open(path)
	if err != nil { return nil, err }
	info, err := file.Stat()
	if err != nil { _ = file.Close(); return nil, err }
	if !info.Mode().IsRegular() { _ = file.Close(); return nil, ErrChunkArchiveGeneration }
	return file, nil
}
