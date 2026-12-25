package redis

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (r *Redis) SaveOffer(ctx context.Context, key string, ttl time.Time, offer []byte) error {
	err := r.add(ctx, key, offer, ttl)
	if err != nil {
		return fmt.Errorf("add in redis %s: %w", key, err)
	}

	return nil
}

func (r *Redis) GetOffers(ctx context.Context, key string) ([]string, error) {
	offers, err := r.getAll(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("get all in redis %s: %w", key, err)
	}

	return offers, nil
}

func (r *Redis) GetValue(ctx context.Context, key string) (string, bool) {
	v, err := r.redis.Get(ctx, key).Result()
	if err != nil || v == "" {
		return "", false
	}

	return v, true
}

func (r *Redis) SetValue(ctx context.Context, key, value string, ttl time.Duration) error {
	_, err := r.redis.Set(ctx, key, value, ttl).Result()
	if err != nil {
		return err
	}

	return nil
}

func (r *Redis) GetValues(ctx context.Context, keys []string) map[string]string {
	values, err := r.redis.MGet(ctx, keys...).Result()
	if err != nil || len(values) == 0 {
		return nil
	}

	result := make(map[string]string, len(values))

	for _, v := range values {
		s, ok := v.(string)
		if !ok {
			continue
		}

		k, v, _ := strings.Cut(s, ":")
		result[k] = v
	}

	return result
}

func (r *Redis) SetValues(ctx context.Context, keyVals []string, ttl time.Duration) error {
	if len(keyVals) == 0 {
		return nil
	}

	pipe := r.redis.TxPipeline()
	if ttl <= r.redis.Expiration {
		ttl = r.redis.Expiration
	}
	for _, kv := range keyVals {
		k, _, _ := strings.Cut(kv, ":")
		pipe.Set(ctx, k, kv, ttl)
	}

	_, err := pipe.Exec(ctx)

	return err
}

func (r *Redis) add(ctx context.Context, key string, value []byte, ttl time.Time) error {
	id := uuid.NewString()
	pipe := r.redis.TxPipeline()
	pipe.HSet(ctx, key, id, value)
	pipe.HExpireAt(ctx, key, ttl, id)
	_, err := pipe.Exec(ctx)

	return err
}

func (r *Redis) getAll(ctx context.Context, key string) ([]string, error) {
	m, err := r.redis.HGetAll(ctx, key).Result()
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}

	return out, nil
}
