package usecase

import (
	"context"
	"fmt"

	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/otel/tracer"
)

func (u *Manager) GetOperations(ctx context.Context, input dto.GetOperationsInput) (dto.GetOperationsOutput, error) {
	ctx, span := tracer.Start(ctx, "usecase GetOperations")
	defer span.End()

	var output dto.GetOperationsOutput

	err := input.Validate()
	if err != nil {
		return output, fmt.Errorf("input.Validate: %w", err)
	}

	if input.Limit == 0 {
		input.Limit = 10
	}

	candidate, err := u.postgres.GetOperations(ctx, input)
	if err != nil {
		return output, fmt.Errorf("u.postgres.GetOperations: %w", err)
	}

	output.Candidates = candidate

	return output, nil
}
