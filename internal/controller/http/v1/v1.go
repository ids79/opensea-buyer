package v1

import (
	"fmt"
	"net/url"
	"opensea-buyer/internal/usecase"
	"strconv"
)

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

// queryInt возвращает целочисленный query-параметр или 0, если параметр не передан.
func queryInt(query url.Values, key string) (int, error) {
	value := query.Get(key)
	if value == "" {
		return 0, nil
	}

	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("param %s: %w", key, err)
	}

	return n, nil
}
