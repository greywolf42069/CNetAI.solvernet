package mpt

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// This Go implementation uses Geth's ABI encoder and Keccak implementation.
// The independent ethers/manual JavaScript reference lives at
// test/reference/collateral-claim-v1.mjs.
func TestCollateralBalanceClaimV1CanonicalABIVector(t *testing.T) {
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
		big.NewInt(1),
		common.HexToHash("0x" + string(bytes.Repeat([]byte("11"), 32))),
		uint64(20_000_000),
		common.HexToHash("0x" + string(bytes.Repeat([]byte("22"), 32))),
		common.HexToAddress("0x3333333333333333333333333333333333333333"),
		common.HexToAddress("0x4444444444444444444444444444444444444444"),
		big.NewInt(123456789),
	)
	if err != nil {
		t.Fatal(err)
	}

	const wantHex = "0000000000000000000000000000000000000000000000000000000000000001" +
		"1111111111111111111111111111111111111111111111111111111111111111" +
		"0000000000000000000000000000000000000000000000000000000001312d00" +
		"2222222222222222222222222222222222222222222222222222222222222222" +
		"0000000000000000000000003333333333333333333333333333333333333333" +
		"0000000000000000000000004444444444444444444444444444444444444444" +
		"00000000000000000000000000000000000000000000000000000000075bcd15"
	want, err := hex.DecodeString(wantHex)
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) != 224 {
		t.Fatalf("encoded length = %d, want 224", len(encoded))
	}
	if !bytes.Equal(encoded, want) {
		t.Fatalf("Geth ABI encoding mismatch:\n got %x\nwant %x", encoded, want)
	}

	const wantHash = "90bfff144041626d2b6831cea229f881b765f6bd1086aebed4d91b13a49658b3"
	gotHash := crypto.Keccak256Hash(encoded)
	if gotHash != common.HexToHash("0x"+wantHash) {
		t.Fatalf("payload hash = %s, want 0x%s", gotHash, wantHash)
	}
}
