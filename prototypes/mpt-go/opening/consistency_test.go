package opening

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"testing"

	"github.com/transparency-dev/merkle/rfc6962"
	"github.com/transparency-dev/merkle/testonly"
)

func hash32FromBytes(t *testing.T, input []byte) [32]byte {
	t.Helper()
	var result [32]byte
	if len(input) != len(result) {
		t.Fatalf("hash length=%d, want %d", len(input), len(result))
	}
	copy(result[:], input)
	return result
}

func TestRFC9162ConsistencyVerifierAcceptsReferenceTreeProofs(t *testing.T) {
	hasher := rfc6962.New(crypto.SHA256)
	tree := testonly.New(hasher)
	entries := make([][]byte, 24)
	for i := range entries {
		entries[i] = []byte{byte(i), byte(i * 7), byte(i * 13)}
	}
	tree.AppendData(entries...)
	verifier := RFC9162ConsistencyVerifier{}
	emptyRoot := hash32FromBytes(t, hasher.EmptyRoot())
	if err := verifier.VerifyConsistency(context.Background(), 0, tree.Size(), emptyRoot, hash32FromBytes(t, tree.Hash()), nil); err != nil {
		t.Fatalf("empty-tree extension: %v", err)
	}
	for oldSize := uint64(1); oldSize <= tree.Size(); oldSize++ {
		for newSize := oldSize; newSize <= tree.Size(); newSize++ {
			proof, err := tree.ConsistencyProof(oldSize, newSize)
			if err != nil {
				t.Fatalf("proof %d -> %d: %v", oldSize, newSize, err)
			}
			if err := verifier.VerifyConsistency(context.Background(), oldSize, newSize,
				hash32FromBytes(t, tree.HashAt(oldSize)),
				hash32FromBytes(t, tree.HashAt(newSize)), proof); err != nil {
				t.Fatalf("verify %d -> %d: %v", oldSize, newSize, err)
			}
		}
	}
}

func TestRFC9162ConsistencyVerifierRejectsMutatedAndTruncatedProofs(t *testing.T) {
	tree := testonly.New(rfc6962.New(crypto.SHA256))
	for i := 0; i < 17; i++ {
		tree.AppendData([]byte{byte(i), 0xa5})
	}
	oldSize, newSize := uint64(3), uint64(17)
	validProof, err := tree.ConsistencyProof(oldSize, newSize)
	if err != nil {
		t.Fatal(err)
	}
	oldRoot := hash32FromBytes(t, tree.HashAt(oldSize))
	newRoot := hash32FromBytes(t, tree.HashAt(newSize))
	verifier := RFC9162ConsistencyVerifier{}

	if len(validProof) == 0 {
		t.Fatal("fixture consistency proof unexpectedly empty")
	}
	mutated := make([][]byte, len(validProof))
	for i := range validProof {
		mutated[i] = append([]byte(nil), validProof[i]...)
	}
	mutated[0][0] ^= 1
	if err := verifier.VerifyConsistency(context.Background(), oldSize, newSize, oldRoot, newRoot, mutated); err == nil {
		t.Fatal("mutated consistency proof accepted")
	}
	if len(validProof) < 2 {
		t.Fatalf("fixture proof too short for truncation test: %d", len(validProof))
	}
	if err := verifier.VerifyConsistency(context.Background(), oldSize, newSize, oldRoot, newRoot, validProof[:len(validProof)-1]); err == nil {
		t.Fatal("truncated consistency proof accepted")
	}
	wrongRoot := sha256.Sum256([]byte("wrong root"))
	if err := verifier.VerifyConsistency(context.Background(), oldSize, newSize, oldRoot, wrongRoot, validProof); err == nil {
		t.Fatal("wrong new root accepted")
	}
	wrongOldRoot := sha256.Sum256([]byte("wrong old root"))
	if err := verifier.VerifyConsistency(context.Background(), oldSize, newSize, wrongOldRoot, newRoot, validProof); err == nil {
		t.Fatal("wrong old root accepted")
	}
}

