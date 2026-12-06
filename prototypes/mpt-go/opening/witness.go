package opening

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
)

var (
	ErrCheckpointInvalid = errors.New("opening: invalid anchor checkpoint")
	ErrCheckpointSignature = errors.New("opening: invalid anchor checkpoint signature")
	ErrCheckpointRollback = errors.New("opening: anchor checkpoint rollback")
	ErrCheckpointFork = errors.New("opening: anchor checkpoint fork")
	ErrCheckpointStale = errors.New("opening: anchor checkpoint timestamp did not advance")
	ErrWitnessQuorum = errors.New("opening: witness quorum not satisfied")
	ErrWitnessStateNotFound = errors.New("opening: witness state not found")
	ErrWitnessStateConflict = errors.New("opening: witness state compare-and-swap conflict")
)

var checkpointDomain = []byte("CNetAI.SolverNet/ANCHOR-CHECKPOINT/v1\x00")
var checkpointDigestDomain = []byte("CNetAI.SolverNet/ANCHOR-CHECKPOINT-DIGEST/v1\x00")
var witnessAttestationDomain = []byte("CNetAI.SolverNet/ANCHOR-WITNESS-ATTESTATION/v1\x00")

// LogCheckpoint is a signed statement about one append-only log state. The
// checkpoint commits to the log identity, tree size, root, predecessor
// checkpoint, and timestamp. ConsistencyProof is supplied separately to the
// witness verifier and is not part of the signed checkpoint object.
type LogCheckpoint struct {
	LogID                  [32]byte
	TreeSize               uint64
	RootHash               [32]byte
	PreviousCheckpointHash [32]byte
	Timestamp              uint64
	Signature              []byte
}

// SignedBytes returns the canonical domain-separated message signed by the log.
func (c LogCheckpoint) SignedBytes() ([]byte, error) {
	if c.LogID == ([32]byte{}) || c.RootHash == ([32]byte{}) || c.Timestamp == 0 {
		return nil, ErrCheckpointInvalid
	}
	out := make([]byte, 0, len(checkpointDomain)+2+32+8+32+32+8)
	out = append(out, checkpointDomain...)
	var version [2]byte
	binary.BigEndian.PutUint16(version[:], 1)
	out = append(out, version[:]...)
	out = append(out, c.LogID[:]...)
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], c.TreeSize)
	out = append(out, size[:]...)
	out = append(out, c.RootHash[:]...)
	out = append(out, c.PreviousCheckpointHash[:]...)
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], c.Timestamp)
	out = append(out, timestamp[:]...)
	return out, nil
}

// Digest identifies the complete signed checkpoint, including its signature.
func (c LogCheckpoint) Digest() ([32]byte, error) {
	var zero [32]byte
	message, err := c.SignedBytes()
	if err != nil || len(c.Signature) != ed25519.SignatureSize {
		return zero, ErrCheckpointInvalid
	}
	h := sha256.New()
	_, _ = h.Write(checkpointDigestDomain)
	_, _ = h.Write(message)
	_, _ = h.Write(c.Signature)
	copy(zero[:], h.Sum(nil))
	return zero, nil
}

// SignCheckpoint signs the canonical checkpoint fields using the log key.
func SignCheckpoint(checkpoint LogCheckpoint, privateKey ed25519.PrivateKey) (LogCheckpoint, error) {
	if len(privateKey) != ed25519.PrivateKeySize ||
		checkpoint.LogID != LogIDFromPublicKey(privateKey.Public().(ed25519.PublicKey)) {
		return LogCheckpoint{}, ErrCheckpointInvalid
	}
	message, err := checkpoint.SignedBytes()
	if err != nil {
		return LogCheckpoint{}, err
	}
	checkpoint.Signature = ed25519.Sign(privateKey, message)
	return checkpoint, nil
}

// ConsistencyProofVerifier verifies that a new Merkle tree is an append-only
// extension of the previously witnessed tree. A concrete RFC 9162 proof
// backend is deliberately injected and has not yet been selected.
type ConsistencyProofVerifier interface {
	VerifyConsistency(ctx context.Context, oldSize, newSize uint64, oldRoot, newRoot [32]byte, proof [][]byte) error
}

// WitnessAttestation is a witness signature over one complete checkpoint digest.
type WitnessAttestation struct {
	WitnessID     [32]byte
	CheckpointHash [32]byte
	Signature     []byte
}

// WitnessStateStore is the durable monotonic state boundary for one witness
// and log pair. Production implementations must provide linearizable CAS and
// independent rollback resistance; a local snapshot-restorable database is
// not sufficient.
type WitnessStateStore interface {
	Load(ctx context.Context, witnessID, logID [32]byte) (LogCheckpoint, error)
	CreateIfAbsent(ctx context.Context, witnessID, logID [32]byte, initial LogCheckpoint) error
	CompareAndSwap(ctx context.Context, witnessID, logID, expectedCheckpointHash [32]byte, next LogCheckpoint) error
}

