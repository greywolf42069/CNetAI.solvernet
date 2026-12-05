package mpt

import (
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

func TestNonEmptyTrieExclusion(t *testing.T) {
	node := common.FromHex("0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a")
	root := crypto.Keccak256Hash(node)
	missingKey := make([]byte, common.HashLength)
	missingKey[0] = 0xff
	got, err := VerifyProof(root, missingKey, [][]byte{node}, false)
	if err != nil {
		t.Fatalf("non-empty exclusion: %v", err)
	}
	if got.Exists || got.Value != nil {
		t.Fatalf("unexpected exclusion result: %#v", got)
	}
}

func TestMalformedRootNodeRejected(t *testing.T) {
	node := []byte{0xc0}
	root := crypto.Keccak256Hash(node)
	key := make([]byte, common.HashLength)
	_, err := VerifyProof(root, key, [][]byte{node}, false)
	if !errors.Is(err, ErrMalformedProof) {
		t.Fatalf("error = %v, want ErrMalformedProof", err)
	}
}

func TestRejectOversizedNode(t *testing.T) {
	node := make([]byte, MaxNodeBytes+1)
	_, err := newProofDB([][]byte{node})
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestRejectAggregateProofSize(t *testing.T) {
	node := make([]byte, MaxNodeBytes)
	nodes := make([][]byte, MaxTotalProofSize/MaxNodeBytes+1)
	for i := range nodes {
		nodes[i] = append([]byte(nil), node...)
		nodes[i][0] = byte(i)
	}
	_, err := newProofDB(nodes)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestMissingHashedChildIsClassifiedAsIncomplete(t *testing.T) {
	childHash := crypto.Keccak256Hash([]byte{0xc0})
	children := make([][]byte, 17)
	children[0] = childHash[:]
	rootNode, err := rlp.EncodeToBytes(children)
	if err != nil {
		t.Fatal(err)
	}
	root := crypto.Keccak256Hash(rootNode)
	key := make([]byte, common.HashLength) // first nibble selects branch child zero
	_, err = VerifyProof(root, key, [][]byte{rootNode}, false)
	if !errors.Is(err, ErrMissingNode) {
		t.Fatalf("error = %v, want ErrMissingNode", err)
	}
}

func TestNonEmptyExclusionCannotSatisfyInclusion(t *testing.T) {
	node := common.FromHex("0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a")
	root := crypto.Keccak256Hash(node)
	missingKey := make([]byte, common.HashLength)
	missingKey[0] = 0xff
	_, err := VerifyProof(root, missingKey, [][]byte{node}, true)
	if !errors.Is(err, ErrExpectedPresent) {
		t.Fatalf("error = %v, want ErrExpectedPresent", err)
	}
}
