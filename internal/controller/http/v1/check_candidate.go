package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/render"
)

func (h *Handlers) CheckCandidate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var candidate domain.CandanateEVM

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&candidate)
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "request parse error")

		return
	}

	err = ensureSingleJSONValue(decoder)
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "unnecessary request fields")

		return
	}

	data := strings.Split(candidate.NFTID, "/")
	if len(data) != 3 {
		render.ErrorJSON(ctx, w,
			fmt.Errorf("invalid nft_id %q", candidate.NFTID),
			http.StatusBadRequest,
			"invalid request data",
		)

		return
	}

	candidate.Chain = data[0]
	candidate.Contract = data[1]
	candidate.Identifier = data[2]

	err = validateCandidate(candidate)
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "request validation error")

		return
	}

	err = h.buyer.BuyForCandidate(ctx, &candidate, false)
	if err != nil {
		status := http.StatusInternalServerError
		render.ErrorJSON(ctx, w, err, status, "BuyForCandidate")

		return
	}

	render.JSON(w, map[string]string{"status": "ok"}, http.StatusOK)
}

func ensureSingleJSONValue(decoder *json.Decoder) error {
	var extra any

	err := decoder.Decode(&extra)
	if err == nil {
		return errors.New("request must contain a single JSON value")
	} else if !errors.Is(err, io.EOF) {
		return err
	}

	return nil
}

func validateCandidate(c domain.CandanateEVM) error {
	fields := []struct{ name, value string }{
		{"nft_id", c.NFTID},
		{"slug", c.Slug},
		{"contract", c.Contract},
		{"identifier", c.Identifier},
		{"value_listing", c.ValueListing},
		{"value_offer", c.ValueOffer},
		{"order_hash_listing", c.OrderHashListing},
		{"order_hash_offer", c.OrderHashOffer},
		{"maker_address", c.MakerAddress},
		{"chain", c.Chain},
	}
	for _, field := range fields {
		name, value := field.name, field.value
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("field %s is required", name)
		}
	}

	return nil
}
