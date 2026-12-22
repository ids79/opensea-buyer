package postgres

import (
	"context"
	"fmt"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/transaction"
)

func DestOper(d *domain.PostgresOperation) []any {
	return []any{
		&d.ID,
		&d.CreatedAt,
		&d.Slug,
		&d.NFT,
		&d.Hash,
		&d.Address,
		&d.Price_l,
		&d.Price_o,
		&d.BuilderTip,
		&d.GasTotal,
		&d.Profit,
	}
}

func (p *Postgres) GetOperations(ctx context.Context,
	input dto.GetOperationsInput,
) ([]domain.PostgresOperation, error) {
	ctx, span := tracer.Start(ctx, "adapter postgres GetOperations")
	defer span.End()

	sql := `SELECT id, created_at, slug, nft, hash, address, price_l, price_o, builder_tip, gas_total, profit
              FROM operations
              WHERE created_at > $1
			  ORDER BY `

	col := "id"

	if input.Sort == "date" {
		col = "created_at"
	}

	sql = sql + col + `
              OFFSET $2
              LIMIT $3`

	args := []any{
		input.Date,
		input.Offset,
		input.Limit,
	}

	txOrPool := transaction.TryExtractTX(ctx)

	rows, err := txOrPool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("txOrPool.QueryRow: %w", err)
	}

	defer rows.Close()

	operations := make([]domain.PostgresOperation, 0, input.Limit)

	for rows.Next() {
		var operation domain.PostgresOperation

		err = rows.Scan(DestOper(&operation)...)
		if err != nil {
			return nil, fmt.Errorf("rows.Scan: %w", err)
		}

		operations = append(operations, operation)
	}

	return operations, nil
}
