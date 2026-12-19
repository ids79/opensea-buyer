package redis

import (
	"opensea-buyer/pkg/redis"
)

type Redis struct {
	redis *redis.Client
}

func (r *Redis) GetBachSize() int {
	return r.redis.BachSize
}

func New(client *redis.Client) *Redis {
	return &Redis{
		redis: client,
	}
}
