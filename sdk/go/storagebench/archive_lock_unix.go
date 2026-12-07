//go:build unix

package storagebench

import (
	"os"\n\t"path/filepath"
	"syscall"
)

// acquireChunkArchiveLock uses advisory flock, which is released by the kernel
// when the process exits or crashes. The lock file is intentionally persistent:
// unlinking it could let competing processes lock different inodes.
func acquireChunkArchiveLock(baseDir string) (func() error, error) {
	path := filepath.Join(baseDir, ".archive.lock")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil { return nil, err }
	info, err := file.Stat()
	if err != nil { _ = file.Close(); return nil, err }
	if !info.Mode().IsRegular() { _ = file.Close(); return nil, ErrChunkArchiveLock }
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX); err != nil { _ = file.Close(); return nil, err }
	return func() error {
		unlockErr := syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		closeErr := file.Close()
		if unlockErr != nil { return unlockErr }
		return closeErr
	}, nil
}
