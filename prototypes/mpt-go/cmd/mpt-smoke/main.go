package main

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/greywolf42069/solvernet-mpt-prototype"
)

func main() {
	account := common.HexToAddress("0x2000000000000000000000000000000000000002")
	slot := common.BigToHash(big.NewInt(5))
	accountKey, storageKey := mpt.DeriveSecureTrieKeys(account, slot)
	fmt.Printf("%s %s\n", accountKey, storageKey)
}
