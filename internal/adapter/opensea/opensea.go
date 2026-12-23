package opensea

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel/trace"

	"opensea-buyer/internal/domain"
	json_pkg "opensea-buyer/pkg/json"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/parse"
)

const fulfillmentEndpoint = "https://api.opensea.io/api/v2"

type Config struct {
	OpenseaAPIKeys     []string      `envconfig:"OPENSEA_API_KEYS"     required:"true"`
	FulfillmentAPIKeys [2]string     `envconfig:"FULFILLMENT_API_KEYS" required:"true"`
	UserAgent          string        `envconfig:"USER_AGENT"`
	Timeout            time.Duration `default:"6s"                     envconfig:"REQUEST_TIMEOUT"`
	ProtocolAddress    string        `envconfig:"PROTOCOL_ADDRESS"     required:"true"`
}

type Client struct {
	http               *http.Client
	openseaAPIKeys     []string
	surClient          atomic.Int64
	fulfillmentAPIKeys [2]string
	protocolAddress    common.Address
	userAgent          string
}

type OfferListResponse struct {
	Offers []domain.OfferList `json:"offers"`
}

type ProtocolData struct {
	Parameters OrderParametersJSON `json:"parameters"`
	Signature  string              `json:"signature"`
}
type OrderParametersJSON struct {
	Offerer                         string              `json:"offerer"`
	Zone                            string              `json:"zone"`
	Offer                           []ItemJSON          `json:"offer"`
	Consideration                   []ConsiderationJSON `json:"consideration"`
	OrderType                       uint8               `json:"orderType"`
	StartTime                       json_pkg.FlexString `json:"startTime"`
	EndTime                         json_pkg.FlexString `json:"endTime"`
	ZoneHash                        json_pkg.FlexString `json:"zoneHash"`
	Salt                            string              `json:"salt"`
	ConduitKey                      json_pkg.FlexString `json:"conduitKey"`
	TotalOriginalConsiderationItems json_pkg.FlexString `json:"totalOriginalConsiderationItems"`
	Counter                         json_pkg.FlexString `json:"counter"`
}
type ItemJSON struct {
	ItemType             uint8               `json:"itemType"`
	Token                string              `json:"token"`
	IdentifierOrCriteria json_pkg.FlexString `json:"identifierOrCriteria"`
	StartAmount          json_pkg.FlexString `json:"startAmount"`
	EndAmount            json_pkg.FlexString `json:"endAmount"`
}
type ConsiderationJSON struct {
	ItemJSON

	Recipient string `json:"recipient"`
}

type FulfillmentResponse struct {
	FulfillmentData struct {
		Orders []struct {
			Parameters OrderParametersJSON `json:"parameters"`
			Signature  string              `json:"signature"`
		} `json:"orders"`
		Transaction TransactionJSON `json:"transaction"`
	} `json:"fulfillment_data"`
}
type TransactionJSON struct {
	Chain          int64     `json:"chain"`
	To             string    `json:"to"`
	Function       string    `json:"function"`
	Value          string    `json:"value"`
	CalldataSuffix string    `json:"calldata_suffix"`
	InputData      InputData `json:"input_data"`
}

type InputData struct {
	AdvancedOrder       AdvancedOrderJSON        `json:"advancedOrder"`
	Orders              []AdvancedOrderJSON      `json:"orders"`
	CriteriaResolvers   []CriteriaResolverJSON   `json:"criteriaResolvers"`
	FulfillerConduitKey json_pkg.FlexString      `json:"fulfillerConduitKey"`
	Recipient           string                   `json:"recipient"`
	Parameters          BasicOrderParametersJSON `json:"parameters"`
}

type AdvancedOrderJSON struct {
	Parameters  OrderParametersJSON `json:"parameters"`
	Numerator   json_pkg.FlexString `json:"numerator"`
	Denominator json_pkg.FlexString `json:"denominator"`
	Signature   string              `json:"signature"`
	ExtraData   string              `json:"extraData"`
}
type CriteriaResolverJSON struct {
	OrderIndex    json_pkg.FlexString `json:"orderIndex"`
	Side          uint8               `json:"side"`
	Index         json_pkg.FlexString `json:"index"`
	Identifier    json_pkg.FlexString `json:"identifier"`
	CriteriaProof []string            `json:"criteriaProof"`
}

