package usecase

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"

	"github.com/rs/zerolog/log"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/parse"
)

type Listings struct {
	Filter *domain.Filter
	Redis  Redis
	kafka  Kafka
}

func NewListings(redis Redis, kafka Kafka, filter *domain.Filter) *Listings {
	return &Listings{
		Filter: filter,
		Redis:  redis,
		kafka:  kafka,
	}
}

func (l *Listings) CheckListing(ctx context.Context, listing domain.StreamEvent) bool {
	if !l.Filter.CheckListing(listing) {
		return false
	}

	nft := strings.Replace(listing.Payload.Item.NFTID, "ethereum/", "", 1)

	keys := []string{nft, listing.Payload.Collection.Slug}

	return l.OfferPriceIsMore(ctx, listing.Payload.BasePrice, keys)
}

func (l *Listings) SafeListing(ctx context.Context, listing domain.StreamEvent) {
	value, err := json.Marshal(listing)
	if err != nil {
		log.Warn().Err(err).Msg("usecase SafeListings: json encode")

		return
	}

	nft := strings.Replace(listing.Payload.Item.NFTID, "ethereum/", "", 1)
	event := domain.KafkaEvent{Topic: "listings", Key: []byte(nft), Value: value}

	err = l.kafka.Produce(ctx, event)
	if err != nil {
		log.Warn().Err(err).Msg("usecase SafeListings: jkafka.Produce")

		return
	}
}

func (l *Listings) OfferPriceIsMore(ctx context.Context, listingPrice string, keys []string) bool {
	prices := l.Redis.GetValues(ctx, keys)
	nftPrice, ok1 := prices[keys[0]]

	slugPrice, ok2 := prices[keys[1]]
	if !ok1 && !ok2 {
		return false
	}

	listingPriceBig := parse.ParseBig(listingPrice)

	return ok1 && l.compareWithOffer(listingPriceBig, nftPrice) || ok2 && l.compareWithOffer(listingPriceBig, slugPrice)
}

func (l *Listings) compareWithOffer(listingPriceBig *big.Int, offerPrice string) bool {
	offerPrice, _, _ = strings.Cut(offerPrice, ":")
	if offerPrice == "" {
		return false
	}

	offerPriceBig := parse.ParseBig(offerPrice)

	return l.Filter.CompareWith(offerPriceBig, listingPriceBig)
}
