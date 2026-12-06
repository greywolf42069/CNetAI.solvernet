package mpt

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

type collateralProfileVector struct {
	Profile     string            `json:"profile"`
	Provenance  string            `json:"provenance"`
	TypeStrings map[string]string `json:"typeStrings"`
	TypeHashes  map[string]string `json:"typeHashes"`
	Inputs      struct {
		ApplicationID        string `json:"applicationId"`
		NamespaceVersion     uint32 `json:"namespaceVersion"`
		ChainTrustProfile    string `json:"chainTrustProfileHash"`
		OperationID          string `json:"operationId"`
		Predicate            uint8  `json:"predicate"`
		OutputMode           uint8  `json:"outputMode"`
		MinimumBalance       string `json:"minimumBalance"`
		DataBlindingFactor   string `json:"dataBlindingFactor"`
		PolicyBlindingFactor string `json:"policyBlindingFactor"`
	} `json:"inputs"`
	Claim struct {
		ChainID                string `json:"chainId"`
		ChainTrustProfileHash  string `json:"chainTrustProfileHash"`
		BlockNumber            string `json:"blockNumber"`
		BlockHash              string `json:"blockHash"`
		Asset                  string `json:"asset"`
		Account                string `json:"account"`
		Balance                string `json:"balance"`
		CanonicalPayloadBytes  string `json:"canonicalPayloadBytes"`
		CanonicalPayloadLength int    `json:"canonicalPayloadLength"`
		PayloadHash            string `json:"payloadHash"`
	} `json:"claim"`
	Derived map[string]json.RawMessage `json:"derived"`
}

