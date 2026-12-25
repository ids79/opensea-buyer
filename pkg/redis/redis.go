package redis

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

type Config struct {
	Addr       string        `envconfig:"REDIS_ADDR"     required:"true"`
	Password   string        `envconfig:"REDIS_PASSWORD"`
	DB         int           `default:"0"                envconfig:"REDIS_DB"`
	BachSize   int           `default:"100"              envconfig:"REDIS_BACH_SIZE"`
	Expiration time.Duration `default:"7d"               envconfig:"REDIS_EXPIRATION"`
}

type Client struct {
	*redis.Client

	BachSize   int
	Expiration time.Duration
}

func New(ctx context.Context, c Config) (*Client, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     c.Addr,
		Password: c.Password,
		DB:       c.DB,
	})

	err := client.Ping(ctx).Err()
	if err != nil {
		return nil, err
	}

	return &Client{Client: client, BachSize: c.BachSize, Expiration: c.Expiration}, nil
}

func (c *Client) Close() {
	err := c.Client.Close()
	if err != nil {
		log.Error().Err(err).Msg("redis: close")
	}

	log.Info().Msg("redis: closed")
}
