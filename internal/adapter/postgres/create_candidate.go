package postgres

import (
	"context"
	"fmt"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/transaction"
)

func (p *Postgres) CreateCandidate(ctx context.Context, candidate domain.PostgresCandidate) error {
	ctx, span := tracer.Start(ctx, "postgres CreateCandidate")
	defer span.End()

	const sql = `INSERT INTO candidates (id, slug, nft, hash_l, hash_o, price_l, price_o, profit)
                    VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

	args := []any{
		candidate.ID,
		candidate.Slug,
		candidate.NFT,
		candidate.Hash_l,
		candidate.Hash_o,
		candidate.Price_l,
		candidate.Price_o,
		candidate.Profit,
	}

	txOrPool := transaction.TryExtractTX(ctx)

	_, err := txOrPool.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("txOrPool.Exec: %w", err)
	}

	return nil
}
