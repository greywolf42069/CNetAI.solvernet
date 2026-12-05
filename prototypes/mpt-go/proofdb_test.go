package mpt

import (
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestVerifySingleLeafStorageProof(t *testing.T) {
	// Synthetic fixture storage leaf:
	// RLP([compactPath(storageTrieKey), 0x2a]).
	node := common.FromHex("0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a")
	root := crypto.Keccak256Hash(node)
	key := common.FromHex("0xc4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c461600881")

	got, err := VerifyProof(root, key, [][]byte{node}, true)
	if err != nil {
		t.Fatalf("VerifyProof: %v", err)
	}
	if !got.Exists {
		t.Fatal("expected inclusion")
	}
	if string(got.Value) != string([]byte{0x2a}) {
		t.Fatalf("value = %x, want 2a", got.Value)
	}
}

func TestRejectDuplicateNode(t *testing.T) {
	node := []byte{0xc0}
	_, err := newProofDB([][]byte{node, node})
	if !errors.Is(err, ErrDuplicateNode) {
		t.Fatalf("error = %v, want ErrDuplicateNode", err)
	}
}

func TestRejectUnusedExtraNode(t *testing.T) {
	node := common.FromHex("0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a")
	extra := []byte{0xc0}
	root := crypto.Keccak256Hash(node)
	key := common.FromHex("0xc4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c461600881")
	_, err := VerifyProof(root, key, [][]byte{node, extra}, true)
	if !errors.Is(err, ErrUnusedNode) {
		t.Fatalf("error = %v, want ErrUnusedNode", err)
	}
}

func TestEmptyTrieExclusionCompatibility(t *testing.T) {
	key := make([]byte, common.HashLength)
	got, err := VerifyProof(emptyTrieRoot, key, nil, false)
	if err != nil {
		t.Fatalf("empty trie exclusion: %v", err)
	}
	if got.Exists || got.Value != nil {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestEmptyTrieCannotSatisfyInclusion(t *testing.T) {
	key := make([]byte, common.HashLength)
	_, err := VerifyProof(emptyTrieRoot, key, nil, true)
	if !errors.Is(err, ErrExpectedPresent) {
		t.Fatalf("error = %v, want ErrExpectedPresent", err)
	}
}

func TestEmptyProofForNonEmptyRootRejected(t *testing.T) {
	root := common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111")
	key := make([]byte, common.HashLength)
	_, err := VerifyProof(root, key, nil, false)
	if !errors.Is(err, ErrMissingNode) {
		t.Fatalf("error = %v, want ErrMissingNode", err)
	}
}

func TestRejectProofBounds(t *testing.T) {
	key := make([]byte, common.HashLength)
	tooMany := make([][]byte, MaxProofNodes+1)
	_, err := VerifyProof(common.HexToHash("0x01"), key, tooMany, false)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestEmptyTrieRejectsNonEmptyProof(t *testing.T) {
	key := make([]byte, common.HashLength)
	_, err := VerifyProof(emptyTrieRoot, key, [][]byte{{0xc0}}, false)
	if !errors.Is(err, ErrUnusedNode) {
		t.Fatalf("error = %v, want ErrUnusedNode", err)
	}
}
