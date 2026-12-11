// Package object implements the draft V1 immutable-object envelope.
// The format is experimental and is not yet a frozen network protocol.
package object

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	HeaderSize = 16
	DefaultMaxPayload = 16 << 20 // 16 MiB; configurable by the caller.
)

var magic = [8]byte{'S', 'L', 'V', 'O', 'B', 'J', 0, 1}

type Type uint16

const (
	TypeCanonicalRecord Type = 1 + iota
	TypeCheckpoint
	TypeEpochManifest
	TypeExecutionProfile
	TypePayloadManifest
	TypePayloadChunk
	TypeStateSnapshot
	TypeStateDelta
	TypeEvidenceBundle
	TypeInstanceManifest
	TypeDisclosurePackage
	TypeAvailabilityReceipt
)

var (
	ErrMalformed = errors.New("malformed object envelope")
	ErrUnknownType = errors.New("unknown object type")
	ErrPayloadTooLarge = errors.New("object payload exceeds configured maximum")
	ErrFlagsReserved = errors.New("object envelope has reserved flags set")
)

// Envelope is a typed payload. Payload is copied at API boundaries.
type Envelope struct {
	Type Type
	Payload []byte
}

// Encode returns the unique V1 framing for e.
func (e Envelope) Encode(maxPayload uint32) ([]byte, error) {
	if !validType(e.Type) {
		return nil, fmt.Errorf("%w: %d", ErrUnknownType, e.Type)
	}
	payloadLen := uint64(len(e.Payload))
	maxInt := uint64(int(^uint(0) >> 1))
	if payloadLen > uint64(maxPayload) || payloadLen > uint64(^uint32(0)) || payloadLen > maxInt-HeaderSize {
		return nil, ErrPayloadTooLarge
	}
	out := make([]byte, HeaderSize+len(e.Payload))
	copy(out[:8], magic[:])
	binary.BigEndian.PutUint16(out[8:10], uint16(e.Type))
	// V1 flags are reserved and must remain zero.
	binary.BigEndian.PutUint16(out[10:12], 0)
	binary.BigEndian.PutUint32(out[12:16], uint32(len(e.Payload)))
	copy(out[HeaderSize:], e.Payload)
	return out, nil
}

// Decode validates framing before allocating or copying payload bytes.
func Decode(data []byte, maxPayload uint32) (Envelope, error) {
	typ, err := validate(data, maxPayload)
	if err != nil {
		return Envelope{}, err
	}
	n := len(data) - HeaderSize
	payload := make([]byte, n)
	copy(payload, data[HeaderSize:])
	return Envelope{Type: typ, Payload: payload}, nil
}

// validate checks the complete framing without allocating or copying payload
// bytes. Keep this as the shared trust boundary for decoding and object IDs.
func validate(data []byte, maxPayload uint32) (Type, error) {
	if len(data) < HeaderSize {
		return 0, fmt.Errorf("%w: truncated header", ErrMalformed)
	}
	for i := range magic {
		if data[i] != magic[i] {
			return 0, fmt.Errorf("%w: magic/version mismatch", ErrMalformed)
		}
	}
	typ := Type(binary.BigEndian.Uint16(data[8:10]))
	if !validType(typ) {
		return 0, fmt.Errorf("%w: %d", ErrUnknownType, typ)
	}
	if flags := binary.BigEndian.Uint16(data[10:12]); flags != 0 {
		return 0, ErrFlagsReserved
	}
	n := binary.BigEndian.Uint32(data[12:16])
	if n > maxPayload {
		return 0, ErrPayloadTooLarge
	}
	if uint64(len(data)-HeaderSize) != uint64(n) {
		return 0, fmt.Errorf("%w: declared payload length does not match input", ErrMalformed)
	}
	return typ, nil
}

func validType(t Type) bool {
	return t >= TypeCanonicalRecord && t <= TypeAvailabilityReceipt
}
