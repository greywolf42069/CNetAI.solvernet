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

func fixtureClaim(t *testing.T, f fixture, expected *big.Int) MappingClaim {
	t.Helper()
	baseSlot, err := ParseCanonicalUint(f.Token.LayoutProfile.MappingSlot, 256)
	if err != nil {
		t.Fatal(err)
	}
	return MappingClaim{
		StateRoot:        fixtureHash(t, f.ExecutionHeader.StateRoot),
		TokenAddress:     fixtureAddress(t, f.Token.Address),
		MappingOwner:     fixtureAddress(t, f.Account),
		MappingBaseSlot:  common.BigToHash(baseSlot),
		ExpectedCodeHash: fixtureHash(t, f.Token.RuntimeCodeHash),
		ExpectedBalance:  expected,
	}
}

func TestPositiveBalanceFixtureEndToEnd(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	expected, err := ParseCanonicalUint(*f.ExpectedBalance, 256)
	if err != nil {
		t.Fatal(err)
	}
	claim := fixtureClaim(t, f, expected)
	accountKey, storageKey := DeriveSecureTrieKeys(claim.TokenAddress, claim.MappingOwner, claim.MappingBaseSlot)
	if accountKey != fixtureHash(t, f.Derived.AccountTrieKey) {
		t.Fatalf("token account key derivation mismatch: got %s want %s", accountKey, f.Derived.AccountTrieKey)
	}
	var ownerWord [32]byte
	copy(ownerWord[12:], claim.MappingOwner[:])
	mappingEntry := crypto.Keccak256Hash(ownerWord[:], claim.MappingBaseSlot[:])
	if mappingEntry != fixtureHash(t, f.Derived.MappingSlot) {
		t.Fatalf("mapping entry derivation mismatch: got %s want %s", mappingEntry, f.Derived.MappingSlot)
	}
	if storageKey != fixtureHash(t, f.Derived.StorageTrieKey) {
		t.Fatalf("storage trie key derivation mismatch: got %s want %s", storageKey, f.Derived.StorageTrieKey)
	}
	result, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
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
	claim := fixtureClaim(t, f, nil)
	result, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
	if err != nil {
		t.Fatalf("VerifyMappingBalance: %v", err)
	}
	if result.Status != ClaimStateExclusionOnly || result.Balance != nil {
		t.Fatalf("absence was not kept distinct from zero: %#v", result)
	}
}

func TestRejectZeroAsAnInclusionClaim(t *testing.T) {
	claim := MappingClaim{ExpectedBalance: new(big.Int)}
	_, err := VerifyMappingBalance(claim, nil, nil)
	if err != ErrClaimMode {
		t.Fatalf("error = %v, want ErrClaimMode", err)
	}
}

func TestRejectCombinedClaimProofBounds(t *testing.T) {
	claim := MappingClaim{}
	accountProof := make([][]byte, MaxProofNodes+1)
	_, err := VerifyMappingBalance(claim, accountProof, nil)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestRejectExpectedBalanceAboveUint256(t *testing.T) {
	claim := MappingClaim{ExpectedBalance: new(big.Int).Lsh(big.NewInt(1), 256)}
	_, err := VerifyMappingBalance(claim, nil, nil)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestRejectWrongTokenCodeHash(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, big.NewInt(42))
	claim.ExpectedCodeHash = common.HexToHash("0x01")
	_, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
	if !errors.Is(err, ErrCodeHashMismatch) {
		t.Fatalf("error = %v, want ErrCodeHashMismatch", err)
	}
}

func TestMappingClaimPreservesMissingAccountNodeCategory(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, big.NewInt(42))
	_, err := VerifyMappingBalance(claim, nil, decodeNodes(t, f.StorageProof))
	if !errors.Is(err, ErrAccountProof) || !errors.Is(err, ErrMissingNode) {
		t.Fatalf("error = %v, want ErrAccountProof and ErrMissingNode", err)
	}
}

func TestMappingClaimPreservesMissingStorageNodeCategory(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, big.NewInt(42))
	_, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), nil)
	if !errors.Is(err, ErrStorageValue) || !errors.Is(err, ErrMissingNode) {
		t.Fatalf("error = %v, want ErrStorageValue and ErrMissingNode", err)
	}
}

func TestMappingClaimRejectsWrongTokenContractAddress(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, big.NewInt(42))
	claim.TokenAddress = common.HexToAddress("0x3000000000000000000000000000000000000003")
	_, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
	if !errors.Is(err, ErrAccountProof) || !errors.Is(err, ErrExpectedPresent) {
		t.Fatalf("error = %v, want ErrAccountProof and ErrExpectedPresent", err)
	}
}

func TestMappingClaimRejectsWrongMappingOwner(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, big.NewInt(42))
	claim.MappingOwner = common.HexToAddress("0x3000000000000000000000000000000000000003")
	_, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
	if !errors.Is(err, ErrStorageValue) || !errors.Is(err, ErrExpectedPresent) {
		t.Fatalf("error = %v, want ErrStorageValue and ErrExpectedPresent", err)
	}
}

func TestMappingClaimRejectsIncludedStorageForExclusionClaim(t *testing.T) {
	f := readFixture(t, "synthetic-single-leaf-token-balance-42-v1.json")
	claim := fixtureClaim(t, f, nil)
	_, err := VerifyMappingBalance(claim, decodeNodes(t, f.AccountProof), decodeNodes(t, f.StorageProof))
	if !errors.Is(err, ErrStorageValue) || !errors.Is(err, ErrExpectedAbsent) {
		t.Fatalf("error = %v, want ErrStorageValue and ErrExpectedAbsent", err)
	}
}
