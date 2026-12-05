package main

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/greywolf42069/CNetAI.solvernet/prototypes/mpt-go"
)

func main() {
	tokenAddress := common.HexToAddress("0x1000000000000000000000000000000000000001")
	account := common.HexToAddress("0x2000000000000000000000000000000000000002")
	slot := common.BigToHash(big.NewInt(5))
	accountKey, storageKey := mpt.DeriveSecureTrieKeys(tokenAddress, account, slot)
	fmt.Printf("%s %s\n", accountKey, storageKey)
}