type AdditionalRecipientJSON struct {
	Amount    json_pkg.FlexString `json:"amount"`
	Recipient string              `json:"recipient"`
}

type BasicOrderParametersJSON struct {
	ConsiderationToken                string                    `json:"considerationToken"`
	ConsiderationIdentifier           json_pkg.FlexString       `json:"considerationIdentifier"`
	ConsiderationAmount               json_pkg.FlexString       `json:"considerationAmount"`
	Offerer                           string                    `json:"offerer"`
	Zone                              string                    `json:"zone"`
	OfferToken                        string                    `json:"offerToken"`
	OfferIdentifier                   json_pkg.FlexString       `json:"offerIdentifier"`
	OfferAmount                       json_pkg.FlexString       `json:"offerAmount"`
	BasicOrderType                    uint8                     `json:"basicOrderType"`
	StartTime                         json_pkg.FlexString       `json:"startTime"`
	EndTime                           json_pkg.FlexString       `json:"endTime"`
	ZoneHash                          json_pkg.FlexString       `json:"zoneHash"`
	Salt                              json_pkg.FlexString       `json:"salt"`
	OffererConduitKey                 json_pkg.FlexString       `json:"offererConduitKey"`
	FulfillerConduitKey               json_pkg.FlexString       `json:"fulfillerConduitKey"`
	TotalOriginalAdditionalRecipients json_pkg.FlexString       `json:"totalOriginalAdditionalRecipients"`
	AdditionalRecipients              []AdditionalRecipientJSON `json:"additionalRecipients"`
	Signature                         string                    `json:"signature"`
}

func NewClient(ctx context.Context, cfg Config) *Client {
	transport := &http.Transport{
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   20,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   3 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
	}

	client := &Client{
		openseaAPIKeys:     cfg.OpenseaAPIKeys,
		fulfillmentAPIKeys: cfg.FulfillmentAPIKeys,
		protocolAddress:    common.HexToAddress(cfg.ProtocolAddress),
		userAgent:          cfg.UserAgent,
		http: &http.Client{
			Transport: transport,
			Timeout:   cfg.Timeout,
		},
	}

	go func() {
		err := client.warmup(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("opensea warmup")
		}
	}()

	return client
}

func (c *Client) GetOffers(ctx context.Context, slug, tokenID string, quantity uint64) ([]*domain.OfferList, error) {
	var offersList OfferListResponse

	path := fmt.Sprintf("/offers/collection/%s/nfts/%s?limit=%d", slug, tokenID, 50)

	err := c.get(ctx, path, &offersList)
	if err != nil {
		return nil, err
	}

	var offers []*domain.OfferList

	for _, o := range offersList.Offers {
		if o.Status != "ACTIVE" || o.RemainingQuantity < 1 || uint64(o.RemainingQuantity) < quantity {
			continue
		}

		if !strings.EqualFold(o.Chain, domain.ETH) || o.Price.Decimals != 18 {
			continue
		}

		cur := strings.ToLower(o.Price.Currency)
		if cur != "eth" && cur != "weth" {
			continue
		}

		offers = append(offers, &o)
	}

	return offers, nil
}

func (c *Client) GetBestOffer(ctx context.Context,
	kind, slug, tokenID string, quantity uint64,
) (*domain.OfferList, error) {
	var offer domain.OfferList

	path := fmt.Sprintf("/%s/collection/%s/nfts/%s/best", kind, slug, tokenID)

	err := c.get(ctx, path, &offer)
	if err != nil {
		return nil, err // domain.ErrBestOfferEmpty
	}

	if offer.Status != "ACTIVE" || offer.RemainingQuantity < 1 || uint64(offer.RemainingQuantity) < quantity {
		return nil, domain.ErrBestOfferEmpty
	}

	if !strings.EqualFold(offer.Chain, domain.ETH) || offer.Price.Decimals != 18 {
		return nil, domain.ErrBestOfferEmpty
	}

	cur := strings.ToLower(offer.Price.Currency)
	if cur != "eth" && cur != "weth" {
		return nil, domain.ErrBestOfferEmpty
	}

	return &offer, nil
}

