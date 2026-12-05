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
	ErrStorageValue = errors.New("authenticated storage value mismatch")
	ErrClaimMode    = errors.New("unsupported claim mode")
)

type accountValue struct {
	Nonce       uint64
	Balance     *big.Int
	StorageRoot common.Hash
	CodeHash    common.Hash
}

type ClaimStatus string

const (
	ClaimBalanceIncluded ClaimStatus = "BalanceIncluded"
	ClaimStateExclusionOnly ClaimStatus = "StateExclusionOnly"
)

type ClaimResult struct {
	StorageRoot common.Hash
	CodeHash    common.Hash
	Status      ClaimStatus
	Balance     *big.Int
}

// DeriveSecureTrieKeys derives the secure state-trie key for the token contract
// account and the secure storage-trie key for the user's mapping entry. The
// contract account key hashes tokenAddress[20]. The mapping slot hashes
// abi.encode(account, mappingSlot), then the storage key hashes that 32-byte slot.
func DeriveSecureTrieKeys(tokenAddress, account common.Address, mappingSlot common.Hash) (common.Hash, common.Hash) {
	var accountWord [32]byte
	copy(accountWord[12:], account[:])
	mappingEntry := crypto.Keccak256Hash(accountWord[:], mappingSlot[:])
	return crypto.Keccak256Hash(tokenAddress[:]), crypto.Keccak256Hash(mappingEntry[:])
}

// VerifyMappingBalance authenticates the token contract's state-trie account
// before trusting its storage root, then verifies the user's conventional
// Solidity mapping slot inside that contract. expectedBalance must be positive
// for an inclusion claim. nil means state-exclusion-only; it
// never means "zero balance". Token code hash policy remains a caller-owned
// registry check against the returned authenticated CodeHash.
func VerifyMappingBalance(
	stateRoot common.Hash,
	tokenAddress common.Address,
	account common.Address,
	mappingSlot common.Hash,
	accountProof [][]byte,
	storageProof [][]byte,
	expectedBalance *big.Int,
) (ClaimResult, error) {
	if expectedBalance != nil && expectedBalance.Sign() <= 0 {
		return ClaimResult{}, ErrClaimMode
	}
	accountKey, storageKey := DeriveSecureTrieKeys(tokenAddress, account, mappingSlot)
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
			Status: ClaimStateExclusionOnly,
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
		Status: ClaimBalanceIncluded,
		Balance: new(big.Int).Set(&actual),
	}, nil
}
