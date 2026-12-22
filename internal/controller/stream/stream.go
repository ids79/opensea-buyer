package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"

	"opensea-buyer/internal/domain"
	"opensea-buyer/pkg/metrics"
	"opensea-buyer/pkg/waiter"
)

type Client struct {
	apiKey            string
	dialer            *websocket.Dialer
	listings          chan domain.StreamEvent
	offers            chan domain.StreamEvent
	metrics           *metrics.Stream
	pending           map[string]time.Time
	heartbeatInterval time.Duration
	heartbeatTimeout  time.Duration
}

func (c *Client) Listings() <-chan domain.StreamEvent { return c.listings }
func (c *Client) Offers() <-chan domain.StreamEvent   { return c.offers }

func (c *Client) Run(ctx context.Context, events []string, topic string) {
	topic = normalizeTopic(topic)

	for ctx.Err() == nil {
		waiter.Wait(ctx)

		conn, err := c.connect(ctx)
		if err != nil {
			log.Warn().Err(err).Msg("Opensea stream")

			continue
		}

		if ctx.Err() != nil {
			_ = conn.Close()

			return
		}

		c.session(ctx, conn, events, topic)
		_ = conn.Close()

		if ctx.Err() != nil {
			return
		}
	}
}

func (c *Client) Close() {
}

func (c *Client) connect(ctx context.Context) (*websocket.Conn, error) {
	u, err := url.Parse(DefaultEndpoint)
	if err != nil {
		return nil, fmt.Errorf("parse stream endpoint: %w", err)
	}

	q := u.Query()
	q.Set("token", c.apiKey)
	q.Set("vsn", "2.0.0")
	u.RawQuery = q.Encode()

	conn, _, err := c.dialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("stream dial websocket: %w", err)
	}

	log.Warn().Msg("opensea stream re-connected")

	return conn, nil
}

func (c *Client) session(ctx context.Context, conn *websocket.Conn, events []string, topic string) {
	waiter.Wait(ctx)

	err := c.writeJoin(conn, events, topic)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: writeJoin")

		return
	}

	frames := make(chan []byte, cap(c.listings))

	readErr := make(chan error, 1)

	go c.readMessage(ctx, conn, frames, readErr)

	hb := time.NewTicker(c.heartbeatInterval)
	defer hb.Stop()

	clear(c.pending)

	for {
		waiter.Wait(ctx)

		select {
		case <-ctx.Done():
			return
		case err := <-readErr:
			log.Warn().Err(err).Msg("opensea stream: read websocket")

			return
		case b := <-frames:
			c.handleFrame(b)
		case <-hb.C:
			if c.checkPending(time.Now()) {
				return
			}

			c.setPending(conn)
		}
	}
}

func (c *Client) readMessage(ctx context.Context, conn *websocket.Conn, frames chan []byte, readErr chan error) {
	for {
		waiter.Wait(ctx)

		_, b, err := conn.ReadMessage()
		if err != nil {
			readErr <- err

			return
		}

		select {
		case frames <- b:
		case <-ctx.Done():
			return
		default:
			log.Warn().Msg("opensea stream: frame buffer full; frame dropped")
		}
	}
}

func (c *Client) handleFrame(b []byte) {
	now := time.Now()

	ref, topic, event, message, err := unmarshalEvent(b)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: handleFrame: unmarshalEvent")
	}

	if event == "phx_reply" {
		c.delPending(message, topic, ref)
	}

	if event == "phx_error" || event == "phx_close" {
		log.Error().Err(fmt.Errorf("phoenix %s topic=%s", event, topic)).Msg("opensea stream: handleFrame: phx_error")
	}

	switch event {
	case "item_listed":
		c.sendToListings(message)
	case "item_received_bid":
		c.sendToOffers(message)
	case "trait_offer":
		c.sendToOffers(message)
	case "collection_offer":
		c.sendToOffers(message)
	case "item_sold":
		c.sendToOffers(message)
	}

	c.metrics.Stream_duration("handleFrame", now)
}

func (c *Client) setPending(conn *websocket.Conn) {
	ref := fmt.Sprintf("hb-%d", time.Now().UnixNano())
	c.pending[ref] = time.Now()

	err := c.writeHeartbeat(conn, ref)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: setPending")
	}
}

func (c *Client) checkPending(now time.Time) bool {
	for ref, t := range c.pending {
		if now.Sub(t) > c.heartbeatTimeout {
			log.Warn().Err(fmt.Errorf("heartbeat timeout ref=%s", ref)).Msg("opensea stream: checkPendimg")
			delete(c.pending, ref)

			return true
		}
	}

	return false
}

func (c *Client) delPending(message json.RawMessage, topic, ref string) {
	var p struct {
		Status string `json:"status"`
	}

	err := json.Unmarshal(message, &p)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: delPending: decode status")

		return
	}

	if p.Status != "ok" {
		log.Warn().
			Err(fmt.Errorf("phoenix reply topic=%s ref=%s status=%s", topic, ref, p.Status)).
			Msg("opensea stream: delPending")

		return
	}

	delete(c.pending, ref)
}

func (c *Client) sendToListings(f []byte) {
	l, err := domain.ParseEventFrame(f)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: sendToListings: not parse listing")
	}

	select {
	case c.listings <- l:
	default:
		log.Warn().Msg("opensea stream: listing event buffer full; event dropped")
	}
}

func (c *Client) sendToOffers(f []byte) {
	o, err := domain.ParseEventFrame(f)
	if err != nil {
		log.Warn().Err(err).Msg("opensea stream: sendToOffers")
	}

	select {
	case c.offers <- o:
	default:
		log.Warn().Msg("opensea stream: offer buffer full; event dropped")
	}
}

func (c *Client) writeJoin(conn *websocket.Conn, events []string, topic string) error {
	return c.write(conn, []any{
		"1",
		fmt.Sprintf("join-%d", time.Now().UnixNano()),
		topic,
		"phx_join",
		struct {
			EventTypes []string `json:"event_types"`
		}{EventTypes: events},
	})
}

func (c *Client) writeHeartbeat(conn *websocket.Conn, ref string) error {
	return c.write(conn, []any{nil, ref, "phoenix", "heartbeat", struct{}{}})
}

func (c *Client) write(conn *websocket.Conn, v []any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}

	return conn.WriteMessage(websocket.TextMessage, b)
}

func unmarshalEvent(b []byte) (ref, topic, event string, message json.RawMessage, err error) {
	var f []json.RawMessage

	err = json.Unmarshal(b, &f)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("decode frame: %w", err)
	}

	if len(f) != 5 {
		return "", "", "", nil, errors.New("incorrect message length")
	}

	err = json.Unmarshal(f[1], &ref)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("decode ref: %w", err)
	}

	err = json.Unmarshal(f[2], &topic)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("decode topic: %w", err)
	}

	err = json.Unmarshal(f[3], &event)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("decode event: %w", err)
	}

	return ref, topic, event, f[4], nil
}

func normalizeTopic(s string) string {
	if s == "*" {
		return "collection:*"
	}

	if len(s) >= 11 && s[:11] == "collection:" {
		return s
	}

	return "collection:" + s
}