//nolint:lll
func (c *Client) FulfillListing(ctx context.Context, candidate *domain.CandanateEVM, buyer string) (domain.BuyTransaction, error) {
	ctx, span := tracer.Start(ctx, "opensea FulfillListing")
	defer span.End()

	listingBody := map[string]any{"listing": map[string]any{"hash": candidate.OrderHashListing, "chain": "ethereum", "protocol_address": c.protocolAddress.Hex()}, "fulfiller": map[string]string{"address": buyer}, "recipient": buyer, "units_to_fill": 1, "include_optional_creator_fees": false}

	log.Info().
		Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
		Msg(fmt.Sprintf("FulfillListing hash=%s time=%s ", candidate.OrderHashListing, candidate.EventTimestamL))

	var out FulfillmentResponse

	err := c.post(ctx, "/listings/fulfillment_data", listingBody, &out, c.fulfillmentAPIKeys[0])
	if err != nil {
		return domain.BuyTransaction{}, fmt.Errorf("buy fulfillment: %w", err)
	}

	tx := out.FulfillmentData.Transaction

	buyData, buyValue, err := buildFulfillOrderCalldata(ctx, tx)
	if err != nil {
		return domain.BuyTransaction{}, fmt.Errorf("order calldata buy: %w", err)
	}
	go json_pkg.PrintJson(candidate.NFTID, candidate.OrderHashListing, tx)
	return domain.BuyTransaction{
		Chain: tx.Chain,
		To:    common.HexToAddress(tx.To),
		Value: buyValue,
		Data:  hexutil.Encode(buyData),
	}, nil
}

//nolint:lll
func (c *Client) FulfillOffer(ctx context.Context, candidate *domain.CandanateEVM, executor string) (domain.SellTransaction, error) {
	ctx, span := tracer.Start(ctx, "opensea FulfillOffer")
	defer span.End()

	offerBody := map[string]any{"offer": map[string]any{"hash": candidate.OrderHashOffer, "chain": "ethereum", "protocol_address": c.protocolAddress}, "consideration": map[string]string{"asset_contract_address": candidate.Contract, "token_id": candidate.Identifier}, "fulfiller": map[string]string{"address": candidate.MakerAddress}, "units_to_fill": 1, "include_optional_creator_fees": false}

	log.Info().
		Str("trace_id", trace.SpanContextFromContext(ctx).TraceID().String()).
		Msg(fmt.Sprintf("FulfillOffer hash=%s address=%s", candidate.OrderHashOffer, candidate.MakerAddress))

	var sellFD FulfillmentResponse

	err := c.post(ctx, "/offers/fulfillment_data", offerBody, &sellFD, c.fulfillmentAPIKeys[1])
	if err != nil {
		return domain.SellTransaction{}, fmt.Errorf("sell fulfillment: %w", err)
	}

	tx := sellFD.FulfillmentData.Transaction
	tx.InputData.Recipient = executor

	sellData, sellValue, err := buildFulfillOrderCalldata(ctx, tx)
	if err != nil {
		return domain.SellTransaction{}, fmt.Errorf("order calldata sell: %w", err)
	}

	itemType, token, identifier, err := getSellNFT(tx)
	if err != nil {
		return domain.SellTransaction{}, fmt.Errorf("get sell nft: %w", err)
	}
	go json_pkg.PrintJson(candidate.NFTID, candidate.OrderHashOffer, tx)
	conduitKey, err := parse.ParseBytes32(string(tx.InputData.FulfillerConduitKey))
	if err != nil && !errors.Is(err, parse.ErrByte32IsEmpty) {
		return domain.SellTransaction{}, fmt.Errorf("parse conduitKey sel: %w", err)
	}

	return domain.SellTransaction{
		To:         common.HexToAddress(tx.To),
		Value:      sellValue,
		Data:       hexutil.Encode(sellData),
		ItemType:   itemType,
		Token:      token,
		ConduitKey: conduitKey,
		Identifier: identifier,
	}, nil
}

