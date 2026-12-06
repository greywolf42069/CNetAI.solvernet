package opening

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
)

var (
	ErrOpeningObjectNotFound = errors.New("opening: immutable object not found")
	ErrOpeningObjectConflict = errors.New("opening: immutable object digest conflict")
)

// ImmutableOpeningStore is a content-addressed object store. PutIfAbsent must
// be durable before returning nil; an existing digest is an idempotent success
// only when the existing bytes are identical. Implementations must never
// overwrite an object at an existing digest.
type ImmutableOpeningStore interface {
	PutIfAbsent(ctx context.Context, digest [32]byte, encoded []byte) error
	Get(ctx context.Context, digest [32]byte) ([]byte, error)
}

// OpeningRepository coordinates immutable encrypted objects with an external
// freshness anchor. It is a protocol coordinator, not a production storage
// implementation; both dependencies must independently satisfy their contracts.
type OpeningRepository struct {
	Objects ImmutableOpeningStore
	Anchor  GenerationAnchor
}

// Commit persists an immutable object before advancing the external anchor.
// On anchor CAS failure, the object remains an unreferenced orphan and is not
// current. Retrying identical bytes is safe for a content-addressed store.
func (r OpeningRepository) Commit(ctx context.Context, expected *AnchorRecord, record StoredOpening) (AnchorRecord, error) {
	var zero AnchorRecord
	if r.Objects == nil || r.Anchor == nil {
		return zero, ErrAnchorMismatch
	}
	if expected == nil {
		if record.StorageGeneration != 1 {
			return zero, ErrAnchorConflict
		}
	} else if expected.Deleted || expected.Generation == ^uint64(0) ||
		record.Context.RecordID != expected.RecordID ||
		record.StorageGeneration != expected.Generation+1 {
		return zero, ErrAnchorConflict
	}
	encoded, err := record.MarshalBinary()
	if err != nil {
		return zero, err
	}
	digest := sha256.Sum256(encoded)
	if err := r.Objects.PutIfAbsent(ctx, digest, encoded); err != nil {
		return zero, fmt.Errorf("opening: persist immutable object: %w", err)
	}
	return AdvanceGenerationAnchor(ctx, r.Anchor, expected, record.Context.RecordID,
		record.StorageGeneration, encoded, false)
}

// LoadCurrent resolves the external anchor first, then fetches exactly the
// content-addressed object it names and verifies digest, generation, and the
// independently supplied context before returning it.
func (r OpeningRepository) LoadCurrent(ctx context.Context, expected Context) (StoredOpening, error) {
	var zero StoredOpening
	if r.Objects == nil || r.Anchor == nil {
		return zero, ErrAnchorMismatch
	}
	state, err := r.Anchor.Load(ctx, expected.RecordID)
	if err != nil {
		return zero, fmt.Errorf("opening: load current anchor: %w", err)
	}
	if state.Deleted || state.Generation == 0 {
		return zero, ErrAnchorMismatch
	}
	encoded, err := r.Objects.Get(ctx, state.Digest)
	if err != nil {
		return zero, fmt.Errorf("opening: load immutable object: %w", err)
	}
	return VerifyAnchoredOpening(ctx, r.Anchor, encoded, expected)
}

// Delete commits a terminal tombstone. It deliberately does not erase objects:
// backup, replica, and orphan cleanup is a separate retention operation that
// may run only after the tombstone is durably anchored.
func (r OpeningRepository) Delete(ctx context.Context, expected AnchorRecord) (AnchorRecord, error) {
	if r.Anchor == nil || expected.Deleted || expected.Generation == ^uint64(0) {
		return AnchorRecord{}, ErrAnchorConflict
	}
	return AdvanceGenerationAnchor(ctx, r.Anchor, &expected, expected.RecordID,
		expected.Generation+1, nil, true)
}

// VerifyObjectDigest is useful to storage adapters validating a retrieved
// content-addressed object before returning it to a repository caller.
func VerifyObjectDigest(digest [32]byte, encoded []byte) error {
	if len(encoded) == 0 || sha256.Sum256(encoded) != digest {
		return ErrAnchorMismatch
	}
	return nil
}

var _ = bytes.Equal
