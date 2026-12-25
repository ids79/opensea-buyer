package usecase

import (
	"context"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"opensea-buyer/internal/adapter/opensea"
	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/metrics"
)

//go:generate mockery

type Redis interface {
	GetBachSize() int
	SaveOffer(ctx context.Context, key string, ttl time.Time, offer []byte) error
	GetOffers(ctx context.Context, key string) ([]string, error)
	GetValue(ctx context.Context, key string) (string, bool)
	SetValue(ctx context.Context, key, value string, ttl time.Duration) error
	GetValues(ctx context.Context, keys []string) map[string]string
	SetValues(ctx context.Context, keyVals []string, ttl time.Duration) error
}

type Kafka interface {
	Produce(ctx context.Context, events ...domain.KafkaEvent) error
	UseProducerEnabled() bool
}

type Postgres interface {
	CreateCandidate(ctx context.Context, candidate domain.PostgresCandidate) error
	CreateOperation(ctx context.Context, candidate domain.PostgresOperation) error
	GetCandidates(ctx context.Context, input dto.GetCandidatesInput) ([]domain.PostgresCandidate, error)
	GetOperations(ctx context.Context, input dto.GetOperationsInput) ([]domain.PostgresOperation, error)
}

type OpenSeaClient interface {
	GetOffers(ctx context.Context, Slug, TokenID string, Quantity uint64) ([]*domain.OfferList, error)
	GetBestOffer(ctx context.Context, kind, Slug, TokenID string, Quantity uint64) (*domain.OfferList, error)
	FulfillListing(ctx context.Context, candidate *domain.CandanateEVM, buyer string) (domain.BuyTransaction, error)
	FulfillOffer(ctx context.Context, candidate *domain.CandanateEVM, executor string) (domain.SellTransaction, error)
}

type EVMClient interface {
	Execute(ctx context.Context,
		txBuy domain.BuyTransaction,
		txSell domain.SellTransaction,
		operID common.Hash,
		builderWei *big.Int,
	) (hash common.Hash, receipt *types.Receipt, err error)
	GetBuilderTipWei(*big.Int) *big.Int
	AddressHex() string
	AddrExecHex() string
}

type Offer struct {
	Price     string `json:"price"`
	OrderHash string `json:"order_hash"`
	Quantity  uint64 `json:"quantity"`
}

type Usecases struct {
	Buyer    *Buyer
	Listings *Listings
	Offers   *Offers
	Manager  *Manager
	Streamer *Streamer
}

func GetUsecases(osClient *opensea.Client,
	evmClient EVMClient,
	postgres Postgres,
	redisClient Redis,
	kafkaProducer Kafka,
	filter *domain.Filter,
	m *metrics.Buyer,
) *Usecases {
	// usecase manager
	manager := NewManager(postgres, redisClient, kafkaProducer)

	// Buyer uscase
	buyer := NewBuyer(osClient, evmClient, kafkaProducer, postgres, filter, m)

	// Listings uscase
	listings := NewListings(redisClient, kafkaProducer, filter)

	// Offers uscase
	Offers := NewOffers(redisClient, kafkaProducer, filter)

	// Strimer uscase
	streamer := NewStreamer(redisClient, filter)

	return &Usecases{
		Buyer:    buyer,
		Listings: listings,
		Offers:   Offers,
		Manager:  manager,
		Streamer: streamer,
	}
}
