package usecase

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/parse"
)

type SourceData struct {
	key      string
	value    string
	operType domain.OperationType
}

type Streamer struct {
	redis     Redis
	filter    *domain.Filter
	mu        *sync.Mutex
	sorceData []SourceData
	keyVals   []string
}

func NewStreamer(redis Redis, filter *domain.Filter) *Streamer {
	return &Streamer{
		redis:     redis,
		filter:    filter,
		mu:        &sync.Mutex{},
		sorceData: make([]SourceData, 0, redis.GetBachSize()),
		keyVals:   make([]string, 0, redis.GetBachSize()),
	}
}

func (s *Streamer) SaveOffers(ctx context.Context, offers <-chan domain.StreamEvent) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case line := <-offers:
			if line.Payload.Chain != "ethereum" || line.Payload.Quantity > 1 {
				break
			}

			price, err := getPrice(line)
			if err != nil {
				return fmt.Errorf("getPrice: %w", err)
			}

			offerJSON, err := marshalOffer(price, line.Payload)
			if err != nil {
				return err
			}

			expirationTime, err := time.Parse(time.RFC3339, line.Payload.ExpirationDate)
			if err != nil {
				return fmt.Errorf("failed to parse expiration date: %w", err)
			}

			err = s.redis.SaveOffer(ctx, getKey(line), expirationTime, offerJSON)
			if err != nil {
				return fmt.Errorf("SaveOffer: %w", err)
			}
		}
	}
}

func (s *Streamer) SavePrice(ctx context.Context, offer domain.StreamEvent) {
	value, badAmount := domain.GetOfferValue(offer)
	if offer.Payload.Chain != domain.ETH || badAmount {
		return
	}

	var (
		key      string
		operType domain.OperationType
	)

	if offer.EventType == "collection_offer" || offer.EventType == "trait_offer" {
		key = offer.Payload.Collection.Slug
		value = value + ":" + offer.Payload.OrderHash
		operType = domain.SlugValue
	} else {
		key = strings.Replace(offer.Payload.Item.NFTID, "ethereum/", "", 1)
		if offer.EventType == "item_listed" {
			operType = domain.ListingValue
		} else {
			operType = domain.OfferValue
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.appendSlices(key, value, operType)

	if len(s.sorceData) < cap(s.sorceData) {
		return
	}

	prices := s.redis.GetValues(ctx, s.getKeys())
	s.formingKeyVals(prices)

	expirationTime, err := time.ParseInLocation(time.RFC3339, offer.Payload.ExpirationDate, time.UTC)
	if err != nil {
		fmt.Println(offer.EventType)
		expirationTime = time.Now().Add(1 * time.Minute)
	}

	err = s.redis.SetValues(ctx, s.keyVals, time.Until(expirationTime))
	if err != nil {
		log.Warn().Err(err).Msg("usecase SavePrice: redis SetValue")
	}

	s.shiftSlices()
}

func (s *Streamer) appendSlices(key, value string, operType domain.OperationType) {
	data := SourceData{key: key, value: value, operType: operType}
	s.sorceData = append(s.sorceData, data)
}

func (s *Streamer) shiftSlices() {
	s.sorceData = s.sorceData[:0]
	s.keyVals = s.keyVals[:0]
}

func (s *Streamer) formingKeyVals(prices map[string]string) {
	for _, data := range s.sorceData {
		v, hesh, _ := strings.Cut(data.value, ":")

		valueBig, err := parse.ParseBigErr(v)
		if err != nil {
			log.Warn().Err(fmt.Errorf("parse base price: %w", err)).Msg("usecase SavePrice")

			continue
		}

		if !s.filter.CheckMinWei(valueBig, data.operType) {
			continue
		}

		price, ok := prices[data.key]
		if !ok {
			if data.operType == domain.ListingValue {
				s.keyValsAdd(data.key, "", data.value)
			} else {
				s.keyValsAdd(data.key, v, hesh)
			}

			continue
		}

		s.addValue(data.key, hesh, price, valueBig, data.operType)
	}
}

func (s *Streamer) addValue(key, hesh, price string, valueBig *big.Int, operType domain.OperationType) {
	price, p1, p2 := parsePrice(price, operType)

	priceBig, err := parse.ParseBigErr(price)
	if err != nil {
		log.Warn().Err(fmt.Errorf("parse saving price: %w", err)).Msg("usecase SavePrice")

		switch operType {
		case domain.ListingValue:
			s.keyValsAdd(key, p1, valueBig.String())
		case domain.OfferValue:
			s.keyValsAdd(key, valueBig.String(), p2)
		case domain.SlugValue:
			s.keyValsAdd(key, valueBig.String(), hesh)
		}

		return
	}

	switch {
	case operType == domain.ListingValue && valueBig.Cmp(priceBig) < 0:
		s.keyValsAdd(key, p1, valueBig.String())
	case operType == domain.OfferValue && valueBig.Cmp(priceBig) > 0:
		s.keyValsAdd(key, valueBig.String(), p2)
	case operType == domain.SlugValue && valueBig.Cmp(priceBig) > 0:
		s.keyValsAdd(key, valueBig.String(), hesh)
	}
}

func (s *Streamer) keyValsAdd(key, value1, value2 string) {
	strs := []string{key, value1, value2}
	values := strings.Join(strs, ":")
	s.keyVals = append(s.keyVals, values)
}

func (s *Streamer) getKeys() []string {
	keys := make([]string, 0, len(s.sorceData))
	for _, data := range s.sorceData {
		keys = append(keys, data.key)
	}

	return keys
}

func parsePrice(price string, operType domain.OperationType) (p, p1, p2 string) {
	p1, p2, _ = strings.Cut(price, ":")
	if operType == domain.ListingValue {
		if p2 == "" {
			p2 = "100000000000000000000"
		}

		p = p2
	} else {
		p = p1
	}

	return p, p1, p2
}

func marshalOffer(price string, payload domain.Payload) ([]byte, error) {
	offer := Offer{Price: price, OrderHash: payload.OrderHash, Quantity: payload.Quantity}

	offerJSON, err := json.Marshal(offer)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal offer for redis: %w", err)
	}

	return offerJSON, nil
}

func getPrice(line domain.StreamEvent) (string, error) {
	price, err := parse.ParseBigErr(line.Payload.BasePrice)
	if err != nil {
		return "", fmt.Errorf("invalid BasePrice: %w", err)
	}

	for _, consideration := range line.Payload.ProtocolData.Parameters.Consideration {
		if consideration.ItemType <= 1 {
			startAmount, err := parse.ParseBigErr(string(consideration.StartAmount))
			if err != nil {
				return "", fmt.Errorf("invalid StartAmount: %w", err)
			}

			price.Sub(price, startAmount)
		}
	}

	return price.String(), nil
}

func getKey(line domain.StreamEvent) string {
	var key string

	switch line.EventType {
	case "item_received_bid":
		key = strings.Replace(line.Payload.Item.NFTID, "ethereum/", "", 1)
	case "collection_offer":
		key = line.Payload.ContractCriteria.Address + "/" + line.Payload.CollectionCriteria.Slug
	}

	return key
}
