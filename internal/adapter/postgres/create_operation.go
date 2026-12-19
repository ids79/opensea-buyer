package postgres

import (
	"context"
	"fmt"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/transaction"
)

func (p *Postgres) CreateOperation(ctx context.Context, operation domain.PostgresOperation) error {
	ctx, span := tracer.Start(ctx, "postgres CreateOperation")
	defer span.End()

	const sql = `INSERT INTO operations (id, slug, nft, hash, address, price_l, price_o, builder_tip, gas_total, profit)
                    VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`

	args := []any{
		operation.ID,
		operation.Slug,
		operation.NFT,
		operation.Hash,
		operation.Address,
		operation.Price_l,
		operation.Price_o,
		operation.BuilderTip,
		operation.GasTotal,
		operation.Profit,
	}

	txOrPool := transaction.TryExtractTX(ctx)

	_, err := txOrPool.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("txOrPool.Exec: %w", err)
	}

	return nil
}
