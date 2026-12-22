package dto

import (
	"fmt"
	"time"

	"opensea-buyer/internal/domain"
)

type GetOperationsOutput struct {
	Candidates []domain.PostgresOperation `json:"operations"`
}

type GetOperationsInput struct {
	Date   time.Time
	Sort   string `validate:"oneofci=id date"`
	Offset int    `validate:"min=0"`
	Limit  int    `validate:"min=0,max=100"`
}

func (i GetOperationsInput) Validate() error {
	err := validate.Struct(i)
	if err != nil {
		return fmt.Errorf("validate.Struct: %w", err)
	}

	return nil
}
