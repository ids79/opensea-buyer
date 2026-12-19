package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/rs/zerolog/log"

	"opensea-buyer/config"
	"opensea-buyer/internal/adapter/redis"
	"opensea-buyer/internal/controller/stream"
	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/metrics"
	redislib "opensea-buyer/pkg/redis"
)

func main() {
	conf := config.GetConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// logger
	logCloser := logger.Init(conf.Loger)
	defer logCloser.Close()

	// Redis client
	rLib, err := redislib.New(ctx, conf.Redis)
	if err != nil {
		log.Error().Err(fmt.Errorf("redislib new: %w", err)).Send()

		return
	}

	redisClient := redis.New(rLib)

	// Filter
	filter := domain.NewFilter(conf.FilterCfg)

	// []string{"item_received_bid", "collection_offer", "collection_offer"}
	osStrim := stream.New(conf.StreamCfg, metrics.NewOpensea())

	wg := sync.WaitGroup{}

	wg.Go(func() {
		osStrim.Run(ctx, []string{"item_sold", "item_received_bid", "collection_offer"}, "*")
	})

	streamer := usecase.NewStreamer(redisClient, filter)

	for range conf.WorkerCount {
		wg.Go(func() {
			for {
				select {
				case <-ctx.Done():
					return
				case offer := <-osStrim.Offers():
					streamer.SavePrice(ctx, offer)
				}
			}
		})
	}

	wg.Wait()
}
