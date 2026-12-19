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
	}, []string{})
	prometheus.MustRegister(m.duration)

	return m
}

func (m *Buyer) Duration(startTime time.Time) {
	m.duration.WithLabelValues().Observe(time.Since(startTime).Seconds())
}
