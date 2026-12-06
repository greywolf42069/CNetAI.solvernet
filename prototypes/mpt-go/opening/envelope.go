package opening

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var (
	ErrInvalidContext = errors.New("opening: invalid authenticated context")
	ErrAuthentication = errors.New("opening: envelope authentication failed")
)

const envelopeDomain = "CNetAI/solvernet/private-opening-envelope/v1"

// Context contains public, non-secret identifiers that define where an
// opening is valid. Fixed-width hashes avoid ambiguous textual encodings.
type Context struct {
	RecordVersion   uint16
	RecordID        string
	OwnerID         string
	ApplicationDomain string
	OperationHash   [32]byte
	ClaimSchemaHash [32]byte
	PolicySchemaHash [32]byte
	DataCommitment  [32]byte
	PolicyCommitment [32]byte
	ContentKeyEpoch uint64
}

// Sealed is the storage envelope. It contains no plaintext opening fields.
type Sealed struct {
	Nonce      []byte
	Ciphertext []byte
}

// AssociatedData encodes every context field in a canonical, unambiguous form.
// Changing any field changes the authenticated bytes. The encoding is not a
// public commitment preimage and must not be reused for another protocol.
func (c Context) AssociatedData() ([]byte, error) {
	if c.RecordVersion == 0 || c.RecordID == "" || c.OwnerID == "" || c.ApplicationDomain == "" || c.ContentKeyEpoch == 0 {
		return nil, ErrInvalidContext
	}
	if len(c.RecordID) > 65535 || len(c.OwnerID) > 65535 || len(c.ApplicationDomain) > 65535 {
		return nil, ErrInvalidContext
	}

	out := make([]byte, 0, len(envelopeDomain)+2+2+len(c.RecordID)+2+len(c.OwnerID)+2+len(c.ApplicationDomain)+32*5+8)
	out = append(out, envelopeDomain...)
	out = append(out, 0)
	var short [2]byte
	binary.BigEndian.PutUint16(short[:], c.RecordVersion)
	out = append(out, short[:]...)
	binary.BigEndian.PutUint16(short[:], uint16(len(c.RecordID)))
	out = append(out, short[:]...)
	out = append(out, c.RecordID...)
	binary.BigEndian.PutUint16(short[:], uint16(len(c.OwnerID)))
	out = append(out, short[:]...)
	out = append(out, c.OwnerID...)
	binary.BigEndian.PutUint16(short[:], uint16(len(c.ApplicationDomain)))
	out = append(out, short[:]...)
	out = append(out, c.ApplicationDomain...)
	out = append(out, c.OperationHash[:]...)
	out = append(out, c.ClaimSchemaHash[:]...)
	out = append(out, c.PolicySchemaHash[:]...)
	out = append(out, c.DataCommitment[:]...)
	out = append(out, c.PolicyCommitment[:]...)
	var epoch [8]byte
	binary.BigEndian.PutUint64(epoch[:], c.ContentKeyEpoch)
	out = append(out, epoch[:]...)
	return out, nil
}

// Seal authenticates the context as AEAD associated data. The caller supplies
// the AEAD instance so this prototype does not select a production suite or
// key-custody provider.
func Seal(aead cipher.AEAD, context Context, plaintext []byte) (Sealed, error) {
	return sealWithRandom(aead, context, plaintext, rand.Reader)
}

func sealWithRandom(aead cipher.AEAD, context Context, plaintext []byte, random io.Reader) (Sealed, error) {
	if aead == nil || random == nil {
		return Sealed{}, ErrInvalidContext
	}
	aad, err := context.AssociatedData()
	if err != nil {
		return Sealed{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(random, nonce); err != nil {
		clear(nonce)
		return Sealed{}, fmt.Errorf("opening: nonce source unavailable: %w", err)
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, aad)
	return Sealed{Nonce: nonce, Ciphertext: ciphertext}, nil
}

// Open authenticates the supplied context before returning plaintext. All
// authentication failures collapse to one error to avoid exposing details.
func Open(aead cipher.AEAD, context Context, sealed Sealed) ([]byte, error) {
	if aead == nil || len(sealed.Nonce) != aead.NonceSize() || len(sealed.Ciphertext) < aead.Overhead() {
		return nil, ErrAuthentication
	}
	aad, err := context.AssociatedData()
	if err != nil {
		return nil, ErrInvalidContext
	}
	plaintext, err := aead.Open(nil, sealed.Nonce, sealed.Ciphertext, aad)
	if err != nil {
		return nil, ErrAuthentication
	}
	return plaintext, nil
}
