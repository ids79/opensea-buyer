package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rs/zerolog/log"

	"opensea-buyer/config"
	"opensea-buyer/internal/controller/grpc"
	"opensea-buyer/internal/controller/http"
	"opensea-buyer/internal/controller/kafka_consumer"
	"opensea-buyer/internal/controller/stream"
	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/httpserver"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/router"
	"opensea-buyer/pkg/waiter"
)

func Run(ctx context.Context, usecases *usecase.Usecases, conf config.Config) {
	// Opensea Stream
	strimMetrics := metrics.NewStream()
	osStrim := stream.New(conf.StreamCfg, strimMetrics)

	// GRPC
	grpcServer, err := grpc.New(ctx, conf.GRPC, usecases.Manager)
	if err != nil {
		log.Error().Err(err).Msg("grpc.New")

		return
	}

	// HTTP
	r := router.New()
	http.ProfileRouter(r, usecases, metrics.NewHTTPServer())
	httpServer := httpserver.New(r, conf.HTTP)

	wg := sync.WaitGroup{}
	// "item_received_bid", "item_sold", "collection_offer", "trait_offer"
	wg.Go(func() {
		osStrim.Run(ctx, []string{"item_listed", "item_sold", "collection_offer", "trait_offer"}, "*")
	})

	// Kafka consumer
	if conf.KafkaConsumer.UseConsumer {
		kafkaConsumer := kafka_consumer.New(ctx, conf.KafkaConsumer)

		wg.Go(func() {
			kafkaConsumer.Run(ctx, usecases.Buyer)
		})

		defer kafkaConsumer.Close()
	}

	for range conf.WorkerCount {
		wg.Go(func() {
			offersUscases(ctx, usecases, osStrim.Offers(), strimMetrics, conf)
		})
	}

	wg.Go(func() {
		listingsUscases(ctx, usecases, osStrim.Listings(), strimMetrics, conf)
	})

	wg.Wait()

	osStrim.Close()
	grpcServer.Close()
	httpServer.Close()
}

func listingsUscases(ctx context.Context,
	usecases *usecase.Usecases,
	listings <-chan domain.StreamEvent,
	m *metrics.Stream,
	conf config.Config,
) {
	for {
		waiter.Wait(ctx)

		select {
		case <-ctx.Done():
			return
		case listing := <-listings:
			now := time.Now()

			if usecases.Listings.CheckListing(ctx, listing) {
				go func() {
					err := usecases.Buyer.BuyByListing(ctx, &listing)
					if err != nil && !errors.Is(err, domain.ErrNoProfitableOffer) {
						log.Warn().Err(err).Msg("BuyByListing")
					}
				}()

				if conf.KafkaProducer.UseProducer {
					usecases.Listings.SafeListing(ctx, listing)
				}
			}

			if conf.SavePriceListing {
				usecases.Streamer.SavePrice(ctx, listing)
			}

			m.Stream_duration("listing", now)
		}
	}
}

func offersUscases(ctx context.Context,
	usecases *usecase.Usecases,
	offers <-chan domain.StreamEvent,
	m *metrics.Stream,
	conf config.Config,
) {
	for {
		waiter.Wait(ctx)

		select {
		case <-ctx.Done():
			return
		case offer := <-offers:
			now := time.Now()

			if offer.EventType == "item_received_bid" && usecases.Offers.CheckOffer(ctx, offer) {
				go func() {
					err := usecases.Buyer.BuyByOffer(ctx, &offer)
					if err != nil && !errors.Is(err, domain.ErrNoProfitableOffer) {
						log.Warn().Err(err).Msg("BuyByOffer")
					}
				}()

				if conf.KafkaProducer.UseProducer {
					usecases.Offers.SafeOffer(ctx, offer)
				}
			}

			usecases.Streamer.SavePrice(ctx, offer)
			m.Stream_duration("offer", now)
		}
	}
}
