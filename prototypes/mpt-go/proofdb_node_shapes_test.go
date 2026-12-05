package mpt

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

func compactPathForTest(nibbles []byte, leaf bool) []byte {
	flag := byte(0)
	if leaf {
		flag = 2
	}
	out := make([]byte, 0, 1+(len(nibbles)+1)/2)
	if len(nibbles)%2 == 1 {
		out = append(out, ((flag+1)<<4)|nibbles[0])
		nibbles = nibbles[1:]
	} else {
		out = append(out, flag<<4)
	}
	for i := 0; i < len(nibbles); i += 2 {
		out = append(out, nibbles[i]<<4|nibbles[i+1])
	}
	return out
}

func encodeLeafForTest(compactPath []byte, value []byte) ([]byte, error) {
	pathRLP, err := rlp.EncodeToBytes(compactPath)
	if err != nil {
		return nil, err
	}
	return rlp.EncodeToBytes([]rlp.RawValue{pathRLP, value})
}

func TestVerifyHashedBranchChild(t *testing.T) {
	key := make([]byte, common.HashLength)
	remainingPath := make([]byte, 63)
	leafNode, err := encodeLeafForTest(compactPathForTest(remainingPath, true), []byte{0x2a})
	if err != nil {
		t.Fatal(err)
	}
	if len(leafNode) <= 32 {
		t.Fatalf("test leaf should be hash-referenced, got %d bytes", len(leafNode))
	}
	childHash := crypto.Keccak256Hash(leafNode)

	children := make([][]byte, 17)
	children[0] = childHash[:]
	rootNode, err := rlp.EncodeToBytes(children)
	if err != nil {
		t.Fatal(err)
	}
	root := crypto.Keccak256Hash(rootNode)
	wantRoot := common.HexToHash("0x535df6b268df8f90be93a34d0fc19315581a29315b4ec2cfa0ab5fe3b95a4b2c")
	if root != wantRoot {
		t.Fatalf("Geth RLP hashed-branch root %s differs from EthereumJS vector %s", root, wantRoot)
	}

	got, err := VerifyProof(root, key, [][]byte{rootNode, leafNode}, true)
	if err != nil {
		t.Fatalf("hashed branch proof: %v", err)
	}
	if !got.Exists || !bytes.Equal(got.Value, []byte{0x2a}) {
		t.Fatalf("unexpected proof result: %#v", got)
	}
}

func TestVerifyExtensionWithEmbeddedBranchAndLeaf(t *testing.T) {
	key := make([]byte, common.HashLength)
	leafNode, err := encodeLeafForTest(compactPathForTest(nil, true), []byte{0x2a})
	if err != nil {
		t.Fatal(err)
	}
	if len(leafNode) >= 32 {
		t.Fatalf("test leaf should be embedded, got %d bytes", len(leafNode))
	}

	branchFields := make([]rlp.RawValue, 17)
	branchFields[0] = rlp.RawValue(leafNode)
	for i := 1; i < len(branchFields); i++ {
		branchFields[i] = rlp.RawValue{0x80}
	}
	branchNode, err := rlp.EncodeToBytes(branchFields)
	if err != nil {
		t.Fatal(err)
	}
	if len(branchNode) >= 32 {
		t.Fatalf("test branch should be embedded, got %d bytes", len(branchNode))
	}

	extensionPath := make([]byte, 63)
	pathRLP, err := rlp.EncodeToBytes(compactPathForTest(extensionPath, false))
	if err != nil {
		t.Fatal(err)
	}
	rootNode, err := rlp.EncodeToBytes([]rlp.RawValue{pathRLP, rlp.RawValue(branchNode)})
	if err != nil {
		t.Fatal(err)
	}
	root := crypto.Keccak256Hash(rootNode)
	wantRoot := common.HexToHash("0x0fc9034c342f6791e5e994a57a9edf1b8cab16abb49efd167d6a66cbdb7b06f5")
	if root != wantRoot {
		t.Fatalf("Geth RLP embedded-extension root %s differs from EthereumJS vector %s", root, wantRoot)
	}

	got, err := VerifyProof(root, key, [][]byte{rootNode}, true)
	if err != nil {
		t.Fatalf("embedded extension proof: %v", err)
	}
	if !got.Exists || !bytes.Equal(got.Value, []byte{0x2a}) {
		t.Fatalf("unexpected proof result: %#v", got)
	}
}
