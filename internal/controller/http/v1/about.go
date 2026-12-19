package v1

import (
	"net/http"

	"opensea-buyer/pkg/render"
)

func (h *Handlers) About(w http.ResponseWriter, r *http.Request) {
	output := `ids79 Manager of opensea-buyer`

	render.JSON(w, output, http.StatusOK)
}
