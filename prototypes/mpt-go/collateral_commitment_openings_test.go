package mpt

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func profileDerivedString(t *testing.T, v collateralProfileVector, key string) string {
	t.Helper()
	var value string
	if err := json.Unmarshal(v.Derived[key], &value); err != nil {
		t.Fatalf("derived.%s is not a string: %v", key, err)
	}
	return value
}

func openingArgs(t *testing.T, names []string) abi.Arguments {
	t.Helper()
	args := make(abi.Arguments, len(names))
	for i, name := range names {
		typ, err := abi.NewType(name, "", nil)
		if err != nil {
			t.Fatalf("ABI type %s: %v", name, err)
		}
		args[i] = abi.Argument{Type: typ}
	}
	return args
}

func verifyDataOpeningGeth(t *testing.T, v collateralProfileVector, payload []byte, factor, schemaHash common.Hash) bool {
	t.Helper()
	if len(payload) != 224 || factor == (common.Hash{}) {
		return false
	}
	args := openingArgs(t, []string{"uint256", "bytes32", "uint64", "bytes32", "address", "address", "uint256"})
	values, err := args.Unpack(payload)
	if err != nil {
		return false
	}
	reencoded, err := args.Pack(values...)
	if err != nil || !bytes.Equal(reencoded, payload) {
		return false
	}
	payloadHash := crypto.Keccak256Hash(payload)
	commitment := profileTypedHash(
		t, v.TypeStrings["dataCommitment"],
		[]string{"bytes32", "bytes32", "bytes32"},
		schemaHash, payloadHash, factor,
	)
	return commitment == profileDerivedHash(t, v, "dataCommitment")
}

func verifyPolicyOpeningGeth(t *testing.T, v collateralProfileVector, payload []byte, factor, schemaHash common.Hash) bool {
	t.Helper()
	if len(payload) != 64 || factor == (common.Hash{}) {
		return false
	}
	args := openingArgs(t, []string{"uint256", "uint8"})
	values, err := args.Unpack(payload)
	if err != nil || len(values) != 2 {
		return false
	}
	reencoded, err := args.Pack(values...)
	if err != nil || !bytes.Equal(reencoded, payload) {
		return false
	}
	threshold, ok := values[0].(*big.Int)
	if !ok || threshold.Cmp(profileBigInt(t, v.Inputs.MinimumBalance)) != 0 {
		return false
	}
	mode, ok := values[1].(uint8)
	if !ok || mode != 1 || mode != v.Inputs.OutputMode {
		return false
	}
	payloadHash := crypto.Keccak256Hash(payload)
	commitment := profileTypedHash(
		t, v.TypeStrings["policyCommitment"],
		[]string{"bytes32", "bytes32", "bytes32"},
		schemaHash, payloadHash, factor,
	)
	return commitment == profileDerivedHash(t, v, "policyCommitment")
}

func TestCollateralCommitmentOpeningsRejectMutations(t *testing.T) {
	v := profileVector(t)
	claimPayload, err := hex.DecodeString(v.Claim.CanonicalPayloadBytes[2:])
	if err != nil {
		t.Fatal(err)
	}
	policyPayload, err := hex.DecodeString(profileDerivedString(t, v, "policyPayloadBytes")[2:])
	if err != nil {
		t.Fatal(err)
	}
	dataFactor := profileHash(t, v.Inputs.DataBlindingFactor)
	policyFactor := profileHash(t, v.Inputs.PolicyBlindingFactor)
	claimSchemaHash := profileHash(t, v.TypeHashes["claimSchemaHash"])
	policySchemaHash := profileHash(t, v.TypeHashes["policySchemaHash"])

	if dataFactor == policyFactor {
		t.Fatal("data and policy factors must be independent")
	}
	if !verifyDataOpeningGeth(t, v, claimPayload, dataFactor, claimSchemaHash) {
		t.Fatal("valid data opening rejected")
	}
	if !verifyPolicyOpeningGeth(t, v, policyPayload, policyFactor, policySchemaHash) {
		t.Fatal("valid policy opening rejected")
	}

	for offset := 0; offset < len(claimPayload); offset += 32 {
		mutatedClaim := append([]byte(nil), claimPayload...)
		mutatedClaim[offset] ^= 1
		if verifyDataOpeningGeth(t, v, mutatedClaim, dataFactor, claimSchemaHash) {
			t.Fatalf("mutated claim word at offset %d accepted", offset)
		}
	}
	if verifyDataOpeningGeth(t, v, claimPayload, common.HexToHash("0x"+string(bytes.Repeat([]byte("77"), 32))), claimSchemaHash) {
		t.Fatal("wrong data factor accepted")
	}
	if verifyDataOpeningGeth(t, v, claimPayload, common.Hash{}, claimSchemaHash) {
		t.Fatal("zero data factor accepted")
	}
	if verifyDataOpeningGeth(t, v, claimPayload, dataFactor, common.HexToHash("0x"+string(bytes.Repeat([]byte("88"), 32)))) {
		t.Fatal("wrong claim schema hash accepted")
	}
	if verifyDataOpeningGeth(t, v, claimPayload[:223], dataFactor, claimSchemaHash) {
		t.Fatal("truncated claim payload accepted")
	}

	changedThreshold := profilePack(t, []string{"uint256", "uint8"}, new(big.Int).Add(profileBigInt(t, v.Inputs.MinimumBalance), big.NewInt(1)), v.Inputs.OutputMode)
	if verifyPolicyOpeningGeth(t, v, changedThreshold, policyFactor, policySchemaHash) {
		t.Fatal("changed policy threshold accepted")
	}
	wrongMode := profilePack(t, []string{"uint256", "uint8"}, profileBigInt(t, v.Inputs.MinimumBalance), uint8(2))
	if verifyPolicyOpeningGeth(t, v, wrongMode, policyFactor, policySchemaHash) {
		t.Fatal("unsupported output mode accepted")
	}
	if verifyPolicyOpeningGeth(t, v, policyPayload, common.HexToHash("0x"+string(bytes.Repeat([]byte("99"), 32))), policySchemaHash) {
		t.Fatal("wrong policy factor accepted")
	}
	if verifyPolicyOpeningGeth(t, v, policyPayload, common.Hash{}, policySchemaHash) {
		t.Fatal("zero policy factor accepted")
	}
	if verifyPolicyOpeningGeth(t, v, policyPayload, policyFactor, common.HexToHash("0x"+string(bytes.Repeat([]byte("aa"), 32)))) {
		t.Fatal("wrong policy schema hash accepted")
	}
	if verifyPolicyOpeningGeth(t, v, policyPayload[:63], policyFactor, policySchemaHash) {
		t.Fatal("truncated policy payload accepted")
	}
	if verifyPolicyOpeningGeth(t, v, policyPayload, dataFactor, policySchemaHash) {
		t.Fatal("reused data factor accepted for policy")
	}
}
