package domain

import "errors"

type Errs []struct {
	Name string
	Err  error
}

var ErrNotFound = errors.New("not found")

var ErrBestOfferEmpty error = errors.New("best offer is empty")

var ErrNoProfitableOffer = errors.New("no profitable offer")
