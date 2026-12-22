package http

import (
	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	ver1 "opensea-buyer/internal/controller/http/v1"
	"opensea-buyer/internal/usecase"
	"opensea-buyer/pkg/logger"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/otel"
)

func ProfileRouter(r *chi.Mux, usecases *usecase.Usecases, m *metrics.HTTPServer) {
	v1 := ver1.New(usecases.Manager, usecases.Buyer)

	r.Handle("/metrics", promhttp.Handler())

	r.Route("/ids79/opensea-buyer/api", func(r chi.Router) {
		r.Use(otel.Middleware)
		r.Use(logger.Middleware)
		r.Use(metrics.NewMiddleware(m))

		r.Route("/v1", func(r chi.Router) {
			r.Get("/about", v1.About)
			r.Get("/candidates", v1.GetCandidates)
			r.Get("/operations", v1.GetOperations)
			r.Post("/check_candidate", v1.CheckCandidate)
		})
	})
}
