package journal

import (
	"errors"
	"fmt"
)

var (
	ErrInvalidRecord = errors.New("invalid canonical record")
	ErrInvalidAppend = errors.New("invalid history append")
	ErrEmptyHistory  = errors.New("history is empty")
)

// History is a minimal in-memory append-only history validator.
// It is a deterministic prototype, not a consensus or durable storage engine.
type History struct {
	records []Record
	hashes  []Digest
}

// NewHistory returns an empty history.
func NewHistory() *History { return &History{} }

// Append validates and appends a record. It rejects parent/height gaps,
// chain-ID changes, and profile changes without an explicit epoch transition.
func (h *History) Append(r Record) (Digest, error) {
	if err := r.Validate(); err != nil {
		return Digest{}, err
	}
	if len(h.records) == 0 {
		if r.Height != 0 {
			return Digest{}, fmt.Errorf("%w: first record must be genesis", ErrInvalidAppend)
		}
	} else {
		prev := h.records[len(h.records)-1]
		prevHash := h.hashes[len(h.hashes)-1]
		if r.ChainID != prev.ChainID {
			return Digest{}, fmt.Errorf("%w: chain ID changed", ErrInvalidAppend)
		}
		if prev.Height == ^uint64(0) || r.Height != prev.Height+1 {
			return Digest{}, fmt.Errorf("%w: non-contiguous height", ErrInvalidAppend)
		}
		if r.ParentHash != prevHash {
			return Digest{}, fmt.Errorf("%w: parent hash mismatch", ErrInvalidAppend)
		}
		if r.ProtocolEpoch == prev.ProtocolEpoch {
			if r.ProfileDigest != prev.ProfileDigest || !r.TransitionDigest.IsZero() {
				return Digest{}, fmt.Errorf("%w: profile changed or transition supplied without epoch change", ErrInvalidAppend)
			}
		} else {
			if prev.ProtocolEpoch == ^uint64(0) || r.ProtocolEpoch != prev.ProtocolEpoch+1 {
				return Digest{}, fmt.Errorf("%w: protocol epoch must advance by exactly one", ErrInvalidAppend)
			}
			if r.TransitionDigest.IsZero() || r.ProfileDigest == prev.ProfileDigest {
				return Digest{}, fmt.Errorf("%w: epoch change requires new profile and transition commitment", ErrInvalidAppend)
			}
		}
	}
	hash, err := r.Hash()
	if err != nil {
		return Digest{}, err
	}
	h.records = append(h.records, r)
	h.hashes = append(h.hashes, hash)
	return hash, nil
}

// Head returns the latest record and its hash.
func (h *History) Head() (Record, Digest, error) {
	if len(h.records) == 0 {
		return Record{}, Digest{}, ErrEmptyHistory
	}
	last := len(h.records) - 1
	return h.records[last], h.hashes[last], nil
}

// Records returns a defensive copy of the accepted record sequence.
func (h *History) Records() []Record {
	out := make([]Record, len(h.records))
	copy(out, h.records)
	return out
}
