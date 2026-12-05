package mpt

import (
	"errors"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type fixture struct {
	FixtureVersion string `json:"fixtureVersion"`
	FixtureID      string `json:"fixtureId"`
	ClaimMode      string `json:"claimMode"`
	Provenance     struct {
		Kind               string `json:"kind"`
		Generator          string `json:"generator"`
		GeneratorPurpose   string `json:"generatorPurpose"`
		KeccakVariant      string `json:"keccakVariant"`
		VerificationStatus string `json:"verificationStatus"`
		TrustLabel         string `json:"trustLabel"`
		Notes              string `json:"notes"`
	} `json:"provenance"`
	ExecutionHeader struct {
		BlockNumber      string `json:"blockNumber"`
		BlockHash        string `json:"blockHash"`
		StateRoot        string `json:"stateRoot"`
		HeaderValidation string `json:"headerValidation"`
	} `json:"executionHeader"`
	Token struct {
		Address         string `json:"address"`
		RuntimeCodeHash string `json:"runtimeCodeHash"`
		LayoutProfile   struct {
			ProfileID   string `json:"profileId"`
			Kind        string `json:"kind"`
			MappingSlot string `json:"mappingSlot"`
			Evidence    string `json:"evidence"`
		} `json:"layoutProfile"`
	} `json:"token"`
	Account         string  `json:"account"`
	ExpectedBalance *string `json:"expectedBalance"`
	Derived         struct {
		AccountTrieKey   string  `json:"accountTrieKey"`
		MappingSlot      string  `json:"mappingSlot"`
		StorageTrieKey   string  `json:"storageTrieKey"`
		AccountRLP       string  `json:"accountRlp"`
		StorageScalarRLP *string `json:"storageScalarRlp"`
		StorageRoot      string  `json:"storageRoot"`
	} `json:"derived"`
	AccountProof []string `json:"accountProof"`
	StorageProof []string `json:"storageProof"`
	Expectation  struct {
		Result        string  `json:"result"`
		ExpectedValue *string `json:"expectedValue"`
		ExpectedError string  `json:"expectedError"`
	} `json:"expectation"`
}

func readFixture(t *testing.T, name string) fixture {
	t.Helper()
	raw, err := os.ReadFile("../../test/fixtures/mpt/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := DecodeStrictJSON(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func decodeNodes(t *testing.T, encoded []string) [][]byte {
	t.Helper()
	nodes := make([][]byte, len(encoded))
	for i, value := range encoded {
		b, err := DecodeHexBytes(value, MaxNodeBytes)
		if err != nil || len(b) == 0 {
			t.Fatalf("proof node %d is not canonical non-empty hex: %v", i, err)
		}
		nodes[i] = b
	}
	return nodes
}

func fixtureHash(t *testing.T, value string) common.Hash {
	t.Helper()
	b, err := DecodeFixedHex(value, common.HashLength)
	if err != nil {
		t.Fatal(err)
	}
	return common.BytesToHash(b)
}

func fixtureAddress(t *testing.T, value string) common.Address {
	t.Helper()
	b, err := DecodeFixedHex(value, common.AddressLength)
	if err != nil {
		t.Fatal(err)
	}
	return common.BytesToAddress(b)
}

func TestPositiveBalanceFixtureEndToEnd(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	slot, err := ParseCanonicalUint(f.Token.LayoutProfile.MappingSlot, 256)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ParseCanonicalUint(*f.ExpectedBalance, 256)
	if err != nil {
		t.Fatal(err)
	}
	accountKey, storageKey := DeriveSecureTrieKeys(
		fixtureAddress(t, f.Token.Address),
		fixtureAddress(t, f.Account),
		common.BigToHash(slot),
	)
	if accountKey != fixtureHash(t, f.Derived.AccountTrieKey) {
		t.Fatalf("account key derivation mismatch: got %s want %s", accountKey, f.Derived.AccountTrieKey)
	}
	var accountWord [32]byte
	addr := fixtureAddress(t, f.Account)
	copy(accountWord[12:], addr[:])
	slotWord := common.BigToHash(slot)
	mappingSlot := crypto.Keccak256Hash(accountWord[:], slotWord[:])
	if mappingSlot != fixtureHash(t, f.Derived.MappingSlot) {
		t.Fatalf("mapping slot derivation mismatch: got %s want %s", mappingSlot, f.Derived.MappingSlot)
	}
	if storageKey != fixtureHash(t, f.Derived.StorageTrieKey) {
		t.Fatalf("storage trie key derivation mismatch: got %s want %s", storageKey, f.Derived.StorageTrieKey)
	}
	result, err := VerifyMappingBalance(
		fixtureHash(t, f.ExecutionHeader.StateRoot),
		fixtureAddress(t, f.Token.Address),
		fixtureAddress(t, f.Account),
		common.BigToHash(slot),
		fixtureHash(t, f.Token.RuntimeCodeHash),
		decodeNodes(t, f.AccountProof),
		decodeNodes(t, f.StorageProof),
		expected,
	)
	if err != nil {
		t.Fatalf("VerifyMappingBalance: %v", err)
	}
	if result.Status != ClaimBalanceIncluded || result.Balance.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("unexpected claim result: %#v", result)
	}
	if result.StorageRoot != fixtureHash(t, f.Derived.StorageRoot) {
		t.Fatalf("authenticated storage root mismatch: %s", result.StorageRoot)
	}
	if result.CodeHash != fixtureHash(t, f.Token.RuntimeCodeHash) {
		t.Fatalf("authenticated code hash mismatch: %s", result.CodeHash)
	}
}

func TestEmptyStorageFixtureIsExclusionOnly(t *testing.T) {
	f := readFixture(t, "synthetic-empty-storage-trie-exclusion-v1.json")
	slot, err := ParseCanonicalUint(f.Token.LayoutProfile.MappingSlot, 256)
	if err != nil {
		t.Fatal(err)
	}
	result, err := VerifyMappingBalance(
		fixtureHash(t, f.ExecutionHeader.StateRoot),
		fixtureAddress(t, f.Token.Address),
		fixtureAddress(t, f.Account),
		common.BigToHash(slot),
		fixtureHash(t, f.Token.RuntimeCodeHash),
		decodeNodes(t, f.AccountProof),
		decodeNodes(t, f.StorageProof),
		nil,
	)
	if err != nil {
		t.Fatalf("VerifyMappingBalance: %v", err)
	}
	if result.Status != ClaimStateExclusionOnly || result.Balance != nil {
		t.Fatalf("absence was not kept distinct from zero: %#v", result)
	}
}

func TestRejectZeroAsAnInclusionClaim(t *testing.T) {
	_, err := VerifyMappingBalance(common.Hash{}, common.Address{}, common.Address{}, common.Hash{}, common.Hash{}, nil, nil, new(big.Int))
	if err != ErrClaimMode {
		t.Fatalf("error = %v, want ErrClaimMode", err)
	}
}

func TestRejectCombinedClaimProofBounds(t *testing.T) {
	accountProof := make([][]byte, MaxProofNodes+1)
	_, err := VerifyMappingBalance(common.Hash{}, common.Address{}, common.Address{}, common.Hash{}, common.Hash{}, accountProof, nil, nil)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestRejectExpectedBalanceAboveUint256(t *testing.T) {
	tooLarge := new(big.Int).Lsh(big.NewInt(1), 256)
	_, err := VerifyMappingBalance(common.Hash{}, common.Address{}, common.Address{}, common.Hash{}, common.Hash{}, nil, nil, tooLarge)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestRejectWrongTokenCodeHash(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	slot, err := ParseCanonicalUint(f.Token.LayoutProfile.MappingSlot, 256)
	if err != nil {
		t.Fatal(err)
	}
	wrongCodeHash := common.HexToHash("0x01")
	_, err = VerifyMappingBalance(
		fixtureHash(t, f.ExecutionHeader.StateRoot),
		fixtureAddress(t, f.Token.Address),
		fixtureAddress(t, f.Account),
		common.BigToHash(slot),
		wrongCodeHash,
		decodeNodes(t, f.AccountProof),
		decodeNodes(t, f.StorageProof),
		big.NewInt(42),
	)
	if !errors.Is(err, ErrCodeHashMismatch) {
		t.Fatalf("error = %v, want ErrCodeHashMismatch", err)
	}
}
