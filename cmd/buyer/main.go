package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/rs/zerolog/log"

	"opensea-buyer/config"
	"opensea-buyer/internal/adapter/evm"
	"opensea-buyer/internal/adapter/kafka_producer"
	"opensea-buyer/internal/adapter/opensea"
	"opensea-buyer/internal/adapter/postgres"
	"opensea-buyer/internal/adapter/redis"
	"opensea-buyer/internal/app"
	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/otel"
	pgpool "opensea-buyer/pkg/postgres"
	redislib "opensea-buyer/pkg/redis"
	"opensea-buyer/pkg/transaction"
	"opensea-buyer/pkg/waiter"
)

func main() {
	conf := config.GetConfig()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx = waiter.Init(ctx)

	// logger
	logCloser := logger.Init(conf.Loger)
	defer logCloser.Close()

	// Metrics
	metricsPusher := metrics.NewPusher(conf.Pushgateway)
	defer metricsPusher.Close()

	// OTEL
	err := otel.Init(ctx, conf.OTEL)
	if err != nil {
		log.Error().Err(err).Msg("otel.Init")

		return
	}
	defer otel.Close()

	// Postgres
	pgPool, err := pgpool.New(ctx, conf.Postgres)
	if err != nil {
		log.Error().Err(err).Msg("postgres.New")

		return
	}
	defer pgPool.Close()

	transaction.Init(pgPool)

	// Redis
	redisLib, err := redislib.New(ctx, conf.Redis)
	if err != nil {
		log.Error().Err(fmt.Errorf("redislib new: %w", err)).Send()

		return
	}
	defer redisLib.Close()

	// EVM client
	evmClient, err := evm.New(ctx, conf.EnvCfg)
	if err != nil {
		log.Error().Err(fmt.Errorf("evm client new: %w", err)).Send()

		return
	}
	defer evmClient.Close()

	// Kafka producer
	kafkaProducer := kafka_producer.New(conf.KafkaProducer, metrics.NewProcess())
	defer kafkaProducer.Close()

	// Opensea client
	osClient := opensea.NewClient(ctx, conf.OpenseaCfg)

	app.Run(ctx, usecase.GetUsecases(
		osClient, evmClient,
		postgres.New(), redis.New(redisLib), kafkaProducer,
		domain.NewFilter(conf.FilterCfg), metrics.NewBuyer(),
	), conf)
}
