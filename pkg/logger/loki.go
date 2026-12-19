package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LokiWriter struct {
	url           string
	labels        map[string]string
	client        *http.Client
	batch         []lokiEntry
	batchMu       sync.Mutex
	batchSize     int
	flushInterval time.Duration
	done          chan struct{}
	wg            sync.WaitGroup
	sendWg        sync.WaitGroup
}

type lokiEntry struct {
	ts  time.Time
	msg string
}

type lokiPushRequest struct {
	Streams []lokiStream `json:"streams"`
}

type lokiStream struct {
	Stream map[string]string `json:"stream"`
	Values [][]string        `json:"values"`
}

func NewLokiWriter(url, labelsRaw string, opts ...LokiOption) *LokiWriter {
	w := &LokiWriter{
		url:           url,
		labels:        parseLabels(labelsRaw),
		client:        &http.Client{Timeout: 5 * time.Second},
		batch:         make([]lokiEntry, 0, 100),
		batchSize:     100,
		flushInterval: time.Second,
		done:          make(chan struct{}),
	}

	for _, opt := range opts {
		opt(w)
	}

	w.wg.Add(1)
	go w.flushLoop()

	return w
}

type LokiOption func(*LokiWriter)

func WithBatchSize(n int) LokiOption {
	return func(w *LokiWriter) { w.batchSize = n }
}

func WithFlushInterval(d time.Duration) LokiOption {
	return func(w *LokiWriter) { w.flushInterval = d }
}

func WithHTTPTimeout(d time.Duration) LokiOption {
	return func(w *LokiWriter) { w.client.Timeout = d }
}

func (w *LokiWriter) Write(p []byte) (n int, err error) {
	w.batchMu.Lock()
	defer w.batchMu.Unlock()

	w.batch = append(w.batch, lokiEntry{
		ts:  time.Now(),
		msg: string(p),
	})

	if len(w.batch) >= w.batchSize {
		w.flushLocked()
	}

	return len(p), nil
}

func (w *LokiWriter) flushLoop() {
	defer w.wg.Done()

	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			w.Flush()
		case <-w.done:
			w.Flush()

			return
		}
	}
}

func (w *LokiWriter) Flush() {
	w.batchMu.Lock()
	defer w.batchMu.Unlock()

	w.flushLocked()
}

func (w *LokiWriter) flushLocked() {
	if len(w.batch) == 0 {
		return
	}

	entries := make([]lokiEntry, len(w.batch))
	copy(entries, w.batch)
	w.batch = w.batch[:0]

	w.sendWg.Add(1)
	go w.send(entries)
}

func (w *LokiWriter) send(entries []lokiEntry) {
	defer w.sendWg.Done()

	values := make([][]string, len(entries))
	for i, e := range entries {
		values[i] = []string{
			strconv.FormatInt(e.ts.UnixNano(), 10),
			e.msg,
		}
	}

	req := lokiPushRequest{
		Streams: []lokiStream{
			{
				Stream: w.labels,
				Values: values,
			},
		},
	}

	body, err := json.Marshal(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "loki: failed to marshal request: %v\n", err)

		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), w.client.Timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		fmt.Fprintf(os.Stderr, "loki: failed to create request: %v\n", err)

		return
	}

	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := w.client.Do(httpReq)
	if err != nil {
		fmt.Fprintf(os.Stderr, "loki: failed to send request: %v\n", err)

		return
	}
	defer resp.Body.Close()

	if resp.StatusCode/100 != 2 {
		body, _ := io.ReadAll(resp.Body)
		fmt.Fprintf(os.Stderr, "loki: unexpected status %d: %s\n", resp.StatusCode, string(body))
	}
}

func parseLabels(raw string) map[string]string {
	labels := make(map[string]string)
	if raw == "" {
		return labels
	}

	pairs := strings.SplitSeq(raw, ",")
	for pair := range pairs {
		kv := strings.SplitN(pair, "=", 2)
		if len(kv) == 2 {
			labels[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}

	return labels
}

func (w *LokiWriter) Close() error {
	close(w.done)
	w.wg.Wait()
	w.sendWg.Wait()

	return nil
}

func (w *LokiWriter) String() string {
	return fmt.Sprintf("LokiWriter{url=%s}", w.url)
}
