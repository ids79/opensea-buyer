package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/trace"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/parse"
	"opensea-buyer/pkg/transaction"
	"opensea-buyer/pkg/waiter"
)

type Buyer struct {
	Filter   *domain.Filter
	OS       OpenSeaClient
	EVM      EVMClient
	kafka    Kafka
	postgres Postgres
	metrics  *metrics.Buyer
}

func NewBuyer(os OpenSeaClient, evm EVMClient, kafka Kafka,
	postgres Postgres, filter *domain.Filter, m *metrics.Buyer,
) *Buyer {
	return &Buyer{
		Filter:   filter,
		OS:       os,
		EVM:      evm,
		kafka:    kafka,
		postgres: postgres,
		metrics:  m,
	}
}

func (b *Buyer) TryToBuyNFT(ctx context.Context, event *domain.StreamEvent) error {
	switch event.EventType {
	case "item_listed":
		return b.BuyByListing(ctx, event)
	case "item_received_bid":
		return b.BuyByOffer(ctx, event)
	default:
	}

	return nil
}

func (b *Buyer) BuyByListing(ctx context.Context, l *domain.StreamEvent) error {
	now := time.Now()
	defer b.metrics.Duration("get_best_offer", now)

	contract, Identifier, err := domain.ParseNFTID(l.Payload.Item.NFTID)
	if err != nil {
		return fmt.Errorf("parse nftid: %w", err)
	}

	ValueListingBig, err := parse.ParseBigErr(l.Payload.BasePrice)
	if err != nil {
		return fmt.Errorf("parse base price: %w", err)
	}

	offer, err := b.OS.GetBestOffer(ctx, "offers", l.Payload.Collection.Slug, Identifier, l.Payload.Quantity)
	if err != nil && !errors.Is(err, domain.ErrBestOfferEmpty) {
		return fmt.Errorf("get best offer: %w", err)
	}

	var (
		chosen       *domain.OfferList
		chosenValue  *big.Int
		chosenProfit *big.Int
	)
	if offer != nil {
		chosen, chosenValue, chosenProfit = b.Filter.ChoseOffer(ctx, []*domain.OfferList{offer}, ValueListingBig, contract)
	} else {
		offers, err := b.OS.GetOffers(ctx, l.Payload.Collection.Slug, Identifier, l.Payload.Quantity)
		if err != nil && !errors.Is(err, domain.ErrBestOfferEmpty) {
			return fmt.Errorf("get offers: %w", err)
		}

		chosen, chosenValue, chosenProfit = b.Filter.ChoseOffer(ctx, offers, ValueListingBig, contract)
	}

	if chosen == nil {
		return domain.ErrNoProfitableOffer
	}

	candidate := domain.CandidateFromListing(l, chosen)
	candidate.ValueOffer = chosenValue.String()
	candidate.Profit = chosenProfit
	candidate.BuilderTip = b.EVM.GetBuilderTipWei(chosenProfit)

	if candidate.Identifier == "" {
		candidate.Identifier = Identifier
	}

	b.produceBrokerEvent(ctx, l, "listings")

	return b.BuyForCandidate(ctx, candidate, true)
}

func (b *Buyer) BuyByOffer(ctx context.Context, o *domain.StreamEvent) error {
	contract, Identifier, err := domain.ParseNFTID(o.Payload.Item.NFTID)
	if err != nil {
		return fmt.Errorf("parse nftid: %w", err)
	}

	ValueOffer := string(o.Payload.ProtocolData.Parameters.Offer[0].StartAmount)

	ValueOfferBig, badAmount := domain.GetFullOfferValue(ValueOffer, o.Payload.ProtocolData.Parameters.Consideration)
	if badAmount {
		return fmt.Errorf("bad offer price: %w", err)
	}

	chosen, err := b.OS.GetBestOffer(ctx, "listings", o.Payload.Collection.Slug, Identifier, o.Payload.Quantity)
	if err != nil {
		if errors.Is(err, domain.ErrBestOfferEmpty) {
			return domain.ErrNoProfitableOffer
		} else {
			return fmt.Errorf("get best listings: %w", err)
		}
	}

	profitBig := b.Filter.CheckChosenListing(ctx, chosen, ValueOfferBig, contract)
	if profitBig == nil || profitBig.Sign() == 0 {
		return domain.ErrNoProfitableOffer
	}

	candidate := domain.CandidateFromOffer(o, chosen)
	candidate.ValueOffer = ValueOfferBig.String()
	candidate.Profit = profitBig
	candidate.BuilderTip = b.EVM.GetBuilderTipWei(profitBig)

	b.produceBrokerEvent(ctx, o, "offers")

	return b.BuyForCandidate(ctx, candidate, true)
}

