package opening

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

var (
	ErrAnchorNotFound = errors.New("opening: generation anchor not found")
	ErrAnchorConflict = errors.New("opening: generation anchor compare-and-swap conflict")
	ErrAnchorMismatch = errors.New("opening: stored opening does not match generation anchor")
)

// AnchorRecord is the independently protected freshness statement for one
// record. Deleted records retain a monotonic tombstone; they must not be
// recreated under the same RecordID.
type AnchorRecord struct {
	RecordID   string
	Generation uint64
	Digest     [32]byte
	Deleted    bool
}

// GenerationAnchor must provide durable, linearizable per-record reads and
// compare-and-swap. Implementations must authenticate callers and protect
// state against rollback independently of the storage being anchored.
type GenerationAnchor interface {
	Load(ctx context.Context, recordID string) (AnchorRecord, error)
	CompareAndSwap(ctx context.Context, recordID string, expected *AnchorRecord, next AnchorRecord) error
}

// AdvanceGenerationAnchor publishes the digest of an already-durable encoded
// object. The caller must persist the immutable object before advancing the
// anchor. If CAS fails, the object is an unanchored orphan and must not be
// treated as committed. A nil expected value means create-only generation 1.
func AdvanceGenerationAnchor(ctx context.Context, anchor GenerationAnchor, expected *AnchorRecord, recordID string, generation uint64, encoded []byte, deleted bool) (AnchorRecord, error) {
	var zero AnchorRecord
	if anchor == nil || recordID == "" || generation == 0 {
		return zero, ErrAnchorMismatch
	}
	if expected == nil {
		if generation != 1 {
			return zero, ErrAnchorConflict
		}
	} else {
		if expected.RecordID != recordID || expected.Generation == ^uint64(0) ||
			generation != expected.Generation+1 || expected.Deleted {
			return zero, ErrAnchorConflict
		}
	}

	if deleted {
		if len(encoded) != 0 {
			return zero, ErrAnchorMismatch
		}
	} else {
		if len(encoded) == 0 {
			return zero, ErrAnchorMismatch
		}
		object, err := DecodeStoredOpening(encoded)
		if err != nil || object.Context.RecordID != recordID || object.StorageGeneration != generation {
			return zero, ErrAnchorMismatch
		}
	}
	next := AnchorRecord{RecordID: recordID, Generation: generation, Deleted: deleted}
	if !deleted {
		next.Digest = sha256.Sum256(encoded)
	}
	if err := anchor.CompareAndSwap(ctx, recordID, expected, next); err != nil {
		return zero, fmt.Errorf("opening: advance generation anchor: %w", err)
	}
	return next, nil
}

// VerifyAnchoredOpening checks the complete encoded object against an
// independently loaded anchor before decoding it. It rejects old snapshots,
// cross-record substitution, and records whose anchor has been tombstoned.
func VerifyAnchoredOpening(ctx context.Context, anchor GenerationAnchor, encoded []byte, expected Context) (StoredOpening, error) {
	var zero StoredOpening
	if anchor == nil || len(encoded) == 0 {
		return zero, ErrAnchorMismatch
	}
	state, err := anchor.Load(ctx, expected.RecordID)
	if err != nil {
		return zero, fmt.Errorf("opening: load generation anchor: %w", err)
	}
	return verifyAnchoredOpeningState(encoded, expected, state)
}

// verifyAnchoredOpeningState verifies against one already-read anchor snapshot.
// This avoids a second anchor read that could spuriously race a concurrent update.
func verifyAnchoredOpeningState(encoded []byte, expected Context, state AnchorRecord) (StoredOpening, error) {
	var zero StoredOpening
	if state.RecordID != expected.RecordID || state.Generation == 0 || state.Deleted ||
		state.Digest != sha256.Sum256(encoded) {
		return zero, ErrAnchorMismatch
	}
	record, err := DecodeStoredOpeningFor(encoded, expected)
	if err != nil {
		return zero, err
	}
	if record.StorageGeneration != state.Generation {
		return zero, ErrAnchorMismatch
	}
	return record, nil
}
