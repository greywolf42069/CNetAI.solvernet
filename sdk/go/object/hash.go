package object

import (
	"crypto/sha256"
	"hash"
)

const objectDomain = "SOLVERNET/OBJECT/V1\x00"

// ID is the SHA-256 identifier of one canonical envelope.
type ID [32]byte

// HashBytes hashes domain || envelopeBytes. Callers should pass bytes returned
// by Encode or independently verified canonical envelope bytes.
func HashBytes(envelope []byte) ID {
	h := sha256.New()
	writeHash(h, []byte(objectDomain))
	writeHash(h, envelope)
	var id ID
	copy(id[:], h.Sum(nil))
	return id
}

func writeHash(h hash.Hash, b []byte) {
	_, _ = h.Write(b) // hash.Hash.Write never returns an error.
}
