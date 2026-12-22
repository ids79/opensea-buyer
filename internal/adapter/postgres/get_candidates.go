package postgres

import (
	"context"
	"fmt"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/otel/tracer"
	"opensea-buyer/pkg/transaction"
)

func DestCand(d *domain.PostgresCandidate) []any {
	return []any{
		&d.ID,
		&d.CreatedAt,
		&d.Slug,
		&d.NFT,
		&d.Hash_l,
		&d.Hash_o,
		&d.Price_l,
		&d.Price_o,
		&d.Profit,
	}
}

func (p *Postgres) GetCandidates(ctx context.Context,
	input dto.GetCandidatesInput,
) ([]domain.PostgresCandidate, error) {
	ctx, span := tracer.Start(ctx, "adapter postgres GetCandidates")
	defer span.End()

	sql := `SELECT id, created_at, slug, nft, hash_l, hash_o, price_l, price_o, profit
              FROM candidates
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

	candidates := make([]domain.PostgresCandidate, 0, input.Limit)

	for rows.Next() {
		var candidate domain.PostgresCandidate

		err = rows.Scan(DestCand(&candidate)...)
		if err != nil {
			return nil, fmt.Errorf("rows.Scan: %w", err)
		}

		candidates = append(candidates, candidate)
	}

	return candidates, nil
}
