package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type Buyer struct {
	duration *prometheus.HistogramVec
}

func NewBuyer() *Buyer {
	m := &Buyer{}

	m.duration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "buy_duration_seconds",
		Help:    "Duration of buy nft in seconds",
		Buckets: buckets,
	}, []string{"operation"})
	prometheus.MustRegister(m.duration)

	return m
}

func (m *Buyer) Duration(operation string, startTime time.Time) {
	m.duration.WithLabelValues(operation).Observe(time.Since(startTime).Seconds())
}
