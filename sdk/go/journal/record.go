// Package journal implements the deterministic record model for SolverNet's
// canonical-history prototype. It does not implement consensus, finality,
// durable storage, or state-transition verification.
package journal

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

const (
	recordDomain = "SOLVERNET/CANONICAL-RECORD/V1\x00"
	maxChainIDBytes = 128
)

// Digest is a fixed-width SHA-256 commitment.
type Digest [32]byte

// IsZero reports whether every byte is zero.
func (d Digest) IsZero() bool {
	var zero Digest
	return d == zero
}

// Record binds a state commitment to its parent, chain, protocol epoch,
// and execution profile. The fixed field layout is the canonical encoding.
type Record struct {
	ChainID            string
	Height             uint64
	ParentHash         Digest
	ProtocolEpoch      uint64
	ProfileDigest      Digest
	TransactionCommit Digest
	StateCommitment   Digest
	EvidenceDigest    Digest
	TransitionDigest  Digest
}

// Validate checks local structural invariants only. It cannot establish
// consensus finality, data availability, or correctness of the state root.
func (r Record) Validate() error {
	if len(r.ChainID) == 0 || len(r.ChainID) > maxChainIDBytes {
		return fmt.Errorf("%w: chain ID length", ErrInvalidRecord)
	}
	if r.ProfileDigest.IsZero() || r.StateCommitment.IsZero() {
		return fmt.Errorf("%w: missing profile or state commitment", ErrInvalidRecord)
	}
	if r.Height == 0 {
		if !r.ParentHash.IsZero() || r.ProtocolEpoch != 0 || !r.TransitionDigest.IsZero() {
			return fmt.Errorf("%w: malformed genesis record", ErrInvalidRecord)
		}
	} else if r.ParentHash.IsZero() {
		return fmt.Errorf("%w: non-genesis record has zero parent", ErrInvalidRecord)
	}
	return nil
}

// CanonicalBytes returns the unique version-1 encoding of a valid record.
// Integers are unsigned big-endian; digests are raw 32-byte values.
func (r Record) CanonicalBytes() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.Grow(len(recordDomain) + 4 + len(r.ChainID) + 8*2 + 32*6)
	out.WriteString(recordDomain)
	if err := binary.Write(&out, binary.BigEndian, uint32(len(r.ChainID))); err != nil {
		return nil, err
	}
	out.WriteString(r.ChainID)
	for _, n := range []uint64{r.Height, r.ProtocolEpoch} {
		if err := binary.Write(&out, binary.BigEndian, n); err != nil {
			return nil, err
		}
	}
	for _, d := range []Digest{
		r.ParentHash,
		r.ProfileDigest,
		r.TransactionCommit,
		r.StateCommitment,
		r.EvidenceDigest,
		r.TransitionDigest,
	} {
		out.Write(d[:])
	}
	return out.Bytes(), nil
}

// Hash computes the domain-separated SHA-256 record identifier.
func (r Record) Hash() (Digest, error) {
	encoded, err := r.CanonicalBytes()
	if err != nil {
		return Digest{}, err
	}
	return Hash(encoded), nil
}