func TestRFC9162ConsistencyVerifierHandlesEmptyAndInvalidRanges(t *testing.T) {
	verifier := RFC9162ConsistencyVerifier{}
	emptyRoot := sha256.Sum256(nil)
	if err := verifier.VerifyConsistency(context.Background(), 0, 0, emptyRoot, emptyRoot, nil); err != nil {
		t.Fatalf("empty tree identity: %v", err)
	}
	if err := verifier.VerifyConsistency(context.Background(), 0, 3, [32]byte{}, emptyRoot, nil); err == nil {
		t.Fatal("invalid empty root accepted")
	}
	if err := verifier.VerifyConsistency(context.Background(), 0, 3, emptyRoot, emptyRoot, [][]byte{{1}}); err == nil {
		t.Fatal("non-empty proof from empty tree accepted")
	}
	if err := verifier.VerifyConsistency(context.Background(), 1, 1, [32]byte{}, [32]byte{}, nil); err == nil {
		t.Fatal("zero roots for non-empty tree accepted")
	}
	if err := verifier.VerifyConsistency(context.Background(), 4, 3, emptyRoot, emptyRoot, nil); err == nil {
		t.Fatal("shrinking tree accepted")
	}
	oversizedProof := make([][]byte, maxConsistencyProofNodes+1)
	for i := range oversizedProof {
		oversizedProof[i] = make([]byte, sha256.Size)
	}
	if err := verifier.VerifyConsistency(context.Background(), 1, 2, emptyRoot, emptyRoot, oversizedProof); err == nil {
		t.Fatal("oversized proof accepted")
	}
	malformedNode := [][]byte{{1, 2, 3}}
	if err := verifier.VerifyConsistency(context.Background(), 1, 2, emptyRoot, emptyRoot, malformedNode); err == nil {
		t.Fatal("malformed proof node accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := verifier.VerifyConsistency(ctx, 0, 0, emptyRoot, emptyRoot, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error=%v", err)
	}
}

