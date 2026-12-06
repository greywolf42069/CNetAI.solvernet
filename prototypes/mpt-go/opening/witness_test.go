package opening

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"testing"
	"sync"
)


type memoryWitnessStateKey struct {
	witnessID [32]byte
	logID     [32]byte
}

type memoryWitnessStateStore struct {
	mu     sync.Mutex
	states map[memoryWitnessStateKey]LogCheckpoint
}

func newMemoryWitnessStateStore() *memoryWitnessStateStore {
	return &memoryWitnessStateStore{states: make(map[memoryWitnessStateKey]LogCheckpoint)}
}

func (s *memoryWitnessStateStore) Load(ctx context.Context, witnessID, logID [32]byte) (LogCheckpoint, error) {
	if err := ctx.Err(); err != nil {
		return LogCheckpoint{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	checkpoint, ok := s.states[memoryWitnessStateKey{witnessID: witnessID, logID: logID}]
	if !ok {
		return LogCheckpoint{}, ErrWitnessStateNotFound
	}
	return cloneCheckpoint(checkpoint), nil
}

func (s *memoryWitnessStateStore) CreateIfAbsent(ctx context.Context, witnessID, logID [32]byte, initial LogCheckpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if witnessID == ([32]byte{}) || initial.LogID != logID {
		return ErrCheckpointInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryWitnessStateKey{witnessID: witnessID, logID: logID}
	if current, ok := s.states[key]; ok {
		currentDigest, _ := current.Digest()
		initialDigest, _ := initial.Digest()
		if currentDigest == initialDigest {
			return nil
		}
		return ErrWitnessStateConflict
	}
	s.states[key] = cloneCheckpoint(initial)
	return nil
}

func (s *memoryWitnessStateStore) CompareAndSwap(ctx context.Context, witnessID, logID, expectedCheckpointHash [32]byte, next LogCheckpoint) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := memoryWitnessStateKey{witnessID: witnessID, logID: logID}
	current, ok := s.states[key]
	if !ok || next.LogID != logID {
		return ErrWitnessStateConflict
	}
	currentDigest, err := current.Digest()
	if err != nil || currentDigest != expectedCheckpointHash || next.TreeSize <= current.TreeSize {
		return ErrWitnessStateConflict
	}
	s.states[key] = cloneCheckpoint(next)
	return nil
}

type allowCheckpointConsistency struct {
	err error
}

func (v allowCheckpointConsistency) VerifyConsistency(_ context.Context, oldSize, newSize uint64, oldRoot, newRoot [32]byte, _ [][]byte) error {
	if v.err != nil {
		return v.err
	}
	if newSize <= oldSize || oldRoot == newRoot {
		return ErrCheckpointInvalid
	}
	return nil
}

func checkpointFixture(t *testing.T, logID [32]byte, size uint64, root, previous [32]byte, timestamp uint64, privateKey ed25519.PrivateKey) LogCheckpoint {
	t.Helper()
	checkpoint, err := SignCheckpoint(LogCheckpoint{
		LogID: logID,
		TreeSize: size,
		RootHash: root,
		PreviousCheckpointHash: previous,
		Timestamp: timestamp,
	}, privateKey)
	if err != nil {
		t.Fatal(err)
	}
	return checkpoint
}

func TestCheckpointWitnessAdvancesAndMakesIdenticalReplayIdempotent(t *testing.T) {
	_, logPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	witnessPublic := witnessPrivate.Public().(ed25519.PublicKey)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPublic)
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	next := checkpointFixture(t, logID, 1, root1, genesisHash, 2, logPrivate)
	attestation, err := witness.Observe(context.Background(), next, nil)
	if err != nil {
		t.Fatal(err)
	}
	nextHash, _ := next.Digest()
	if attestation.CheckpointHash != nextHash ||
		!ed25519.Verify(witnessPublic, witnessAttestationMessage(witnessID, nextHash), attestation.Signature) {
		t.Fatal("witness attestation did not bind the accepted checkpoint")
	}
	replayed, err := witness.Observe(context.Background(), next, nil)
	if err != nil || string(replayed.Signature) != string(attestation.Signature) {
		t.Fatalf("identical checkpoint replay: err=%v", err)
	}
	if state := witness.State(); state.TreeSize != 1 || state.RootHash != root1 {
		t.Fatalf("witness state did not advance: %+v", state)
	}
	restarted, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	if state := restarted.State(); state.TreeSize != 1 || state.RootHash != root1 {
		t.Fatalf("restarted witness did not reload monotonic state: %+v", state)
	}
	if _, err := restarted.Observe(context.Background(), genesis, nil); !errors.Is(err, ErrCheckpointRollback) {
		t.Fatalf("restarted witness accepted rollback: %v", err)
	}
}

func TestCheckpointWitnessRejectsRollbackForkAndWrongPredecessor(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	rootFork := sha256.Sum256([]byte("fork root"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	accepted := checkpointFixture(t, logID, 1, root1, genesisHash, 2, logPrivate)
	if _, err := witness.Observe(context.Background(), accepted, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := witness.Observe(context.Background(), genesis, nil); !errors.Is(err, ErrCheckpointRollback) {
		t.Fatalf("rollback error=%v", err)
	}
	fork := checkpointFixture(t, logID, 1, rootFork, genesisHash, 2, logPrivate)
	if _, err := witness.Observe(context.Background(), fork, nil); !errors.Is(err, ErrCheckpointFork) {
		t.Fatalf("same-size fork error=%v", err)
	}
	wrongPrevious := checkpointFixture(t, logID, 2, sha256.Sum256([]byte("root two")), [32]byte{1}, 3, logPrivate)
	if _, err := witness.Observe(context.Background(), wrongPrevious, nil); !errors.Is(err, ErrCheckpointFork) {
		t.Fatalf("wrong predecessor error=%v", err)
	}
}

func TestCheckpointWitnessDoesNotAdvanceOnInvalidConsistencyProof(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 1, logPrivate)
	consistencyFailure := errors.New("invalid proof")
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{err: consistencyFailure}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	next := checkpointFixture(t, logID, 1, root1, genesisHash, 2, logPrivate)
	if _, err := witness.Observe(context.Background(), next, nil); !errors.Is(err, consistencyFailure) {
		t.Fatalf("consistency error=%v", err)
	}
	if state := witness.State(); state.TreeSize != 0 {
		t.Fatalf("witness advanced after failed proof: %+v", state)
	}
}

func TestCheckpointWitnessRejectsInvalidLogSignature(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	next := checkpointFixture(t, logID, 1, root1, genesisHash, 2, logPrivate)
	next.Signature[0] ^= 1
	if _, err := witness.Observe(context.Background(), next, nil); !errors.Is(err, ErrCheckpointSignature) {
		t.Fatalf("invalid signature error=%v", err)
	}
}

func TestWitnessQuorumThresholdAndUniqueAttestations(t *testing.T) {
	if got, err := RequiredWitnessQuorum(4, 1); err != nil || got != 3 {
		t.Fatalf("quorum n=4 f=1: got=%d err=%v", got, err)
	}
	if got, err := RequiredWitnessQuorum(7, 2); err != nil || got != 5 {
		t.Fatalf("quorum n=7 f=2: got=%d err=%v", got, err)
	}
	if _, err := RequiredWitnessQuorum(3, 1); !errors.Is(err, ErrWitnessQuorum) {
		t.Fatalf("unsafe witness set accepted: %v", err)
	}
	checkpointHash := sha256.Sum256([]byte("checkpoint"))
	keys := make(map[[32]byte]ed25519.PublicKey)
	attestations := make([]WitnessAttestation, 0, 3)
	for i := 0; i < 3; i++ {
		_, privateKey, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		witnessID := WitnessIDFromPublicKey(privateKey.Public().(ed25519.PublicKey))
		keys[witnessID] = privateKey.Public().(ed25519.PublicKey)
		attestations = append(attestations, WitnessAttestation{
			WitnessID: witnessID,
			CheckpointHash: checkpointHash,
			Signature: ed25519.Sign(privateKey, witnessAttestationMessage(witnessID, checkpointHash)),
		})
	}
	if err := VerifyWitnessQuorum(checkpointHash, attestations, keys, 3); err != nil {
		t.Fatal(err)
	}
	if err := VerifyWitnessQuorum(checkpointHash, attestations[:2], keys, 3); !errors.Is(err, ErrWitnessQuorum) {
		t.Fatalf("insufficient quorum error=%v", err)
	}
	invalidSignature := append([]WitnessAttestation(nil), attestations...)
	invalidSignature[0].Signature = append([]byte(nil), invalidSignature[0].Signature...)
	invalidSignature[0].Signature[0] ^= 1
	if err := VerifyWitnessQuorum(checkpointHash, invalidSignature, keys, 3); !errors.Is(err, ErrWitnessQuorum) {
		t.Fatalf("invalid witness signature accepted: %v", err)
	}
	wrongCheckpoint := append([]WitnessAttestation(nil), attestations...)
	wrongCheckpoint[0].CheckpointHash = sha256.Sum256([]byte("different checkpoint"))
	if err := VerifyWitnessQuorum(checkpointHash, wrongCheckpoint, keys, 3); !errors.Is(err, ErrWitnessQuorum) {
		t.Fatalf("wrong checkpoint attestation accepted: %v", err)
	}
	duplicates := append(append([]WitnessAttestation(nil), attestations...), attestations[0])
	if err := VerifyWitnessQuorum(checkpointHash, duplicates, keys, 3); !errors.Is(err, ErrWitnessQuorum) {
		t.Fatalf("duplicate witness accepted: %v", err)
	}
}

func TestCheckpointWitnessRejectsWrongLogAndNonAdvancingTimestamp(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 10, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	_, otherLogPrivate, _ := ed25519.GenerateKey(rand.Reader)
	otherLog := LogIDFromPublicKey(otherLogPrivate.Public().(ed25519.PublicKey))
	wrongLog := checkpointFixture(t, otherLog, 1, root1, genesisHash, 11, otherLogPrivate)
	if _, err := witness.Observe(context.Background(), wrongLog, nil); !errors.Is(err, ErrCheckpointSignature) {
		t.Fatalf("wrong log error=%v", err)
	}
	staleTime := checkpointFixture(t, logID, 1, root1, genesisHash, 10, logPrivate)
	if _, err := witness.Observe(context.Background(), staleTime, nil); !errors.Is(err, ErrCheckpointStale) {
		t.Fatalf("stale timestamp error=%v", err)
	}
	if state := witness.State(); state.TreeSize != 0 {
		t.Fatalf("witness advanced after rejected checkpoint: %+v", state)
	}
}

func TestCheckpointAndWitnessIdentitiesAreBoundToKeys(t *testing.T) {
	store := newMemoryWitnessStateStore()
	logPublic, logPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	witnessPublic, witnessPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPublic)
	if logID == witnessID {
		t.Fatal("log and witness identity domains collided")
	}
	root := sha256.Sum256([]byte("trusted root"))
	checkpoint := checkpointFixture(t, logID, 0, root, [32]byte{}, 1, logPrivate)
	if _, err := NewCheckpointWitness(context.Background(), sha256.Sum256([]byte("wrong witness ID")), logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &checkpoint); !errors.Is(err, ErrCheckpointInvalid) {
		t.Fatalf("mismatched witness identity error=%v", err)
	}
	if _, err := SignCheckpoint(LogCheckpoint{
		LogID: sha256.Sum256([]byte("wrong log ID")),
		RootHash: root,
		Timestamp: 1,
	}, logPrivate); !errors.Is(err, ErrCheckpointInvalid) {
		t.Fatalf("mismatched log identity error=%v", err)
	}
}

func TestWitnessStateStoreCASPreventsStaleWitnessAttestation(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logID := LogIDFromPublicKey(logPublic)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	root0 := sha256.Sum256([]byte("root zero"))
	root1 := sha256.Sum256([]byte("root one"))
	genesis := checkpointFixture(t, logID, 0, root0, [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witnessA, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	witnessB, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	genesisHash, _ := genesis.Digest()
	next := checkpointFixture(t, logID, 1, root1, genesisHash, 2, logPrivate)
	if _, err := witnessA.Observe(context.Background(), next, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := witnessB.Observe(context.Background(), next, nil); !errors.Is(err, ErrWitnessStateConflict) {
		t.Fatalf("stale witness CAS error=%v", err)
	}
	if state := witnessB.State(); state.TreeSize != 0 {
		t.Fatalf("stale witness changed its cache after CAS conflict: %+v", state)
	}
	reloaded, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, allowCheckpointConsistency{}, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	if state := reloaded.State(); state.TreeSize != 1 || state.RootHash != root1 {
		t.Fatalf("reloaded witness state=%+v", state)
	}
}
