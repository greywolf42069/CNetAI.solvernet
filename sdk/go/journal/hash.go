package journal

import "crypto/sha256"

// Hash computes a SHA-256 digest over the supplied bytes.
func Hash(data []byte) Digest {
	return Digest(sha256.Sum256(data))
}
