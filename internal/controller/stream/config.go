package stream

import (
	"time"

	"github.com/gorilla/websocket"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/metrics"
)

const DefaultEndpoint = "wss://stream-api.opensea.io/socket/websocket"

type Config struct {
	StreamAPIKey      string `envconfig:"STREAM_API_KEY"   required:"true"`
	MinReconnectDelay time.Duration
	MaxReconnectDelay time.Duration
	HeartbeatInterval time.Duration
	HeartbeatTimeout  time.Duration
	WatchdogInterval  time.Duration
	EventBuffer       int
}

func (c Config) defaults() Config {
	if c.MinReconnectDelay <= 0 {
		c.MinReconnectDelay = 500 * time.Millisecond
	}

	if c.MaxReconnectDelay <= 0 {
		c.MaxReconnectDelay = 30 * time.Second
	}

	if c.HeartbeatInterval <= 0 {
		c.HeartbeatInterval = 10 * time.Second
	}

	if c.HeartbeatTimeout <= 0 {
		c.HeartbeatTimeout = 25 * time.Second
	}

	if c.EventBuffer <= 0 {
		c.EventBuffer = 1000
	}

	return c
}

func New(cfg Config, m *metrics.Opensea) *Client {
	cfg = cfg.defaults()
	c := &Client{
		apiKey:            cfg.StreamAPIKey,
		dialer:            websocket.DefaultDialer,
		listings:          make(chan domain.StreamEvent, cfg.EventBuffer),
		offers:            make(chan domain.StreamEvent, cfg.EventBuffer),
		pending:           make(map[string]time.Time),
		metrics:           m,
		heartbeatInterval: cfg.HeartbeatInterval,
		heartbeatTimeout:  cfg.HeartbeatTimeout,
	}

	return c
}
