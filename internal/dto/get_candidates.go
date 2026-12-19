package dto

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"opensea-buyer/internal/domain"
)

type GetCandidatesOutput struct {
	Candidates []domain.PostgresCandidate `json:"candidates"`
}

type GetCandidatesInput struct {
	Date   time.Time
	Sort   string `validate:"oneofci=id date"`
	Offset int    `validate:"min=0"`
	Limit  int    `validate:"min=0,max=100"`
}

var validate = validator.New(validator.WithRequiredStructEnabled()) //nolint:gochecknoglobals

func (i GetCandidatesInput) Validate() error {
	err := validate.Struct(i)
	if err != nil {
		return fmt.Errorf("validate.Struct: %w", err)
	}

	return nil
}
