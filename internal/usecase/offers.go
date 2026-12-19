package usecase

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/rs/zerolog/log"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/parse"
)

type Offers struct {
	Filter *domain.Filter
	Redis  Redis
	kafka  Kafka
}

func NewOffers(redis Redis, kafka Kafka, filter *domain.Filter) *Offers {
	return &Offers{
		Filter: filter,
		Redis:  redis,
		kafka:  kafka,
	}
}

func (o *Offers) CheckOffer(ctx context.Context, offer domain.StreamEvent) bool {
	if !o.Filter.CheckOffer(offer) {
		return false
	}

	valueOffer, baAmount := domain.GetOfferValue(offer)
	if baAmount {
		return false
	}

	nft := strings.Replace(offer.Payload.Item.NFTID, "ethereum/", "", 1)

	keys := []string{nft, offer.Payload.Collection.Slug}

	return o.OfferPriceIsMore(ctx, valueOffer, keys)
}

func (o *Offers) SafeOffer(ctx context.Context, offer domain.StreamEvent) {
	value, err := json.Marshal(offer)
	if err != nil {
		log.Warn().Err(err).Msg("usecase SafeOffers: json encode")

		return
	}

	nft := strings.Replace(offer.Payload.Item.NFTID, "ethereum/", "", 1)
	event := domain.KafkaEvent{Topic: "offers", Key: []byte(nft), Value: value}

	err = o.kafka.Produce(ctx, event)
	if err != nil {
		log.Warn().Err(err).Msg("usecase SafeOffers: jkafka.Produce")

		return
	}
}

func (o *Offers) OfferPriceIsMore(ctx context.Context, offerPrice string, keys []string) bool {
	prices := o.Redis.GetValues(ctx, keys)
	nftPrice, ok1 := prices[keys[0]]

	slugPrice, ok2 := prices[keys[1]]
	if !ok1 || !ok2 {
		return false
	}

	offerPriceBig := parse.ParseBig(offerPrice)

	_, nftPrice, _ = strings.Cut(nftPrice, ":")
	slugPrice, _, _ = strings.Cut(slugPrice, ":")

	if nftPrice == "" || slugPrice == "" {
		return false
	}

	nftPriceBig := parse.ParseBig(nftPrice)
	slugPriceBig := parse.ParseBig(slugPrice)

	return o.Filter.CompareWith(offerPriceBig, slugPriceBig) && o.Filter.CompareWith(offerPriceBig, nftPriceBig)
}