func (b *Buyer) BuyForCandidate(ctx context.Context, c *domain.CandanateEVM, block bool) error {
	if block {
		ch := waiter.Block(ctx)
		defer close(ch)
	}

	ctx, span := tracer.Start(ctx, "usecase buyForCandidate",
		trace.WithSpanKind(trace.SpanKindInternal),
	)
	defer span.End()

	log.Info().Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
		Msg(fmt.Sprintf("CANDIDATE slug=%s nft=%s profit=%s priceL=%s %d priceO=%s %d",
			c.Slug, c.NFTID, c.Profit.String(),
			c.ValueListing, len(c.ValueListing),
			c.ValueOffer, len(c.ValueOffer),
		))

	now := time.Now()

	var (
		txBuy  domain.BuyTransaction
		txSell domain.SellTransaction
	)

	errs := domain.Errs{{Name: "ErrListing"}, {Name: "ErrOffer"}}

	wg := sync.WaitGroup{}
	wg.Go(func() {
		txBuy, errs[0].Err = b.fulfillListing(ctx, c)
	})

	txSell, errs[1].Err = b.fulfillOffer(ctx, c)

	wg.Wait()

	for _, item := range errs {
		if item.Err != nil {
			return fmt.Errorf("fulfillment: %w", item.Err)
		}
	}

	go b.saveCandidate(ctx, c)

	operID := crypto.Keccak256Hash([]byte(c.OrderHashListing + ":" + c.OrderHashOffer + ":" + c.Identifier))

	hash, receipt, err := b.EVM.Execute(ctx, txBuy, txSell, operID, c.BuilderTip)
	if err != nil {
		return fmt.Errorf("evm execute: %w", err)
	}

	b.rectipt(ctx, c, hash, receipt, c.BuilderTip)

	b.metrics.Duration("buy_nft", now)
	log.Info().
		Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
		Msg("delay=" + time.Since(now).String())

	return nil
}

func (b *Buyer) fulfillListing(ctx context.Context, c *domain.CandanateEVM) (domain.BuyTransaction, error) {
	txBuy, err := b.OS.FulfillListing(ctx, c, b.EVM.AddrExecHex())
	if err != nil {
		return domain.BuyTransaction{}, err
	}

	err = txBuy.ValidateTX(b.Filter, c)
	if err != nil {
		return domain.BuyTransaction{}, err
	}

	return txBuy, nil
}

func (b *Buyer) fulfillOffer(ctx context.Context, c *domain.CandanateEVM) (domain.SellTransaction, error) {
	txSell, err := b.OS.FulfillOffer(ctx, c, b.EVM.AddrExecHex())
	if err != nil {
		return domain.SellTransaction{}, err
	}

	return txSell, nil
}

func (b *Buyer) saveCandidate(ctx context.Context, c *domain.CandanateEVM) {
	candidate := domain.NewPostgresCandidate(
		c.Slug, c.Contract+"/"+c.Identifier,
		c.OrderHashListing, c.OrderHashOffer,
		c.ValueListing, c.ValueOffer, c.Profit.String(),
	)

	err := transaction.Wrap(ctx, func(ctx context.Context) error {
		err := b.postgres.CreateCandidate(ctx, candidate)
		if err != nil {
			return fmt.Errorf("сreateCandidate: %w", err)
		}

		return nil
	})
	if err != nil {
		log.Error().Err(err).Msg("postgres: transaction.Wrap")
	}
}

func (b *Buyer) rectipt(ctx context.Context, c *domain.CandanateEVM, hash common.Hash, receipt *types.Receipt, builderTip *big.Int) {
	if receipt != nil {
		log.Info().
			Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
			Msg(fmt.Sprintf("SUCCESS tx=%s block=%d", hash.Hex(), receipt.BlockNumber.Uint64()))
	} else {
		log.Info().
			Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
			Msg("BROADCAST tx=" + hash.Hex())
	}

	go b.saveOperation(ctx, c, receipt, builderTip)
}

func (b *Buyer) saveOperation(ctx context.Context, c *domain.CandanateEVM, receipt *types.Receipt, builderTip *big.Int) {
	gasTotal := big.NewInt(0)
	if builderTip == nil {
		builderTip = big.NewInt(0)
	}
	hash := ""
	address := ""

	valueListingBig, err := parse.ParseBigErr(c.ValueListing)
	if err != nil {
		log.Error().Err(err).Msg("parce big")

		return
	}

	valueOfferBig, err := parse.ParseBigErr(c.ValueOffer)
	if err != nil {
		log.Error().Err(err).Msg("parce big")

		return
	}

	profit := new(big.Int).Sub(valueOfferBig, valueListingBig)
	if builderTip.Sign() > 0 {
		profit.Sub(profit, builderTip)
	}

	if receipt != nil {
		gasTotal = new(big.Int).Mul(receipt.EffectiveGasPrice, new(big.Int).SetUint64(receipt.GasUsed))
		profit.Sub(profit, gasTotal)

		hash = receipt.TxHash.Hex()
		address = receipt.ContractAddress.Hex()
	}

	candidate := domain.NewPostgresOperation(
		c.Slug, c.Contract+"/"+c.Identifier, hash, address,
		c.ValueListing, c.ValueOffer, builderTip.String(), gasTotal.String(), profit.String(),
	)

	err = transaction.Wrap(ctx, func(ctx context.Context) error {
		err := b.postgres.CreateOperation(ctx, candidate)
		if err != nil {
			return fmt.Errorf("сreateOperation: %w", err)
		}

		return nil
	})
	if err != nil {
		log.Error().Err(err).Msg("postgres: transaction.Wrap")
	}
}

func (b *Buyer) produceBrokerEvent(ctx context.Context, listing *domain.StreamEvent, topic string) {
	if !b.kafka.UseProducerEnabled() {
		return
	}

	value, err := json.Marshal(listing)
	if err != nil {
		log.Warn().Err(err).Msg("produceBrokerEvent: " + topic + ": json encode")

		return
	}

	nft := strings.Replace(listing.Payload.Item.NFTID, "ethereum/", "", 1)
	event := domain.KafkaEvent{Topic: topic, Key: []byte(nft), Value: value}

	err = b.kafka.Produce(ctx, event)
	if err != nil {
		log.Warn().Err(err).Msg("produceBrokerEvent: " + topic + ": kafka.Produce")

		return
	}
}
