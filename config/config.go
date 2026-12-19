package config

import (
	"errors"
	"io/fs"
	"os"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"
	"github.com/rs/zerolog/log"

	"opensea-buyer/internal/adapter/evm"
	"opensea-buyer/internal/adapter/kafka_producer"
	"opensea-buyer/internal/adapter/opensea"
	"opensea-buyer/internal/controller/grpc"
	"opensea-buyer/internal/controller/kafka_consumer"
	"opensea-buyer/internal/controller/stream"
	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/httpserver"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/otel"
	"opensea-buyer/pkg/postgres"
	"opensea-buyer/pkg/redis"
)

type Config struct {
	DRY_RUN          bool `default:"true"`
	WorkerCount      int  `default:"1"     envconfig:"WORKER_COUNT"`
	SavePriceListing bool `default:"false" envconfig:"SAVE_PRICE_LISTING"`

	Postgres      postgres.Config
	Redis         redis.Config
	KafkaProducer kafka_producer.Config
	KafkaConsumer kafka_consumer.Config

	EnvCfg     evm.Config
	OpenseaCfg opensea.Config
	FilterCfg  domain.Config
	StreamCfg  stream.Config

	HTTP        httpserver.Config
	GRPC        grpc.Config
	OTEL        otel.Config
	Loger       logger.Config
	Pushgateway metrics.PusherConfig
}

func GetConfig() Config {
	_, err := os.Stat(".env")
	if !errors.Is(err, fs.ErrNotExist) {
		err := godotenv.Load()
		if err != nil {
			log.Fatal().Err(err).Msg("load .env")
		}
	}

	var config Config

	err = envconfig.Process("", &config)
	if err != nil {
		log.Fatal().Err(err).Msg("config new")
	}

	return config
}
