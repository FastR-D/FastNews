package identity

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/FastR-D/FastNews/internal/config"
)

func TestTelemetryBatchAndSchema(t *testing.T) {
	batches := make(chan []ActivityEvent, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, secret, ok := r.BasicAuth()
		id, _ = url.QueryUnescape(id)
		secret, _ = url.QueryUnescape(secret)
		if !ok || id != "news" || secret != "secret+%: space" {
			t.Error("incorrect Basic Auth")
		}
		if r.Method != "POST" || r.URL.Path != "/prefix/api/v1/telemetry/events" || r.Header.Get("Content-Type") != "application/json" {
			t.Error("incorrect request", r.Method, r.URL.Path, r.Header)
		}
		var body struct {
			Events []ActivityEvent `json:"events"`
		}
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			t.Error(err)
		}
		batches <- body.Events
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	reporter := newTelemetry(config.Config{CASIssuer: upstream.URL + "/prefix/", CASClientID: "news", CASSecret: "secret+%: space"}, func(_ context.Context, hash string) (string, error) {
		if hash != "session-hash" {
			t.Error("unexpected identity", hash)
		}
		return "cas-subject", nil
	}, time.Hour)
	defer reporter.Close()
	if reporter.client.Timeout != 4*time.Second {
		t.Fatal("incorrect timeout")
	}
	for range 19 {
		reporter.Record("session-hash", "articles_read", 1)
	}
	select {
	case <-batches:
		t.Fatal("flushed below threshold")
	case <-time.After(20 * time.Millisecond):
	}
	reporter.Record("session-hash", "active_seconds", 10)
	var events []ActivityEvent
	select {
	case events = <-batches:
	case <-time.After(time.Second):
		t.Fatal("threshold did not flush")
	}
	if len(events) != 20 {
		t.Fatal("batch size", len(events))
	}
	keys := map[string]bool{}
	for _, event := range events {
		if event.Subject != "cas-subject" || event.Module != "reader" || event.IdempotencyKey == "" || keys[event.IdempotencyKey] || event.OccurredAt.IsZero() || time.Since(event.OccurredAt) > time.Minute {
			t.Fatalf("bad event: %+v", event)
		}
		keys[event.IdempotencyKey] = true
	}
	if events[0].MetricType != "articles_read" || events[0].Unit != "count" || events[0].Value != 1 || events[19].MetricType != "active_seconds" || events[19].Unit != "seconds" || events[19].Value != 10 {
		t.Fatal(events)
	}
}

func TestTelemetryTimerAndClose(t *testing.T) {
	received := make(chan []ActivityEvent, 4)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []ActivityEvent `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		received <- body.Events
	}))
	defer upstream.Close()
	reporter := newTelemetry(config.Config{CASIssuer: upstream.URL, CASClientID: "news", CASSecret: "secret+%: space"}, func(_ context.Context, hash string) (string, error) {
		if hash == "unlinked" {
			return "", errors.New("no link")
		}
		return "subject", nil
	}, 20*time.Millisecond)
	defer reporter.Close()
	reporter.Record("linked", "ai_runs", 1)
	reporter.Record("unlinked", "ai_runs", 1)
	select {
	case events := <-received:
		if len(events) != 1 || events[0].Module != "ai_assistant" {
			t.Fatal(events)
		}
	case <-time.After(time.Second):
		t.Fatal("timer did not flush")
	}
	reporter.Record("linked", "digests_generated", 1)
	reporter.Record("linked", "bookmarks_saved", 1)
	reporter.Close()
	totals := map[string]int64{}
	for len(received) > 0 {
		for _, event := range <-received {
			totals[event.Module] += event.Value
		}
	}
	if totals["digest"] != 1 || totals["bookmarks"] != 1 {
		t.Fatal(totals)
	}
}

func TestTelemetryDoesNotBlockOnSlowUpstreamOrFullQueue(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		once.Do(func() { close(started) })
		<-release
		w.WriteHeader(503)
	}))
	defer upstream.Close()
	reporter := newTelemetry(config.Config{CASIssuer: upstream.URL, CASClientID: "news", CASSecret: "secret+%: space"}, func(context.Context, string) (string, error) { return "subject", nil }, time.Hour)
	defer reporter.Close()
	defer close(release)
	for range 20 {
		reporter.Record("hash", "articles_read", 1)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("no request")
	}
	done := make(chan struct{})
	go func() {
		for range 10000 {
			reporter.Record("hash", "articles_read", 1)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Record blocked")
	}
	if len(reporter.queue) != cap(reporter.queue) {
		t.Fatal("queue was not bounded")
	}
}

func TestTelemetryUnconfigured(t *testing.T) {
	for _, c := range []config.Config{{}, {CASIssuer: "https://example.com", CASClientID: "news"}, {CASClientID: "news", CASSecret: "secret+%: space"}, {CASIssuer: "https://example.com", CASSecret: "secret+%: space"}} {
		reporter := NewTelemetry(c, nil)
		if reporter != nil {
			t.Fatal("started with missing configuration")
		}
		reporter.Record("hash", "articles_read", 1)
		reporter.Close()
	}
}
