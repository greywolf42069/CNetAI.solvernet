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
