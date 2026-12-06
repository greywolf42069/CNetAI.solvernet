package opening

import (
	"errors"
)

var ErrKeyWrap = errors.New("opening: wrapped data key operation failed")

// WrappedDEK contains only opaque key-service output and non-secret routing
// metadata. Blob is provider-defined; this package does not prescribe its
// serialization or cryptographic format.
type WrappedDEK struct {
	KeyID   string
	KeyEpoch uint64
	Blob    []byte
}

// DEKWrapper is the narrow boundary expected of a KMS/HSM adapter. Implementors
// must authenticate the supplied context and their returned KeyID/KeyEpoch as
// part of the wrapped-key operation. This interface is not a provider adapter.
type DEKWrapper interface {
	Wrap(context []byte, dek []byte) (WrappedDEK, error)
	Unwrap(context []byte, wrapped WrappedDEK) ([]byte, error)
}

// RewrapDEK changes only the wrapping-key envelope. It does not decrypt or
// re-encrypt the opening ciphertext and does not change its content-key epoch
// or commitments. The plaintext DEK is cleared on return on a best-effort
// basis; implementations may retain internal copies.
func RewrapDEK(context []byte, oldWrapper, newWrapper DEKWrapper, old WrappedDEK) (WrappedDEK, error) {
	if len(context) == 0 || oldWrapper == nil || newWrapper == nil || old.KeyID == "" || old.KeyEpoch == 0 || len(old.Blob) == 0 {
		return WrappedDEK{}, ErrKeyWrap
	}
	dek, err := oldWrapper.Unwrap(context, old)
	if err != nil {
		clear(dek)
		return WrappedDEK{}, ErrKeyWrap
	}
	defer clear(dek)
	if len(dek) == 0 {
		return WrappedDEK{}, ErrKeyWrap
	}
	rotated, err := newWrapper.Wrap(context, dek)
	if err != nil {
		clear(rotated.Blob)
		return WrappedDEK{}, ErrKeyWrap
	}
	if rotated.KeyID == "" || rotated.KeyEpoch == 0 || len(rotated.Blob) == 0 {
		clear(rotated.Blob)
		return WrappedDEK{}, ErrKeyWrap
	}
	return rotated, nil
}