func TestCheckpointWitnessUsesRFC9162ConsistencyVerifier(t *testing.T) {
	_, logPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	logID := LogIDFromPublicKey(logPublic)
	tree := testonly.New(rfc6962.New(crypto.SHA256))
	tree.AppendData([]byte("opening-1"))
	genesis := checkpointFixture(t, logID, 1, hash32FromBytes(t, tree.HashAt(1)), [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, RFC9162ConsistencyVerifier{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}

	tree.AppendData([]byte("opening-2"), []byte("opening-3"), []byte("opening-4"))
	proof, err := tree.ConsistencyProof(1, 4)
	if err != nil {
		t.Fatal(err)
	}
	next := checkpointFixture(t, logID, 4, hash32FromBytes(t, tree.Hash()), mustCheckpointDigest(t, genesis), 2, logPrivate)
	if _, err := witness.Observe(context.Background(), next, proof); err != nil {
		t.Fatalf("valid RFC9162 checkpoint rejected: %v", err)
	}

	badStore := newMemoryWitnessStateStore()
	badWitness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, RFC9162ConsistencyVerifier{}, badStore, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	mutated := make([][]byte, len(proof))
	for i := range proof {
		mutated[i] = append([]byte(nil), proof[i]...)
	}
	mutated[0][0] ^= 1
	if _, err := badWitness.Observe(context.Background(), next, mutated); err == nil {
		t.Fatal("witness accepted mutated RFC9162 consistency proof")
	}
	if state := badWitness.State(); state.TreeSize != 1 {
		t.Fatalf("witness advanced after invalid proof: %+v", state)
	}
}

func TestCheckpointWitnessUsesEmptyTreeConsistencyBaseCase(t *testing.T) {
	_, logPrivate, _ := ed25519.GenerateKey(rand.Reader)
	logPublic := logPrivate.Public().(ed25519.PublicKey)
	_, witnessPrivate, _ := ed25519.GenerateKey(rand.Reader)
	witnessID := WitnessIDFromPublicKey(witnessPrivate.Public().(ed25519.PublicKey))
	logID := LogIDFromPublicKey(logPublic)
	hasher := rfc6962.New(crypto.SHA256)
	emptyRoot := hash32FromBytes(t, hasher.EmptyRoot())
	genesis := checkpointFixture(t, logID, 0, emptyRoot, [32]byte{}, 1, logPrivate)
	store := newMemoryWitnessStateStore()
	witness, err := NewCheckpointWitness(context.Background(), witnessID, logPublic, witnessPrivate, RFC9162ConsistencyVerifier{}, store, &genesis)
	if err != nil {
		t.Fatal(err)
	}
	tree := testonly.New(hasher)
	tree.AppendData([]byte("first"), []byte("second"))
	next := checkpointFixture(t, logID, 2, hash32FromBytes(t, tree.Hash()), mustCheckpointDigest(t, genesis), 2, logPrivate)
	if _, err := witness.Observe(context.Background(), next, nil); err != nil {
		t.Fatalf("empty-tree extension rejected: %v", err)
	}
}

func mustCheckpointDigest(t *testing.T, checkpoint LogCheckpoint) [32]byte {
	t.Helper()
	digest, err := checkpoint.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func FuzzRFC9162ConsistencyVerifierNoPanic(f *testing.F) {
	f.Add(uint64(1), uint64(2), []byte(make([]byte, 64)))
	f.Add(uint64(0), uint64(1), []byte(nil))
	f.Add(uint64(9), uint64(3), []byte{1, 2, 3})
	f.Fuzz(func(t *testing.T, oldSize, newSize uint64, raw []byte) {
		if len(raw) > 4096 {
			t.Skip()
		}
		proof := make([][]byte, 0, len(raw)/sha256.Size)
		for len(raw) >= sha256.Size {
			proof = append(proof, append([]byte(nil), raw[:sha256.Size]...))
			raw = raw[sha256.Size:]
		}
		oldRoot := sha256.Sum256([]byte("old-root"))
		newRoot := sha256.Sum256(raw)
		_ = (RFC9162ConsistencyVerifier{}).VerifyConsistency(context.Background(), oldSize, newSize, oldRoot, newRoot, proof)
	})
}

func referenceMerkleTreeHash(entries [][]byte) []byte {
	if len(entries) == 0 {
		empty := sha256.Sum256(nil)
		return empty[:]
	}
	if len(entries) == 1 {
		preimage := append([]byte{0}, entries[0]...)
		leaf := sha256.Sum256(preimage)
		return leaf[:]
	}
	k := 1
	for k<<1 < len(entries) {
		k <<= 1
	}
	left := referenceMerkleTreeHash(entries[:k])
	right := referenceMerkleTreeHash(entries[k:])
	preimage := make([]byte, 1, 1+len(left)+len(right))
	preimage[0] = 1
	preimage = append(preimage, left...)
	preimage = append(preimage, right...)
	node := sha256.Sum256(preimage)
	return node[:]
}

func referenceVerifyRFC9162Consistency(first, second uint64, proof [][]byte, firstRoot, secondRoot [32]byte) bool {
	emptyRoot := sha256.Sum256(nil)
	if first == 0 {
		return len(proof) == 0 && firstRoot == emptyRoot &&
			(second == 0 && secondRoot == emptyRoot || second > 0 && secondRoot != ([32]byte{}))
	}
	if first > second {
		return false
	}
	if first == second {
		return len(proof) == 0 && firstRoot == secondRoot
	}
	if len(proof) == 0 {
		return false
	}
	for _, node := range proof {
		if len(node) != sha256.Size {
			return false
		}
	}
	fn, sn := first-1, second-1
	if fn&1 == 1 {
		for fn&1 == 1 {
			fn >>= 1
			sn >>= 1
		}
	}
	var fr, sr []byte
	start := 0
	if first&(first-1) == 0 {
		fr = append([]byte(nil), firstRoot[:]...)
		sr = append([]byte(nil), firstRoot[:]...)
	} else {
		fr = append([]byte(nil), proof[0]...)
		sr = append([]byte(nil), proof[0]...)
		start = 1
	}
	for _, node := range proof[start:] {
		if sn == 0 {
			return false
		}
		if fn&1 == 1 || fn == sn {
			fr = referenceNodeHash(node, fr)
			sr = referenceNodeHash(node, sr)
			if fn&1 == 0 {
				for fn&1 == 0 && fn != 0 {
					fn >>= 1
					sn >>= 1
				}
			}
		} else {
			sr = referenceNodeHash(sr, node)
		}
		fn >>= 1
		sn >>= 1
	}
	return sn == 0 && bytes.Equal(fr, firstRoot[:]) && bytes.Equal(sr, secondRoot[:])
}

func referenceNodeHash(left, right []byte) []byte {
	input := make([]byte, 1, 1+len(left)+len(right))
	input[0] = 1
	input = append(input, left...)
	input = append(input, right...)
	sum := sha256.Sum256(input)
	return sum[:]
}

func TestRFC9162VerifierMatchesIndependentReferenceAlgorithm(t *testing.T) {
	tree := testonly.New(rfc6962.New(crypto.SHA256))
	entries := make([][]byte, 31)
	for i := range entries {
		entries[i] = []byte{byte(i), byte(i * 3), byte(i * 11)}
		tree.AppendData(entries[i])
	}
	verifier := RFC9162ConsistencyVerifier{}
	for size := uint64(0); size <= tree.Size(); size++ {
		wantRoot := referenceMerkleTreeHash(entries[:size])
		if !bytes.Equal(tree.HashAt(size), wantRoot) {
			t.Fatalf("reference Merkle root mismatch at size %d", size)
		}
	}
	for oldSize := uint64(1); oldSize <= tree.Size(); oldSize++ {
		for newSize := oldSize; newSize <= tree.Size(); newSize++ {
			proof, err := tree.ConsistencyProof(oldSize, newSize)
			if err != nil {
				t.Fatalf("proof %d -> %d: %v", oldSize, newSize, err)
			}
			oldRoot := hash32FromBytes(t, tree.HashAt(oldSize))
			newRoot := hash32FromBytes(t, tree.HashAt(newSize))
			referenceOK := referenceVerifyRFC9162Consistency(oldSize, newSize, proof, oldRoot, newRoot)
			adapterErr := verifier.VerifyConsistency(context.Background(), oldSize, newSize, oldRoot, newRoot, proof)
			if !referenceOK || adapterErr != nil {
				t.Fatalf("reference/adapter mismatch for %d -> %d: reference=%v adapter=%v", oldSize, newSize, referenceOK, adapterErr)
			}
		}
	}
}