// CheckpointWitness caches the latest checkpoint while relying on a
// WitnessStateStore for monotonic persistence. The in-memory test store is not
// a production trust anchor. Production witness state must be durable and
// independently protected against rollback.
type CheckpointWitness
// state must be durably monotonic and independently administered; this type is
// only a deterministic protocol model.
type CheckpointWitness struct {
	mu             sync.Mutex
	witnessID      [32]byte
	logPublicKey   ed25519.PublicKey
	witnessPrivate ed25519.PrivateKey
	verifier       ConsistencyProofVerifier
	stateStore     WitnessStateStore
	state          LogCheckpoint
	stateDigest    [32]byte
}

// NewCheckpointWitness bootstraps a witness from an independently trusted,
// validly signed checkpoint. The bootstrap checkpoint is a trust-on-first-use
// input and must be provisioned out-of-band.
func NewCheckpointWitness(ctx context.Context, witnessID [32]byte, logPublicKey ed25519.PublicKey, witnessPrivate ed25519.PrivateKey, verifier ConsistencyProofVerifier, stateStore WitnessStateStore, bootstrap *LogCheckpoint) (*CheckpointWitness, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(logPublicKey) != ed25519.PublicKeySize || len(witnessPrivate) != ed25519.PrivateKeySize ||
		witnessID != WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey)) ||
		verifier == nil || stateStore == nil {
		return nil, ErrCheckpointInvalid
	}
	logID := LogIDFromPublicKey(logPublicKey)
	current, err := stateStore.Load(ctx, witnessID, logID)
	if errors.Is(err, ErrWitnessStateNotFound) {
		if bootstrap == nil || !VerifyLogCheckpoint(*bootstrap, logPublicKey) {
			return nil, ErrCheckpointInvalid
		}
		if err := stateStore.CreateIfAbsent(ctx, witnessID, logID, *bootstrap); err != nil {
			if !errors.Is(err, ErrWitnessStateConflict) {
				return nil, fmt.Errorf("opening: initialize witness state: %w", err)
			}
			current, err = stateStore.Load(ctx, witnessID, logID)
		} else {
			current = cloneCheckpoint(*bootstrap)
			err = nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("opening: load witness state: %w", err)
	}
	if !VerifyLogCheckpoint(current, logPublicKey) || current.LogID != logID {
		return nil, ErrCheckpointInvalid
	}
	digest, err := current.Digest()
	if err != nil {
		return nil, err
	}
	return &CheckpointWitness{
		witnessID: witnessID,
		logPublicKey: append(ed25519.PublicKey(nil), logPublicKey...),
		witnessPrivate: append(ed25519.PrivateKey(nil), witnessPrivate...),
		verifier: verifier,
		stateStore: stateStore,
		state: cloneCheckpoint(current),
		stateDigest: digest,
	}, nil
}

// Observe verifies a checkpoint and its consistency proof before monotonically
// advancing witness state. Replaying the identical checkpoint is idempotent.
func (w *CheckpointWitness) Observe(ctx context.Context, next LogCheckpoint, proof [][]byte) (WitnessAttestation, error) {
	var zero WitnessAttestation
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	if !VerifyLogCheckpoint(next, w.logPublicKey) || next.LogID != w.state.LogID {
		return zero, ErrCheckpointSignature
	}
	nextDigest, err := next.Digest()
	if err != nil {
		return zero, err
	}
	if next.TreeSize < w.state.TreeSize {
		return zero, ErrCheckpointRollback
	}
	if next.TreeSize == w.state.TreeSize {
		if nextDigest != w.stateDigest {
			return zero, ErrCheckpointFork
		}
		return w.attest(nextDigest), nil
	}
	if next.PreviousCheckpointHash != w.stateDigest {
		return zero, ErrCheckpointFork
	}
	if next.Timestamp <= w.state.Timestamp {
		return zero, ErrCheckpointStale
	}
	if err := w.verifier.VerifyConsistency(ctx, w.state.TreeSize, next.TreeSize, w.state.RootHash, next.RootHash, proof); err != nil {
		return zero, fmt.Errorf("opening: checkpoint consistency proof: %w", err)
	}

	if err := w.stateStore.CompareAndSwap(ctx, w.witnessID, w.state.LogID, w.stateDigest, next); err != nil {
		return zero, fmt.Errorf("opening: persist witness checkpoint: %w", err)
	}
	attestation := w.attest(nextDigest)
	w.state = cloneCheckpoint(next)
	w.stateDigest = nextDigest
	return attestation, nil
}

