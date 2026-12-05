package mpt

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

func FuzzVerifyProofNoPanic(f *testing.F) {
	leaf := common.FromHex("0xe3a120c4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c4616008812a")
	key := common.FromHex("0xc4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c461600881")
	root := crypto.Keccak256Hash(leaf)
	f.Add(root[:], key, leaf, true)
	f.Add(make([]byte, 32), make([]byte, 32), []byte{0xc0}, false)
	f.Add(make([]byte, 32), make([]byte, 32), []byte{}, false)

	f.Fuzz(func(t *testing.T, rootBytes, keyBytes, node []byte, expectedPresent bool) {
		if len(rootBytes) != common.HashLength || len(keyBytes) != common.HashLength {
			return
		}
		_, _ = VerifyProof(common.BytesToHash(rootBytes), keyBytes, [][]byte{node}, expectedPresent)
	})
}
