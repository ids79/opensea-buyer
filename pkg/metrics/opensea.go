package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

//nolint:gochecknoglobals
var buckets_stream = []float64{0.001, 0.002, 0.003, 0.004, 0.005, 0.006, 0.007, 0.008, 0.009, 0.01, 0.02, 0.03}

type Opensea struct {
	duration *prometheus.HistogramVec
}

func NewOpensea() *Opensea {
	m := &Opensea{}

	m.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "stream_duration_seconds",
		Help:    "Duration of request stream in seconds",
		Buckets: buckets_stream,
	}, []string{})
	prometheus.MustRegister(m.duration)

	return m
}

func (m *Opensea) Stream_duration(startTime time.Time) {
	m.duration.WithLabelValues().Observe(time.Since(startTime).Seconds())
}
