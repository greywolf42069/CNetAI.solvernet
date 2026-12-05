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
	ErrCodeHashMismatch = errors.New("authenticated token code hash mismatch")
	ErrCodeHashMismatch = errors.New("authenticated token code hash mismatch")
	ErrStorageValue = errors.New("authenticated storage value mismatch")
	ErrClaimMode    = errors.New("unsupported claim mode")
)

type accountValue struct {
	Nonce       uint64
	Balance     *big.Int
	StorageRoot common.Hash
	CodeHash    common.Hash
}

func validateClaimProofBounds(accountProof, storageProof [][]byte) error {
	if len(accountProof)+len(storageProof) > MaxProofNodes {
		return fmt.Errorf("%w: combined proof node count exceeds %d", ErrBounds, MaxProofNodes)
	}
	total := 0
	for _, proof := range [][][]byte{accountProof, storageProof} {
		for _, node := range proof {
			if len(node) == 0 || len(node) > MaxNodeBytes {
				return fmt.Errorf("%w: proof node size %d", ErrBounds, len(node))
			}
			if len(node) > MaxTotalProofSize-total {
				return fmt.Errorf("%w: combined proof bytes exceed %d", ErrBounds, MaxTotalProofSize)
			}
			total += len(node)
		}
	}
	return nil
}

type ClaimStatus string

const (
	ClaimBalanceIncluded    ClaimStatus = "BalanceIncluded"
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
func DeriveSecureTrieKeys(tokenAddress, account common.Address, mappingBaseSlot common.Hash) (common.Hash, common.Hash) {
	var accountWord [32]byte
	copy(accountWord[12:], account[:])
	mappingEntry := crypto.Keccak256Hash(accountWord[:], mappingBaseSlot[:])
	return crypto.Keccak256Hash(tokenAddress[:]), crypto.Keccak256Hash(mappingEntry[:])
}

// VerifyMappingBalance authenticates the token contract's state-trie account
// before trusting its storage root, then verifies the user's conventional
// Solidity mapping entry inside that contract. expectedCodeHash must come from
// a trusted token/layout registry. A positive expectedBalance requests inclusion;
// nil requests exclusion-only and never means a zero-balance claim.
func VerifyMappingBalance(
	stateRoot common.Hash,
	tokenAddress common.Address,
	account common.Address,
	mappingBaseSlot common.Hash,
	expectedCodeHash common.Hash,
	accountProof [][]byte,
	storageProof [][]byte,
	expectedBalance *big.Int,
) (ClaimResult, error) {
	if expectedBalance != nil {
		if expectedBalance.Sign() <= 0 {
			return ClaimResult{}, ErrClaimMode
		}
		if expectedBalance.BitLen() > 256 {
			return ClaimResult{}, fmt.Errorf("%w: expected balance exceeds uint256", ErrBounds)
		}
	}
	if err := validateClaimProofBounds(accountProof, storageProof); err != nil {
		return ClaimResult{}, err
	}
	accountKey, storageKey := DeriveSecureTrieKeys(tokenAddress, account, mappingBaseSlot)
	accountResult, err := VerifyProof(stateRoot, accountKey[:], accountProof, true)
	if err != nil {
		return ClaimResult{}, fmt.Errorf("%w: %v", ErrAccountProof, err)
	}

	var authenticated accountValue
	if err := rlp.DecodeBytes(accountResult.Value, &authenticated); err != nil {
		return ClaimResult{}, fmt.Errorf("%w: %v", ErrAccountRLP, err)
	}
	if authenticated.Balance == nil || authenticated.Balance.BitLen() > 256 {
		return ClaimResult{}, fmt.Errorf("%w: account balance is not uint256", ErrAccountRLP)
	}
	if expectedCodeHash == (common.Hash{}) || authenticated.CodeHash != expectedCodeHash {
		return ClaimResult{}, ErrCodeHashMismatch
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
			CodeHash:    authenticated.CodeHash,
			Status:      ClaimStateExclusionOnly,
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
	if actual.Sign() <= 0 || actual.BitLen() > 256 || actual.Cmp(expectedBalance) != 0 {
		return ClaimResult{}, fmt.Errorf("%w: got %s, expected %s", ErrStorageValue, actual.String(), expectedBalance.String())
	}
	return ClaimResult{
		StorageRoot: authenticated.StorageRoot,
		CodeHash:    authenticated.CodeHash,
		Status:      ClaimBalanceIncluded,
		Balance:     new(big.Int).Set(&actual),
	}, nil
}
