package domain

import (
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

const ETH = "ethereum"

type BuyTransaction struct {
	Chain int64
	To    common.Address
	Value *big.Int
	Data  string
}

type SellTransaction struct {
	To         common.Address
	Value      *big.Int
	Data       string
	ItemType   uint8
	Token      common.Address
	ConduitKey [32]byte
	Identifier *big.Int
}

func (tx BuyTransaction) ValidateTX(filter *Filter, candidate *CandanateEVM) error {
	if tx.Value.Sign() < 0 {
		return fmt.Errorf("tx value %s < 0", tx.Value)
	}

	if filter.maxPriceWei != nil && tx.Value.Cmp(filter.maxPriceWei) > 0 {
		return fmt.Errorf("tx value %s > max %s", tx.Value, filter.maxPriceWei)
	}

	expectedChainID, ok := chainID(candidate.Chain)
	if !ok {
		return fmt.Errorf("listing: unsupported chain %s", candidate.Chain)
	}

	if tx.Chain != expectedChainID {
		return fmt.Errorf("tx: unexpected chain id %d, expected %d", tx.Chain, expectedChainID)
	}

	return nil
}

func chainID(name string) (int64, bool) {
	switch strings.ToLower(name) {
	case ETH:
		return 1, true
	case "polygon":
		return 137, true
	case "base":
		return 8453, true
	case "arbitrum":
		return 42161, true
	default:
		return 0, false
	}
}