// State returns a defensive copy of the latest checkpoint retained by witness.
func (w *CheckpointWitness) State() LogCheckpoint {
	w.mu.Lock()
	defer w.mu.Unlock()
	return cloneCheckpoint(w.state)
}

func (w *CheckpointWitness) attest(checkpointHash [32]byte) WitnessAttestation {
	message := witnessAttestationMessage(w.witnessID, checkpointHash)
	return WitnessAttestation{
		WitnessID: w.witnessID,
		CheckpointHash: checkpointHash,
		Signature: ed25519.Sign(w.witnessPrivate, message),
	}
}

// VerifyLogCheckpoint verifies the log signature over canonical checkpoint fields.
func VerifyLogCheckpoint(checkpoint LogCheckpoint, publicKey ed25519.PublicKey) bool {
	if len(publicKey) != ed25519.PublicKeySize || checkpoint.LogID != LogIDFromPublicKey(publicKey) ||
		len(checkpoint.Signature) != ed25519.SignatureSize {
		return false
	}
	message, err := checkpoint.SignedBytes()
	return err == nil && ed25519.Verify(publicKey, message, checkpoint.Signature)
}

// RequiredWitnessQuorum returns the minimum quorum whose any two sets intersect
// in more than maxByzantine witnesses, while still allowing maxByzantine
// witnesses to be unavailable. It requires n > 3f.
func RequiredWitnessQuorum(n, maxByzantine int) (int, error) {
	if n <= 0 || maxByzantine < 0 || 3*maxByzantine >= n {
		return 0, ErrWitnessQuorum
	}
	return (n+maxByzantine)/2 + 1, nil
}

// VerifyWitnessQuorum verifies unique witness attestations for one checkpoint.
// The caller must derive threshold using RequiredWitnessQuorum and provision
// the public keys from an independently authenticated witness registry.
func VerifyWitnessQuorum(checkpointHash [32]byte, attestations []WitnessAttestation, publicKeys map[[32]byte]ed25519.PublicKey, threshold int) error {
	if checkpointHash == ([32]byte{}) || threshold <= 0 || threshold > len(publicKeys) {
		return ErrWitnessQuorum
	}
	seen := make(map[[32]byte]struct{}, len(attestations))
	valid := 0
	for _, attestation := range attestations {
		if attestation.CheckpointHash != checkpointHash {
			continue
		}
		if _, duplicate := seen[attestation.WitnessID]; duplicate {
			return ErrWitnessQuorum
		}
		seen[attestation.WitnessID] = struct{}{}
		publicKey, ok := publicKeys[attestation.WitnessID]
		if !ok || len(publicKey) != ed25519.PublicKeySize ||
			WitnessIDFromPublicKey(publicKey) != attestation.WitnessID ||
			len(attestation.Signature) != ed25519.SignatureSize {
			continue
		}
		if ed25519.Verify(publicKey, witnessAttestationMessage(attestation.WitnessID, checkpointHash), attestation.Signature) {
			valid++
		}
	}
	if valid < threshold {
		return ErrWitnessQuorum
	}
	return nil
}

// LogIDFromPublicKey and WitnessIDFromPublicKey bind stable identities to
// their Ed25519 keys with distinct domain separators.
func LogIDFromPublicKey(publicKey ed25519.PublicKey) [32]byte {
	return keyedIdentityHash("CNetAI.SolverNet/ANCHOR-LOG-ID/v1\x00", publicKey)
}

func WitnessIDFromPublicKey(publicKey ed25519.PublicKey) [32]byte {
	return keyedIdentityHash("CNetAI.SolverNet/ANCHOR-WITNESS-ID/v1\x00", publicKey)
}

func keyedIdentityHash(domain string, publicKey ed25519.PublicKey) [32]byte {
	if len(publicKey) != ed25519.PublicKeySize {
		return [32]byte{}
	}
	h := sha256.New()
	_, _ = h.Write([]byte(domain))
	_, _ = h.Write(publicKey)
	var result [32]byte
	copy(result[:], h.Sum(nil))
	return result
}

func witnessAttestationMessage(witnessID, checkpointHash [32]byte) []byte {
	message := make([]byte, 0, len(witnessAttestationDomain)+64)
	message = append(message, witnessAttestationDomain...)
	message = append(message, witnessID[:]...)
	message = append(message, checkpointHash[:]...)
	return message
}

func cloneCheckpoint(checkpoint LogCheckpoint) LogCheckpoint {
	checkpoint.Signature = bytes.Clone(checkpoint.Signature)
	return checkpoint
}
