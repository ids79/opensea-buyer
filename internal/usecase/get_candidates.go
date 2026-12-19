package usecase

import (
	"context"
	"fmt"

	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/otel/tracer"
)

func (u *Manager) GetCandidates(ctx context.Context, input dto.GetCandidatesInput) (dto.GetCandidatesOutput, error) {
	ctx, span := tracer.Start(ctx, "usecase GetCandidates")
	defer span.End()

	var output dto.GetCandidatesOutput

	err := input.Validate()
	if err != nil {
		return output, fmt.Errorf("input.Validate: %w", err)
	}

	if input.Limit == 0 {
		input.Limit = 10
	}

	candidate, err := u.postgres.GetCandidates(ctx, input)
	if err != nil {
		return output, fmt.Errorf("u.postgres.GetCandidates: %w", err)
	}

	output.Candidates = candidate

	return output, nil
}
