package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/FastR-D/FastNews/internal/config"
	"github.com/FastR-D/FastNews/internal/store"
	"github.com/google/uuid"
)

const telemetryBatchSize = 20

// ActivityEvent is the FastCAS ingestion schema. No article contents or session
// credentials are sent to FastCAS.
type ActivityEvent struct {
	IdempotencyKey string    `json:"idempotency_key"`
	Subject        string    `json:"subject"`
	Module         string    `json:"module"`
	MetricType     string    `json:"metric_type"`
	Value          int64     `json:"value"`
	Unit           string    `json:"unit"`
	OccurredAt     time.Time `json:"occurred_at"`
}
type pendingActivity struct {
	sessionHash string
	event       ActivityEvent
}

// Telemetry is a bounded, best-effort reporter. Overflow and failed batches are
// dropped; telemetry must never apply backpressure to application requests.
type Telemetry struct {
	config  config.Config
	client  *http.Client
	resolve func(context.Context, string) (string, error)
	queue   chan pendingActivity
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once
}

func NewTelemetry(c config.Config, s *store.Store) *Telemetry {
	return newTelemetry(c, func(ctx context.Context, hash string) (string, error) {
		var subject string
		err := s.DB.QueryRowContext(ctx, `SELECT l.subject FROM sessions s JOIN users u ON u.id=s.user_id JOIN cas_links l ON l.user_id=s.user_id WHERE s.hash=? AND s.expires>? AND u.status='active' AND l.issuer=? AND l.client_id=? AND l.state='active'`, hash, store.Now(), c.CASIssuer, c.CASClientID).Scan(&subject)
		return subject, err
	}, 10*time.Second)
}

func newTelemetry(c config.Config, resolve func(context.Context, string) (string, error), interval time.Duration) *Telemetry {
	if c.CASIssuer == "" || c.CASClientID == "" || c.CASSecret == "" {
		return nil
	}
	t := &Telemetry{config: c, resolve: resolve, client: &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, queue: make(chan pendingActivity, 256), stop: make(chan struct{}), done: make(chan struct{})}
	go t.run(interval)
	return t
}

// Record accepts only a session hash and known metrics. Identity lookup and HTTP
// work happen exclusively in the worker. A nil reporter is a silent no-op.
func (t *Telemetry) Record(sessionHash, metric string, value int64) {
	if t == nil || sessionHash == "" || value <= 0 {
		return
	}
	module, unit := "", "count"
	switch metric {
	case "active_seconds":
		module, unit = "reader", "seconds"
	case "articles_read":
		module = "reader"
	case "ai_runs":
		module = "ai_assistant"
	case "digests_generated":
		module = "digest"
	case "bookmarks_saved":
		module = "bookmarks"
	default:
		return
	}
	select {
	case <-t.stop:
		return
	default:
	}
	event := pendingActivity{sessionHash: sessionHash, event: ActivityEvent{Module: module, MetricType: metric, Value: value, Unit: unit, OccurredAt: time.Now().UTC()}}
	select {
	case t.queue <- event:
	default:
	}
}

// Close stops the worker and gives the remaining in-memory batch up to four
// seconds to flush. It is safe to call repeatedly, after requests have drained.
func (t *Telemetry) Close() {
	if t == nil {
		return
	}
	t.once.Do(func() { close(t.stop) })
	<-t.done
}
func (t *Telemetry) run(interval time.Duration) {
	defer close(t.done)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	batch := make([]pendingActivity, 0, telemetryBatchSize)
	for {
		select {
		case event := <-t.queue:
			batch = append(batch, event)
			if len(batch) >= telemetryBatchSize {
				t.flush(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			t.flush(batch)
			batch = batch[:0]
		case <-t.stop:
			// Drain the bounded queue; flush splits it into valid API batches.
			for {
				select {
				case event := <-t.queue:
					batch = append(batch, event)
				default:
					t.flush(batch)
					return
				}
			}
		}
	}
}
func (t *Telemetry) flush(batch []pendingActivity) {
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	events := make([]ActivityEvent, 0, len(batch))
	subjects := map[string]string{}
	for _, pending := range batch {
		subject, ok := subjects[pending.sessionHash]
		if !ok {
			subject, _ = t.resolve(ctx, pending.sessionHash)
			subjects[pending.sessionHash] = subject
		}
		if subject == "" {
			continue
		}
		event := pending.event
		event.Subject, event.IdempotencyKey = subject, uuid.NewString()
		events = append(events, event)
	}
	for len(events) > 0 {
		size := min(len(events), 200)
		body, err := json.Marshal(struct {
			Events []ActivityEvent `json:"events"`
		}{events[:size]})
		if err != nil {
			return
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(t.config.CASIssuer, "/")+"/api/v1/telemetry/events", bytes.NewReader(body))
		if err != nil {
			return
		}
		req.SetBasicAuth(url.QueryEscape(t.config.CASClientID), url.QueryEscape(t.config.CASSecret))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-FastCAS-Activity-Aggregation", "daily")
		resp, err := t.client.Do(req)
		if err != nil {
			return
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return
		}
		events = events[size:]
	}
}