func (c *Client) post(ctx context.Context, path string, body, out any, apiKey string) error {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fulfillmentEndpoint+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	if apiKey == "" {
		apiKey = c.getCurAPIKey()
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)

	r, err := c.http.Do(req)
	if err != nil {
		return err
	}

	defer r.Body.Close()

	raw, _ := io.ReadAll(r.Body)
	if r.StatusCode/100 != 2 {
		return fmt.Errorf("opensea POST %s: %s: %s", path, r.Status, string(raw))
	}

	err = json.Unmarshal(raw, out)
	if err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}

	return nil
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fulfillmentEndpoint+path, http.NoBody)
	if err != nil {
		return err
	}

	req.Header.Set("X-Api-Key", c.getCurAPIKey())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)

	r, err := c.http.Do(req)
	if err != nil {
		return err
	}

	defer r.Body.Close()

	raw, _ := io.ReadAll(r.Body)
	if r.StatusCode/100 != 2 {
		return fmt.Errorf("opensea GET %s: %s: %s", path, r.Status, string(raw))
	}

	return json.Unmarshal(raw, out)
}

func (c *Client) warmup(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://api.opensea.io", http.NoBody)
	if err != nil {
		return err
	}

	req.Header.Set("X-Api-Key", c.getCurAPIKey())

	if c.userAgent != "" {
		req.Header.Set("User-Agent", c.userAgent)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("warmup: %w", err)
	}

	if resp != nil {
		err = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("warmup: %w", err)
		}
	}

	return nil
}

func getSellNFT(tx TransactionJSON) (uint8, common.Address, *big.Int, error) {
	if strings.Contains(tx.Function, "fulfillBasicOrder_efficient_6GL6yc") {
		token := tx.InputData.Parameters.ConsiderationToken

		identifier, err := parse.ParseBigErr(tx.InputData.Parameters.ConsiderationToken)
		if err != nil {
			return 0, common.Address{}, nil, fmt.Errorf("parse identifier: %w", err)
		}

		return 2, common.HexToAddress(token), identifier, nil
	}

	consideration := tx.InputData.AdvancedOrder.Parameters.Consideration
	if strings.Contains(tx.Function, "matchAdvancedOrders") {
		consideration = tx.InputData.Orders[0].Parameters.Consideration
	}

	return getConsideration(consideration, tx.InputData.CriteriaResolvers)
}

func getConsideration(
	consideration []ConsiderationJSON, resolvers []CriteriaResolverJSON,
) (uint8, common.Address, *big.Int, error) {
	for i, x := range consideration {
		if x.ItemType != 2 && x.ItemType != 3 && x.ItemType != 4 && x.ItemType != 5 {
			continue
		}

		if x.ItemType == 4 || x.ItemType == 5 {
			id, err := resolveCriteriaIdentifier(resolvers, i)
			if err != nil {
				return 0, common.Address{}, nil, err
			}

			return x.ItemType - 2, common.HexToAddress(x.Token), id, nil
		}

		id, err := parse.ParseBigErr(string(x.IdentifierOrCriteria))
		if err != nil {
			return 0, common.Address{}, nil, fmt.Errorf("parse identifier: %w", err)
		}

		return x.ItemType, common.HexToAddress(x.Token), id, nil
	}

	return 0, common.Address{}, nil, errors.New("has no ERC721/ERC1155 NFT consideration")
}

// criteriaResolverSideConsideration is Seaport's Side.CONSIDERATION (1), used
// to tell a CriteriaResolver's "side" field apart from Side.OFFER (0).
const criteriaResolverSideConsideration = 1

func resolveCriteriaIdentifier(resolvers []CriteriaResolverJSON, itemIndex int) (*big.Int, error) {
	for _, r := range resolvers {
		if r.Side != criteriaResolverSideConsideration {
			continue
		}

		orderIndex, err := parse.ParseBigErr(string(r.OrderIndex))
		if err != nil {
			return nil, fmt.Errorf("parse resolver orderIndex: %w", err)
		}

		if orderIndex.Sign() != 0 {
			continue
		}

		index, err := parse.ParseBigErr(string(r.Index))
		if err != nil {
			return nil, fmt.Errorf("parse resolver index: %w", err)
		}

		if index.Cmp(big.NewInt(int64(itemIndex))) != 0 {
			continue
		}

		id, err := parse.ParseBigErr(string(r.Identifier))
		if err != nil {
			return nil, fmt.Errorf("parse resolver identifier: %w", err)
		}

		return id, nil
	}

	return nil, fmt.Errorf("no criteria resolver for consideration item %d", itemIndex)
}

func (c *Client) getCurAPIKey() string {
	cur := c.surClient.Add(1)
	if cur >= int64(len(c.openseaAPIKeys)) {
		c.surClient.Store(0)

		cur = 0
	}

	return c.openseaAPIKeys[cur]
}
