package v1

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"opensea-buyer/internal/domain"
	"opensea-buyer/internal/dto"
	"opensea-buyer/pkg/render"
)

func (h *Handlers) GetCandidates(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	query := r.URL.Query()

	var (
		input dto.GetCandidatesInput
		err   error
	)

	loc, err := time.LoadLocation("Local")
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "parce zone")

		return
	}

	date := query.Get("date")

	input.Date, err = time.ParseInLocation("2006-01-02", date, loc)
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "parce date")

		return
	}

	input.Sort = query.Get("sort")

	input.Offset, err = queryInt(query, "offset")
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "query parse error")

		return
	}

	input.Limit, err = queryInt(query, "limit")
	if err != nil {
		render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "query parse error")

		return
	}

	output, err := h.manager.GetCandidates(ctx, input)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrNotFound):
			render.ErrorJSON(ctx, w, err, http.StatusNotFound, "request failed")

		default:
			render.ErrorJSON(ctx, w, err, http.StatusBadRequest, "request failed")
		}

		return
	}

	render.JSON(w, output.Candidates, http.StatusOK)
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
