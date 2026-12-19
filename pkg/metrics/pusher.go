package metrics

import (
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/push"
	"github.com/rs/zerolog/log"
)

type PusherConfig struct {
	URL      string        `envconfig:"PROMETHEUS_PUSH_URL"`
	Job      string        `default:"buyer"                 envconfig:"PROMETHEUS_PUSH_JOB"`
	Interval time.Duration `default:"5s"                    envconfig:"PROMETHEUS_PUSH_INTERVAL"`
}

type Pusher struct {
	pusher *push.Pusher
	done   chan struct{}
	wg     sync.WaitGroup
}

func NewPusher(c PusherConfig) *Pusher {
	if c.URL == "" {
		log.Info().Msg("metrics: Pushgateway is disabled")

		return nil
	}

	p := &Pusher{
		pusher: push.New(c.URL, c.Job).Gatherer(prometheus.DefaultGatherer),
		done:   make(chan struct{}),
	}

	p.wg.Add(1)
	go p.pushLoop(c.Interval)

	log.Info().Str("url", c.URL).Str("job", c.Job).Dur("interval", c.Interval).Msg("metrics: Pushgateway started")

	return p
}

func (p *Pusher) pushLoop(interval time.Duration) {
	defer p.wg.Done()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			err := p.pusher.Push()
			if err != nil {
				log.Error().Err(err).Msg("metrics: failed to push to Pushgateway")
			}

		case <-p.done:
			err := p.pusher.Push()
			if err != nil {
				log.Error().Err(err).Msg("metrics: failed to do final push to Pushgateway")
			}

			return
		}
	}
}

func (p *Pusher) Close() {
	if p == nil {
		return
	}

	close(p.done)
	p.wg.Wait()

	log.Info().Msg("metrics: Pushgateway stopped")
}
