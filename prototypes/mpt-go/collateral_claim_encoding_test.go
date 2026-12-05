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

type collateralClaimVector struct {
	Schema     string `json:"schema"`
	Provenance string `json:"provenance"`
	Fields     struct {
		ChainID               string `json:"chainId"`
		ChainTrustProfileHash string `json:"chainTrustProfileHash"`
		BlockNumber           string `json:"blockNumber"`
		BlockHash             string `json:"blockHash"`
		Asset                 string `json:"asset"`
		Account               string `json:"account"`
		Balance               string `json:"balance"`
	} `json:"fields"`
	CanonicalPayloadLength int    `json:"canonicalPayloadLength"`
	CanonicalPayloadBytes  string `json:"canonicalPayloadBytes"`
	PayloadHash            string `json:"payloadHash"`
}

// This Go implementation uses Geth's ABI encoder and Keccak implementation.
// The independent ethers/manual JavaScript reference lives at
// test/reference/collateral-claim-v1.mjs. Both consume the same pinned vector.
func TestCollateralBalanceClaimV1CanonicalABIVector(t *testing.T) {
	raw, err := os.ReadFile("../../test/fixtures/collateral/collateral-balance-claim-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var vector collateralClaimVector
	if err := json.Unmarshal(raw, &vector); err != nil {
		t.Fatal(err)
	}
	if vector.Schema != "CollateralBalanceClaimV1" || vector.Provenance != "synthetic-test-vector; not a real-chain claim" {
		t.Fatal("unexpected vector identity or provenance")
	}

	chainID, ok := new(big.Int).SetString(vector.Fields.ChainID, 10)
	if !ok {
		t.Fatal("invalid chainId")
	}
	blockNumber, err := strconv.ParseUint(vector.Fields.BlockNumber, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	balance, ok := new(big.Int).SetString(vector.Fields.Balance, 10)
	if !ok {
		t.Fatal("invalid balance")
	}

	uint256Type, err := abi.NewType("uint256", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	bytes32Type, err := abi.NewType("bytes32", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	uint64Type, err := abi.NewType("uint64", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	addressType, err := abi.NewType("address", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	args := abi.Arguments{
		{Type: uint256Type},
		{Type: bytes32Type},
		{Type: uint64Type},
		{Type: bytes32Type},
		{Type: addressType},
		{Type: addressType},
		{Type: uint256Type},
	}

	encoded, err := args.Pack(
		chainID,
		common.HexToHash(vector.Fields.ChainTrustProfileHash),
		blockNumber,
		common.HexToHash(vector.Fields.BlockHash),
		common.HexToAddress(vector.Fields.Asset),
		common.HexToAddress(vector.Fields.Account),
		balance,
	)
	if err != nil {
		t.Fatal(err)
	}

	want, err := hex.DecodeString(strings.TrimPrefix(vector.CanonicalPayloadBytes, "0x"))
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != vector.CanonicalPayloadLength {
		t.Fatalf("encoded length = %d, want %d", len(encoded), vector.CanonicalPayloadLength)
	}
	if !bytes.Equal(encoded, want) {
		t.Fatalf("Geth ABI encoding mismatch:\n got %x\nwant %x", encoded, want)
	}

	gotHash := crypto.Keccak256Hash(encoded)
	if gotHash != common.HexToHash(vector.PayloadHash) {
		t.Fatalf("payload hash = %s, want %s", gotHash, vector.PayloadHash)
	}
}
