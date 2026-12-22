package main

import (
	"context"
	"flag"
	"fmt"
	"math/big"
	"os"
	"os/signal"
	"syscall"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog/log"

	"opensea-buyer/config"
	"opensea-buyer/internal/adapter/evm"
	"opensea-buyer/pkg/otel"
)

// One-off setup tool: grants the executor a standing ERC20 allowance (e.g.
// WETH to the OpenSea conduit), mirroring OpenSea's own one-time "Approve
// WETH" UI step. Run this once after deploying the contract or rotating
// ADDRESS_OPERATOR/the conduit, not before every trade.
//
// Usage:
//
//	go run ./cmd/approve -token 0xC02aaA39b223FE8D0A0e5C4F27eAD9083C756Cc2 -spender 0x1E0049783F008A0085193E00003D00cd54003c71 -amount max
//
//nolint:lll
func main() {
	otel.SilentModeInit()

	token := flag.String("token", "", "ERC20 token address to approve (e.g. WETH)")
	spender := flag.String("spender", "", "address allowed to spend the token (e.g. the OpenSea conduit)")
	amount := flag.String("amount", "", `amount to approve, in wei as a decimal string, or "max" for an unlimited`)

	flag.Parse()

	if *token == "" || *spender == "" || *amount == "" {
		fmt.Println("usage: approve -token <address> -spender <address> -amount <wei|max>")
		os.Exit(1)
	}

	if !common.IsHexAddress(*token) {
		log.Fatal().Msg("invalid -token address")
	}

	if !common.IsHexAddress(*spender) {
		log.Fatal().Msg("invalid -spender address")
	}

	amountWei, err := parseAmount(*amount)
	if err != nil {
		log.Fatal().Err(err).Msg("invalid -amount")
	}

	conf := config.GetConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err = otel.Init(ctx, conf.OTEL)
	if err != nil {
		log.Error().Err(err).Msg("otel.Init")

		return
	}

	defer otel.Close()

	evmClient, err := evm.New(ctx, conf.EnvCfg)
	if err != nil {
		log.Error().Err(err).Msg("evm.New")

		return
	}
	defer evmClient.Close()

	hash, err := evmClient.ApproveToken(ctx, common.HexToAddress(*token), common.HexToAddress(*spender), amountWei)
	if err != nil {
		log.Error().Err(err).Msg("approveToken")

		return
	}

	log.Info().Msg(fmt.Sprintf(
		"approveToken sent: tx=%s token=%s spender=%s amount=%s",
		hash.Hex(), *token, *spender, amountWei,
	))
}

func parseAmount(s string) (*big.Int, error) {
	if s == "max" {
		val := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

		return val, nil
	}

	amount, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return nil, fmt.Errorf("must be a decimal integer or %q", "max")
	}

	return amount, nil
}
