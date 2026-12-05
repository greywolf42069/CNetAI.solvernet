package mpt

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

var (
	ErrAccountProof = errors.New("account proof verification failed")
	ErrAccountRLP   = errors.New("authenticated account value is invalid")
	ErrCodeHash     = errors.New("authenticated token code hash mismatch")
	ErrStorageValue = errors.New("authenticated storage value mismatch")
	ErrClaimMode    = errors.New("unsupported claim mode")
)

type accountValue struct {
	Nonce       uint64
	Balance     *big.Int
	StorageRoot common.Hash
	CodeHash    common.Hash
}

type ClaimResult struct {
	StorageRoot common.Hash
	CodeHash    common.Hash
	Status      string
	Balance     *big.Int
}

// DeriveSecureTrieKeys derives the Ethereum secure account key and the secure
// storage key for Solidity mapping(address => uint256) at mappingSlot.
// The first Keccak hashes abi.encode(account, mappingSlot); the second hashes
// the resulting 32-byte storage slot for the secure storage trie.
func DeriveSecureTrieKeys(account common.Address, mappingSlot common.Hash) (common.Hash, common.Hash) {
	var accountWord [32]byte
	copy(accountWord[12:], account[:])
	mappingEntry := crypto.Keccak256Hash(accountWord[:], mappingSlot[:])
	return crypto.Keccak256Hash(account[:]), crypto.Keccak256Hash(mappingEntry[:])
}

// VerifyMappingBalance authenticates the account before trusting its storage
// root, then verifies the conventional Solidity mapping slot. expectedBalance
// must be positive for an inclusion claim. nil means state-exclusion-only; it
// never means "zero balance". Token code hash policy remains a caller-owned
// registry check against the returned authenticated CodeHash.
func VerifyMappingBalance(
	stateRoot common.Hash,
	account common.Address,
	mappingSlot common.Hash,
	accountProof [][]byte,
	storageProof [][]byte,
	expectedBalance *big.Int,
) (ClaimResult, error) {
	if expectedBalance != nil && expectedBalance.Sign() <= 0 {
		return ClaimResult{}, ErrClaimMode
	}
	accountKey, storageKey := DeriveSecureTrieKeys(account, mappingSlot)
	accountResult, err := VerifyProof(stateRoot, accountKey[:], accountProof, true)
	if err != nil {
		return ClaimResult{}, fmt.Errorf("%w: %v", ErrAccountProof, err)
	}

	var authenticated accountValue
	if err := rlp.DecodeBytes(accountResult.Value, &authenticated); err != nil {
		return ClaimResult{}, fmt.Errorf("%w: %v", ErrAccountRLP, err)
	}

	if expectedBalance == nil {
		absent, err := VerifyProof(authenticated.StorageRoot, storageKey[:], storageProof, false)
		if err != nil {
			return ClaimResult{}, fmt.Errorf("%w: %v", ErrStorageValue, err)
		}
		if absent.Exists {
			return ClaimResult{}, ErrExpectedAbsent
		}
		return ClaimResult{
			StorageRoot: authenticated.StorageRoot,
			CodeHash: authenticated.CodeHash,
			Status: "StateExclusionOnly",
		}, nil
	}
	storageResult, err := VerifyProof(authenticated.StorageRoot, storageKey[:], storageProof, true)
	if err != nil {
		return ClaimResult{}, fmt.Errorf("%w: %v", ErrStorageValue, err)
	}
	var actual big.Int
	if err := rlp.DecodeBytes(storageResult.Value, &actual); err != nil {
		return ClaimResult{}, fmt.Errorf("%w: non-canonical storage scalar: %v", ErrStorageValue, err)
	}
	if actual.Sign() <= 0 || actual.Cmp(expectedBalance) != 0 {
		return ClaimResult{}, fmt.Errorf("%w: got %s, expected %s", ErrStorageValue, actual.String(), expectedBalance.String())
	}
	return ClaimResult{
		StorageRoot: authenticated.StorageRoot,
		CodeHash: authenticated.CodeHash,
		Status: "BalanceIncluded",
		Balance: new(big.Int).Set(&actual),
	}, nil
}
