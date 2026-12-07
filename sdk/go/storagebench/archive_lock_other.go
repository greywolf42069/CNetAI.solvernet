//go:build !unix

package storagebench

import "errors"

func acquireChunkArchiveLock(baseDir string) (func() error, error) {
	return nil, errors.New("cross-process archive locking is unsupported on this platform")
}
