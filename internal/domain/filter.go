package domain

import (
	"context"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"

	"opensea-buyer/pkg/parse"
)

type Config struct {
	Collections    []string `envconfig:"PROHIBITED_COLLECTIONS"`
	Contracts      []string `envconfig:"PROHIBITED_CONTRACTS"`
	Makers         []string `envconfig:"PROHIBITED_MAKERS"`
	MaxPriceWei    *big.Int `default:"1000000000000000"         envconfig:"MAX_PRICE_WEI"`   // 0.001 ETH
	MinProfitWei   *big.Int `default:"5000000000000000"         envconfig:"MIN_PROFIT_WEI"`  // 0.005 ETH
	MinListingtWei *big.Int `default:"500000000000000"          envconfig:"MIN_LISTING_WEI"` // 0.0005 ETH
	PaymentToken   string   `envconfig:"PAYMENT_TOKEN"`
}

type OperationType int

const (
	SlugValue OperationType = iota
	ListingValue
	OfferValue
)

type Filter struct {
	collections    []string
	contracts      []string
	makers         []string
	maxPriceWei    *big.Int
	minProfitWei   *big.Int
	MinListingtWei *big.Int
	PaymentToken   string
}

func NewFilter(cfg Config) *Filter {
	return &Filter{
		collections:    cfg.Collections,
		contracts:      cfg.Contracts,
		makers:         cfg.Makers,
		maxPriceWei:    cfg.MaxPriceWei,
		minProfitWei:   cfg.MinProfitWei,
		MinListingtWei: cfg.MinListingtWei,
		PaymentToken:   strings.ToLower(cfg.PaymentToken),
	}
}

func (c *Filter) CheckListing(l StreamEvent) bool {
	p := l.Payload
	if p.Chain != ETH || p.IsPrivate || common.HexToAddress(p.PaymentToken.Address) != (common.Address{}) {
		return false
	}

	return p.Quantity > 0 &&
		checkInSlice(c.collections, p.Collection.Slug) &&
		checkInSlice(c.makers, p.Maker.Address) &&
		checkWei(p, c.maxPriceWei) &&
		checkExpirationDate(p.ExpirationDate) &&
		checkConracts(c.contracts, l.Payload.ProtocolData.Parameters.Offer)
}

func (c *Filter) CheckOffer(o StreamEvent) bool {
	p := o.Payload
	if p.Chain != ETH || p.IsPrivate || !strings.EqualFold(p.PaymentToken.Address, c.PaymentToken) {
		return false
	}

	offers := o.Payload.ProtocolData.Parameters.Offer
	if len(offers) == 0 || offers[0].StartAmount != offers[0].EndAmount {
		return false
	}

	return p.Quantity > 0 &&
		checkInSlice(c.collections, p.Collection.Slug) &&
		checkInSlice(c.makers, p.Maker.Address) &&
		checkExpirationDate(p.ExpirationDate) &&
		checkConracts(c.contracts, p.ProtocolData.Parameters.Offer)
}

func (c *Filter) CheckMinWei(value *big.Int, operType OperationType) bool {
	if operType == ListingValue {
		return value.Cmp(c.MinListingtWei) > 0
	} else {
		return value.Cmp(c.minProfitWei) > 0
	}
}

func (c *Filter) ChoseOffer(ctx context.Context, offers []*OfferList,
	valueBig *big.Int, contract string,
) (chosen *OfferList, chosenValue, chosenProfit *big.Int) {

	for _, o := range offers {
		if o.Asset.Contract != contract {
			continue
		}

		valueOfferBig, badAmount := GetFullOfferValue(o.Price.Value, o.ProtocolData.Parameters.Consideration)
		if badAmount {
			continue
		}

		if valueOfferBig.Cmp(valueBig) <= 0 {
			continue
		}

		profitBig := new(big.Int).Sub(valueOfferBig, valueBig)
		if profitBig.Cmp(c.minProfitWei) < 0 {
			continue
		}

		if chosen == nil || valueOfferBig.Cmp(chosenValue) > 0 {
			chosen = o
			chosenValue = valueOfferBig
			chosenProfit = profitBig
		}
	}

	return
}

func (c *Filter) CheckChosenListing(ctx context.Context, l *OfferList, valueOfferBig *big.Int, contract string) *big.Int {
	if l.Asset.Contract != contract {
		return new(big.Int)
	}

	valueListingBig, err := parse.ParseBigErr(l.Price.Value)
	if err != nil {
		return new(big.Int)
	}

	if valueListingBig.Cmp(valueOfferBig) > 0 {
		return new(big.Int)
	}

	profit := new(big.Int).Sub(valueOfferBig, valueListingBig)
	if profit.Cmp(c.minProfitWei) < 0 {
		return new(big.Int)
	}
	return profit
}

func (c *Filter) CompareWith(valueBig, valueMin *big.Int) bool {
	return valueBig.Cmp(valueMin) > 0 && new(big.Int).Sub(valueBig, valueMin).Cmp(c.minProfitWei) >= 0
}

func checkConracts(contracts []string, items []Item) bool {
	if len(items) == 0 {
		return false
	}

	if len(contracts) == 0 {
		return true
	}

	for _, item := range items {
		if item.ItemType > 1 { // ERC721 / ERC1155
			if slices.Contains(contracts, strings.ToLower(item.Token)) {
				return false
			}
		}
	}

	return true
}

func checkInSlice(sl []string, value string) bool {
	return len(sl) == 0 || len(sl) > 0 && slices.Contains(sl, value)
}

func checkExpirationDate(expirationDate string) bool {
	if expirationDate != "" {
		t, err := time.Parse(time.RFC3339Nano, expirationDate)
		if err != nil {
			return false
		}

		if !time.Now().UTC().Before(t) {
			return false
		}
	}

	return true
}

func checkWei(p Payload, maxPriceWei *big.Int) bool {
	value := strings.TrimSpace(p.BasePrice)
	if value == "" {
		return false
	}

	valueBig, err := parse.ParseBigErr(value)
	if err != nil {
		return false
	}

	if valueBig.Sign() < 0 {
		return false
	}

	if maxPriceWei != nil && valueBig.Cmp(maxPriceWei) > 0 {
		return false
	}

	return true
}
