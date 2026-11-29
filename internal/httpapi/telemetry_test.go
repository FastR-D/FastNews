package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/FastR-D/FastNews/internal/config"
	"github.com/FastR-D/FastNews/internal/identity"
)

func TestTelemetryActivityValidation(t *testing.T) {
	h := fixture(t)
	h.login(t, "telemetry@example.com")
	for _, tc := range []struct {
		name, method, body string
		auth, csrf         bool
		status             int
	}{
		{"anonymous", "POST", `{"metric_type":"active_seconds","value":1}`, false, false, 401},
		{"csrf", "POST", `{"metric_type":"active_seconds","value":1}`, true, false, 403},
		{"method", "GET", ``, true, true, 405},
		{"min seconds", "POST", `{"metric_type":"active_seconds","value":1}`, true, true, 202},
		{"max seconds", "POST", `{"metric_type":"active_seconds","value":300}`, true, true, 202},
		{"min articles", "POST", `{"metric_type":"articles_read","value":1}`, true, true, 202},
		{"max articles", "POST", `{"metric_type":"articles_read","value":20}`, true, true, 202},
		{"too many seconds", "POST", `{"metric_type":"active_seconds","value":301}`, true, true, 400},
		{"too many articles", "POST", `{"metric_type":"articles_read","value":21}`, true, true, 400},
		{"zero", "POST", `{"metric_type":"active_seconds","value":0}`, true, true, 400},
		{"negative", "POST", `{"metric_type":"articles_read","value":-1}`, true, true, 400},
		{"fraction", "POST", `{"metric_type":"active_seconds","value":1.5}`, true, true, 400},
		{"overflow", "POST", `{"metric_type":"active_seconds","value":999999999999999999999}`, true, true, 400},
		{"string", "POST", `{"metric_type":"active_seconds","value":"1"}`, true, true, 400},
		{"null", "POST", `{"metric_type":"active_seconds","value":null}`, true, true, 400},
		{"missing", "POST", `{"metric_type":"active_seconds"}`, true, true, 400},
		{"forbidden metric", "POST", `{"metric_type":"ai_runs","value":1}`, true, true, 400},
		{"subject spoof", "POST", `{"metric_type":"articles_read","value":1,"subject":"victim"}`, true, true, 400},
		{"module spoof", "POST", `{"metric_type":"articles_read","value":1,"module":"other"}`, true, true, 400},
		{"trailing JSON", "POST", `{"metric_type":"articles_read","value":1}{}`, true, true, 400},
		{"invalid JSON", "POST", `{`, true, true, 400},
		{"oversized", "POST", `{"metric_type":"` + strings.Repeat("a", 1024) + `","value":1}`, true, true, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/telemetry/activity", strings.NewReader(tc.body))
			if tc.auth {
				req.AddCookie(h.cookie)
			}
			if tc.csrf {
				req.Header.Set("X-CSRF-Token", h.csrf)
			}
			w := httptest.NewRecorder()
			h.app.Handler().ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
	req := httptest.NewRequest("POST", "/api/telemetry/activity", strings.NewReader(`{"metric_type":"articles_read","value":1}`))
	req.AddCookie(h.cookie)
	req.Header.Set("X-CSRF-Token", h.csrf)
	req.Header.Set("Origin", "https://other.example")
	w := httptest.NewRecorder()
	h.app.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("cross-origin activity accepted")
	}
}

func TestTelemetrySuccessfulEventsAndIdentity(t *testing.T) {
	h := fixture(t)
	h.login(t, "events@example.com")
	received := make(chan []identity.ActivityEvent, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Events []identity.ActivityEvent `json:"events"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		received <- body.Events
		io.WriteString(w, `{"accepted":1}`)
	}))
	defer upstream.Close()
	cfg := config.Config{CASIssuer: upstream.URL, CASClientID: "news", CASSecret: "secret"}
	session, err := h.app.Store.Session(h.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.app.Store.DB.Exec(`INSERT INTO cas_links VALUES(?,?,?,?,?,?,?,?)`, cfg.CASIssuer, "link", cfg.CASClientID, session.UserID, "cas-subject", "active", 1, `{}`)
	if err != nil {
		t.Fatal(err)
	}
	h.app.telemetry = identity.NewTelemetry(cfg, h.app.Store)
	defer h.app.telemetry.Close()
	if err = h.app.Store.Set(session.UserID, "inbox", []map[string]any{{"id": "a", "read": false}, {"id": "b", "read": true}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		body         any
		status       int
	}{
		{"POST", "/api/telemetry/activity", map[string]any{"metric_type": "active_seconds", "value": 10}, 202},
		{"PUT", "/api/content/inbox", map[string]any{"readIds": []string{"a", "a", "b", "missing"}}, 200},
		{"PUT", "/api/content/inbox", map[string]any{"readIds": []string{"a"}}, 200},
		{"PUT", "/api/content/settings", map[string]any{"settings": map[string]any{"queries": []string{"security"}}}, 200},
		{"PUT", "/api/content/settings", map[string]any{"settings": map[string]any{"dark": true}}, 200},
		{"POST", "/api/summary-brief", map[string]any{"query": "security"}, 200},
		{"POST", "/api/field-briefing", map[string]any{"query": "security"}, 200},
		{"GET", "/api/trend?scope=ai&days=30", nil, 200},
		{"HEAD", "/api/trend?scope=ai&days=30", nil, 200},
		{"GET", "/api/trend?scope=invalid", nil, 400},
		{"POST", "/api/field-briefing", map[string]any{"query": "", "impression": ""}, 400},
	} {
		status, body, _ := h.request(t, tc.method, tc.path, tc.body, h.csrf, true)
		if status != tc.status {
			t.Fatalf("%s: %d %v", tc.path, status, body)
		}
	}
	h.app.telemetry.Close()
	totals := map[string]int64{}
	for len(received) > 0 {
		for _, event := range <-received {
			if event.Subject != "cas-subject" {
				t.Fatal("local ID leaked", event)
			}
			totals[event.MetricType] += event.Value
		}
	}
	expected := map[string]int64{"active_seconds": 10, "articles_read": 1, "ai_runs": 2, "digests_generated": 3, "bookmarks_saved": 1}
	if len(totals) != len(expected) {
		t.Fatal(totals)
	}
	for metric, value := range expected {
		if totals[metric] != value {
			t.Fatal(metric, totals)
		}
	}
}