func profileVector(t *testing.T) collateralProfileVector {
	t.Helper()
	raw, err := os.ReadFile("../../test/fixtures/collateral/collateral-commitment-profile-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector collateralProfileVector
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	if vector.Profile != "PrivateCollateralCommitmentProfileV1" ||
		vector.Provenance != "synthetic deterministic test vector; not production randomness or real-chain evidence" {
		t.Fatal("unexpected collateral profile vector identity/provenance")
	}
	return vector
}

func profileBigInt(t *testing.T, value string) *big.Int {
	t.Helper()
	n, ok := new(big.Int).SetString(value, 10)
	if !ok || n.Sign() < 0 {
		t.Fatalf("invalid unsigned integer %q", value)
	}
	return n
}

func profileHash(t *testing.T, value string) common.Hash {
	t.Helper()
	if !strings.HasPrefix(value, "0x") {
		t.Fatalf("invalid bytes32 value %q", value)
	}
	raw, err := hex.DecodeString(value[2:])
	if err != nil || len(raw) != 32 {
		t.Fatalf("invalid bytes32 value %q", value)
	}
	return common.BytesToHash(raw)
}

func profileTypeHash(typeString string) common.Hash {
	return crypto.Keccak256Hash([]byte(typeString))
}

func profilePack(t *testing.T, names []string, values ...interface{}) []byte {
	t.Helper()
	if len(names) != len(values) {
		t.Fatal("ABI type/value count mismatch")
	}
	args := make(abi.Arguments, len(names))
	for i, name := range names {
		typ, err := abi.NewType(name, "", nil)
		if err != nil {
			t.Fatalf("ABI type %s: %v", name, err)
		}
		args[i] = abi.Argument{Type: typ}
	}
	encoded, err := args.Pack(values...)
	if err != nil {
		t.Fatalf("ABI pack %v: %v", names, err)
	}
	return encoded
}

func profileTypedHash(t *testing.T, typeString string, names []string, values ...interface{}) common.Hash {
	t.Helper()
	typeHash := profileTypeHash(typeString)
	allNames := append([]string{"bytes32"}, names...)
	allValues := append([]interface{}{typeHash}, values...)
	return crypto.Keccak256Hash(profilePack(t, allNames, allValues...))
}

func profileDerivedHash(t *testing.T, vector collateralProfileVector, key string) common.Hash {
	t.Helper()
	var value string
	if err := json.Unmarshal(vector.Derived[key], &value); err != nil {
		t.Fatalf("derived.%s is not a hash string: %v", key, err)
	}
	return profileHash(t, value)
}

func assertProfileHash(t *testing.T, vector collateralProfileVector, key string, got common.Hash) {
	t.Helper()
	want := profileDerivedHash(t, vector, key)
	if got != want {
		t.Fatalf("%s = %s, want %s", key, got, want)
	}
}

func TestCollateralCommitmentProfileV1MatchesIndependentGethReference(t *testing.T) {
	v := profileVector(t)

	// Recompute every type hash from the exact committed type string.
	typeKeys := map[string]string{
		"claim":             "claimSchemaHash",
		"applicationDomain": "applicationDomainTypeHash",
		"executionProfile":  "executionProfileTypeHash",
		"output":            "outputSchemaHash",
		"operation":         "operationTypeHash",
		"dataCommitment":    "dataCommitmentTypeHash",
		"policy":            "policySchemaHash",
		"policyCommitment":  "policyCommitmentTypeHash",
		"capability":        "capabilityTypeHash",
	}
	for typeName, expectedKey := range typeKeys {
		got := profileTypeHash(v.TypeStrings[typeName])
		want := profileHash(t, v.TypeHashes[expectedKey])
		if got != want {
			t.Fatalf("%s type hash = %s, want %s", typeName, got, want)
		}
	}

	claimSchemaHash := profileTypeHash(v.TypeStrings["claim"])
	chainTrustHash := profileHash(t, v.Inputs.ChainTrustProfile)
	applicationDomain := profileTypedHash(
		t, v.TypeStrings["applicationDomain"],
		[]string{"bytes32", "uint32", "bytes32"},
		profileHash(t, v.Inputs.ApplicationID),
		v.Inputs.NamespaceVersion,
		chainTrustHash,
	)
	assertProfileHash(t, v, "applicationDomain", applicationDomain)

	executionProfileHash := profileTypedHash(
		t, v.TypeStrings["executionProfile"],
		[]string{"uint8", "uint8"},
		v.Inputs.Predicate,
		v.Inputs.OutputMode,
	)
	assertProfileHash(t, v, "executionProfileHash", executionProfileHash)

	operationHash := profileTypedHash(
		t, v.TypeStrings["operation"],
		[]string{"bytes32", "bytes32", "bytes32", "bytes32", "bytes32"},
		applicationDomain,
		profileHash(t, v.Inputs.OperationID),
		claimSchemaHash,
		profileHash(t, v.TypeHashes["outputSchemaHash"]),
		executionProfileHash,
	)
	assertProfileHash(t, v, "operationHash", operationHash)

	blockNumber, err := strconv.ParseUint(v.Claim.BlockNumber, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	claimPayload := profilePack(
		t,
		[]string{"uint256", "bytes32", "uint64", "bytes32", "address", "address", "uint256"},
		profileBigInt(t, v.Claim.ChainID),
		profileHash(t, v.Claim.ChainTrustProfileHash),
		blockNumber,
		profileHash(t, v.Claim.BlockHash),
		common.HexToAddress(v.Claim.Asset),
		common.HexToAddress(v.Claim.Account),
		profileBigInt(t, v.Claim.Balance),
	)
	wantPayload, err := hex.DecodeString(strings.TrimPrefix(v.Claim.CanonicalPayloadBytes, "0x"))
	if err != nil {
		t.Fatal(err)
	}
	if len(claimPayload) != v.Claim.CanonicalPayloadLength || !bytes.Equal(claimPayload, wantPayload) {
		t.Fatal("Geth claim ABI payload differs from pinned canonical bytes")
	}

	payloadHash := crypto.Keccak256Hash(claimPayload)
	if payloadHash != profileHash(t, v.Claim.PayloadHash) {
		t.Fatalf("claim payload hash = %s, want %s", payloadHash, v.Claim.PayloadHash)
	}
	dataCommitment := profileTypedHash(
		t, v.TypeStrings["dataCommitment"],
		[]string{"bytes32", "bytes32", "bytes32"},
		claimSchemaHash,
		payloadHash,
		profileHash(t, v.Inputs.DataBlindingFactor),
	)
	assertProfileHash(t, v, "dataCommitment", dataCommitment)

	minimumBalance := profileBigInt(t, v.Inputs.MinimumBalance)
	policyPayload := profilePack(t, []string{"uint256", "uint8"}, minimumBalance, v.Inputs.OutputMode)
	policyPayloadHash := crypto.Keccak256Hash(policyPayload)
	if policyPayloadHash != profileDerivedHash(t, v, "policyPayloadHash") {
		t.Fatalf("policy payload hash = %s, want %s", policyPayloadHash, v.Derived["policyPayloadHash"])
	}
	policyCommitment := profileTypedHash(
		t, v.TypeStrings["policyCommitment"],
		[]string{"bytes32", "bytes32", "bytes32"},
		profileHash(t, v.TypeHashes["policySchemaHash"]),
		policyPayloadHash,
		profileHash(t, v.Inputs.PolicyBlindingFactor),
	)
	assertProfileHash(t, v, "policyCommitment", policyCommitment)

	// Independently reconstruct the EIP-712 capability struct and domain.
	capabilityTypeHash := profileTypeHash(v.TypeStrings["capability"])
	structHash := crypto.Keccak256Hash(profilePack(
		t,
		[]string{"bytes32", "address", "address", "bytes32", "bytes32", "bytes32", "bytes32", "uint48", "uint48", "uint256"},
		capabilityTypeHash,
		common.HexToAddress("0x1111111111111111111111111111111111111111"),
		common.HexToAddress("0x2222222222222222222222222222222222222222"),
		applicationDomain,
		operationHash,
		dataCommitment,
		policyCommitment,
		big.NewInt(100),
		big.NewInt(200),
		big.NewInt(7),
	))
	if structHash != profileDerivedHash(t, v, "capabilityStructHash") {
		t.Fatalf("capability struct hash = %s, want %s", structHash, v.Derived["capabilityStructHash"])
	}

	domainTypeHash := crypto.Keccak256Hash([]byte("EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)"))
	nameHash := crypto.Keccak256Hash([]byte("CNetAI SolverNet Capability"))
	versionHash := crypto.Keccak256Hash([]byte("1"))
	domainSeparator := crypto.Keccak256Hash(profilePack(
		t,
		[]string{"bytes32", "bytes32", "bytes32", "uint256", "address"},
		domainTypeHash,
		nameHash,
		versionHash,
		big.NewInt(1),
		common.HexToAddress("0x7FA9385bE102ac3EAc297483Dd6233D62b3e1496"),
	))
	digest := crypto.Keccak256Hash([]byte{0x19, 0x01}, domainSeparator[:], structHash[:])
	if digest != profileDerivedHash(t, v, "capabilityDigest") {
		t.Fatalf("capability digest = %s, want %s", digest, v.Derived["capabilityDigest"])
	}
}
