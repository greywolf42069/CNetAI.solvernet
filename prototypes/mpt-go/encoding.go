package mpt

import (
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

var ErrInvalidEncoding = errors.New("invalid canonical encoding")

// DecodeHexBytes accepts only lowercase 0x-prefixed, even-length hex and
// enforces a caller-supplied maximum. Empty byte strings are allowed here;
// proof-node admission rejects them separately.
func DecodeHexBytes(value string, maxBytes int) ([]byte, error) {
	if !strings.HasPrefix(value, "0x") || value != strings.ToLower(value) {
		return nil, ErrInvalidEncoding
	}
	encoded := value[2:]
	if len(encoded)%2 != 0 {
		return nil, ErrInvalidEncoding
	}
	if maxBytes >= 0 && len(encoded)/2 > maxBytes {
		return nil, fmt.Errorf("%w: byte string exceeds %d bytes", ErrBounds, maxBytes)
	}
	decoded, err := hex.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidEncoding, err)
	}
	return decoded, nil
}

func DecodeFixedHex(value string, exactBytes int) ([]byte, error) {
	decoded, err := DecodeHexBytes(value, exactBytes)
	if err != nil {
		return nil, err
	}
	if len(decoded) != exactBytes {
		return nil, fmt.Errorf("%w: expected %d bytes, got %d", ErrInvalidEncoding, exactBytes, len(decoded))
	}
	return decoded, nil
}

// ParseCanonicalUint parses a base-10 unsigned integer with no sign, spaces,
// separators, or leading zeroes, and enforces the target bit width.
func ParseCanonicalUint(value string, maxBits uint) (*big.Int, error) {
	if value == "" || (len(value) > 1 && value[0] == '0') {
		return nil, ErrInvalidEncoding
	}
	for _, ch := range value {
		if ch < '0' || ch > '9' {
			return nil, ErrInvalidEncoding
		}
	}
	n, ok := new(big.Int).SetString(value, 10)
	if !ok || n.Sign() < 0 || n.BitLen() > int(maxBits) {
		return nil, ErrInvalidEncoding
	}
	return n, nil
}
