// Package mpt implements the narrow SolverNet policy adapter around Geth's
// established Ethereum MPT proof verifier. It intentionally does not implement
// trie traversal, RLP, or Keccak itself.
package mpt

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/trie"
)

var (
	ErrBounds          = errors.New("input exceeds adapter bounds")
	ErrDuplicateNode   = errors.New("duplicate proof node")
	ErrHashCollision   = errors.New("proof node hash collision")
	ErrUnusedNode      = errors.New("proof contains an unused node")
	ErrExpectedPresent = errors.New("proof established absence, expected inclusion")
	ErrExpectedAbsent  = errors.New("proof established inclusion, expected absence")
	ErrMissingNode     = errors.New("proof is incomplete")
	ErrMalformedProof  = errors.New("Geth rejected proof")
)

// Limits are deliberately conservative prototype limits, not production
// limits. They must be recalibrated against real proof distributions before
// any production API adopts them.
const (
	MaxProofNodes     = 256
	MaxNodeBytes      = 4 * 1024
	MaxTotalProofSize = 512 << 10
)

var emptyTrieRoot = common.HexToHash("0x56e81f171bcc55a6ff8345e692c0f86e5b48e01b996cadc001622fb5e363b421")

type Result struct {
	Value  []byte
	Exists bool
}

type proofDB struct {
	nodes   map[common.Hash][]byte
	used    map[common.Hash]struct{}
	missing map[common.Hash]struct{}
}

func newProofDB(rawNodes [][]byte) (*proofDB, error) {
	if len(rawNodes) > MaxProofNodes {
		return nil, fmt.Errorf("%w: node count %d > %d", ErrBounds, len(rawNodes), MaxProofNodes)
	}
	db := &proofDB{
		nodes:   make(map[common.Hash][]byte, len(rawNodes)),
		used:    make(map[common.Hash]struct{}, len(rawNodes)),
		missing: make(map[common.Hash]struct{}),
	}
	total := 0
	for i, raw := range rawNodes {
		if len(raw) == 0 || len(raw) > MaxNodeBytes {
			return nil, fmt.Errorf("%w: node %d has %d bytes", ErrBounds, i, len(raw))
		}
		total += len(raw)
		if total > MaxTotalProofSize {
			return nil, fmt.Errorf("%w: aggregate bytes exceed %d", ErrBounds, MaxTotalProofSize)
		}
		hash := crypto.Keccak256Hash(raw)
		if prior, ok := db.nodes[hash]; ok {
			if bytes.Equal(prior, raw) {
				return nil, fmt.Errorf("%w: node %d", ErrDuplicateNode, i)
			}
			return nil, fmt.Errorf("%w: node %d", ErrHashCollision, i)
		}
		db.nodes[hash] = append([]byte(nil), raw...)
	}
	return db, nil
}

// Has implements ethdb.KeyValueReader. Has is intentionally observational;
// only Get marks a node as consumed by Geth's proof traversal.
func (db *proofDB) Has(key []byte) (bool, error) {
	if len(key) != common.HashLength {
		return false, nil
	}
	var hash common.Hash
	copy(hash[:], key)
	_, ok := db.nodes[hash]
	return ok, nil
}

// Get implements ethdb.KeyValueReader. Return a copy so callers cannot mutate
// the immutable proof corpus held by the adapter.
func (db *proofDB) Get(key []byte) ([]byte, error) {
	if len(key) != common.HashLength {
		return nil, nil
	}
	var hash common.Hash
	copy(hash[:], key)
	raw, ok := db.nodes[hash]
	if !ok {
		db.missing[hash] = struct{}{}
		return nil, nil
	}
	db.used[hash] = struct{}{}
	return append([]byte(nil), raw...), nil
}

// VerifyProof delegates trie traversal and node decoding to Geth. key must
// already be the secure-trie key (e.g. keccak(address) or
// keccak(abi.encode(account, mappingSlot))). expectedPresent is an explicit
// caller expectation, not inferred from a claimed balance.
func VerifyProof(root common.Hash, key []byte, rawNodes [][]byte, expectedPresent bool) (Result, error) {
	if len(key) != common.HashLength {
		return Result{}, fmt.Errorf("%w: secure trie key must be 32 bytes", ErrBounds)
	}
	if root == emptyTrieRoot {
		if len(rawNodes) != 0 {
			return Result{}, fmt.Errorf("%w: canonical empty trie requires an empty proof", ErrUnusedNode)
		}
		if expectedPresent {
			return Result{}, ErrExpectedPresent
		}
		return Result{Exists: false}, nil
	}
	if len(rawNodes) == 0 {
		return Result{}, fmt.Errorf("%w: empty proof for non-empty root", ErrMissingNode)
	}

	db, err := newProofDB(rawNodes)
	if err != nil {
		return Result{}, err
	}
	value, err := trie.VerifyProof(root, key, db)
	if err != nil {
		if len(db.missing) != 0 {
			return Result{}, fmt.Errorf("%w: %v", ErrMissingNode, err)
		}
		return Result{}, fmt.Errorf("%w: %v", ErrMalformedProof, err)
	}
	if len(db.used) != len(db.nodes) {
		return Result{}, fmt.Errorf("%w: used %d of %d nodes", ErrUnusedNode, len(db.used), len(db.nodes))
	}

	result := Result{Value: append([]byte(nil), value...), Exists: value != nil}
	if result.Exists != expectedPresent {
		if result.Exists {
			return Result{}, ErrExpectedAbsent
		}
		return Result{}, ErrExpectedPresent
	}
	return result, nil
}
