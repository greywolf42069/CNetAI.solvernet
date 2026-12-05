package mpt

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type fixture struct {
	ClaimMode       string `json:"claimMode"`
	Account         string `json:"account"`
	ExpectedBalance *string `json:"expectedBalance"`
	ExecutionHeader struct {
		StateRoot string `json:"stateRoot"`
	} `json:"executionHeader"`
	Token struct {
		Address      string `json:"address"`
		RuntimeCodeHash string `json:"runtimeCodeHash"`
		LayoutProfile struct {
			MappingSlot string `json:"mappingSlot"`
		} `json:"layoutProfile"`
	} `json:"token"`
	AccountProof []string `json:"accountProof"`
	StorageProof []string `json:"storageProof"`
	Derived struct {
		AccountTrieKey string `json:"accountTrieKey"`
		StorageRoot string `json:"storageRoot"`
	} `json:"derived"`
}

func readFixture(t *testing.T, name string) fixture {
	t.Helper()
	raw, err := os.ReadFile("../../test/fixtures/mpt/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func decodeNodes(t *testing.T, encoded []string) [][]byte {
	t.Helper()
	nodes := make([][]byte, len(encoded))
	for i, value := range encoded {
		b, err := hex.DecodeString(strings.TrimPrefix(value, "0x"))
		if err != nil {
			t.Fatal(err)
		}
		nodes[i] = b
	}
	return nodes
}

func TestPositiveBalanceFixtureEndToEnd(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	slot, err := strconv.ParseUint(f.Token.LayoutProfile.MappingSlot, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	expected, ok := new(big.Int).SetString(*f.ExpectedBalance, 10)
	if !ok {
		t.Fatal("invalid expected balance")
	}
	accountKey, storageKey := DeriveSecureTrieKeys(
		common.HexToAddress(f.Account),
		common.BigToHash(new(big.Int).SetUint64(slot)),
	)
	if accountKey != common.HexToHash(f.Derived.AccountTrieKey) {
		var padded [32]byte
		addr := common.HexToAddress(f.Account)
		tokenAddr := common.HexToAddress(f.Token.Address)
		copy(padded[12:], addr[:])
		t.Fatalf("account key derivation mismatch: raw=%s padded=%s tokenRaw=%s want=%s", accountKey, crypto.Keccak256Hash(padded[:]), crypto.Keccak256Hash(tokenAddr[:]), f.Derived.AccountTrieKey)
	}
	_ = storageKey
	result, err := VerifyMappingBalance(
		common.HexToHash(f.ExecutionHeader.StateRoot),
		common.HexToAddress(f.Account),
		common.BigToHash(new(big.Int).SetUint64(slot)),
		decodeNodes(t, f.AccountProof),
		decodeNodes(t, f.StorageProof),
		expected,
	)
	if err != nil {
		t.Fatalf("VerifyMappingBalance: %v", err)
	}
	if result.Status != "BalanceIncluded" || result.Balance.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("unexpected claim result: %#v", result)
	}
	if result.StorageRoot != common.HexToHash(f.Derived.StorageRoot) {
		t.Fatalf("authenticated storage root mismatch: %s", result.StorageRoot)
	}
	if result.CodeHash != common.HexToHash(f.Token.RuntimeCodeHash) {
		t.Fatalf("authenticated code hash mismatch: %s", result.CodeHash)
	}
}

func TestEmptyStorageFixtureIsExclusionOnly(t *testing.T) {
	f := readFixture(t, "synthetic-empty-storage-trie-exclusion-v1.json")
	slot, err := strconv.ParseUint(f.Token.LayoutProfile.MappingSlot, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	result, err := VerifyMappingBalance(
		common.HexToHash(f.ExecutionHeader.StateRoot),
		common.HexToAddress(f.Account),
		common.BigToHash(new(big.Int).SetUint64(slot)),
		decodeNodes(t, f.AccountProof),
		decodeNodes(t, f.StorageProof),
		nil,
	)
	if err != nil {
		t.Fatalf("VerifyMappingBalance: %v", err)
	}
	if result.Status != "StateExclusionOnly" || result.Balance != nil {
		t.Fatalf("absence was not kept distinct from zero: %#v", result)
	}
}

func TestRejectZeroAsAnInclusionClaim(t *testing.T) {
	_, err := VerifyMappingBalance(common.Hash{}, common.Address{}, common.Hash{}, nil, nil, new(big.Int))
	if err != ErrClaimMode {
		t.Fatalf("error = %v, want ErrClaimMode", err)
	}
}
