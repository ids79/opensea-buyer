package v1

import "opensea-buyer/internal/usecase"

type Handlers struct {
	manager *usecase.Manager
	buyer   *usecase.Buyer
}

func New(mg *usecase.Manager, buyer *usecase.Buyer) *Handlers {
	return &Handlers{
		manager: mg,
		buyer:   buyer,
	}
}
