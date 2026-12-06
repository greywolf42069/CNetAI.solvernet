package object

import (
	"crypto/sha256"
	"errors"
	"hash"
)

const objectDomain = "SOLVERNET/OBJECT/V1\x00"

// ErrInvalidEnvelope indicates that bytes cannot be identified as a valid V1
// object envelope under the supplied payload limit.
var ErrInvalidEnvelope = errors.New("invalid object envelope")

// ID is the SHA-256 identifier of one canonical envelope.
type ID [32]byte

// HashBytes hashes domain || envelopeBytes without validating the envelope.
// It is a low-level primitive; use IDForEnvelope for untrusted input.
func HashBytes(envelope []byte) ID {
	h := sha256.New()
	writeHash(h, []byte(objectDomain))
	writeHash(h, envelope)
	var id ID
	copy(id[:], h.Sum(nil))
	return id
}

// IDForEnvelope validates V1 framing and the caller's payload bound before
// deriving an object ID. It does not validate type-specific payload schemas,
// consensus, execution, availability, or provenance.
func IDForEnvelope(envelope []byte, maxPayload uint32) (ID, error) {
	if _, err := validate(envelope, maxPayload); err != nil {
		return ID{}, errors.Join(ErrInvalidEnvelope, err)
	}
	return HashBytes(envelope), nil
}

func writeHash(h hash.Hash, b []byte) {
	_, _ = h.Write(b) // hash.Hash.Write never returns an error.
}
