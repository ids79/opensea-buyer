package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

//nolint:lll,gochecknoglobals
var buckets_stream = []float64{0.0002, 0.0004, 0.0006, 0.0008, 0.001, 0.002, 0.003, 0.004, 0.005, 0.006, 0.007, 0.008, 0.009, 0.01, 0.02}

type Stream struct {
	duration *prometheus.HistogramVec
}

func NewStream() *Stream {
	m := &Stream{}

	m.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "stream_duration_seconds",
		Help:    "Duration of request stream in seconds",
		Buckets: buckets_stream,
	}, []string{"operation"})
	prometheus.MustRegister(m.duration)

	return m
}

func (m *Stream) Stream_duration(operation string, startTime time.Time) {
	m.duration.WithLabelValues(operation).Observe(time.Since(startTime).Seconds())
}
