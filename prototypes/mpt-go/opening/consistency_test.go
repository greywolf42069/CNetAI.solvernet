package opening

import (
	"context"
	"crypto"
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
	if err := verifier.VerifyConsistency(context.Background(), 4, 3, emptyRoot, emptyRoot, nil); err == nil {
		t.Fatal("shrinking tree accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := verifier.VerifyConsistency(ctx, 0, 0, emptyRoot, emptyRoot, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled context error=%v", err)
	}
}
