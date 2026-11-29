package httpapi

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/FastR-D/FastNews/internal/store"
)

func (s *Server) recordActivity(r *http.Request, metric string, value int64) {
	if token := cookie(r, "fastnews_session"); token != "" && r.Method != http.MethodHead {
		s.telemetry.Record(store.Digest(token), metric, value)
	}
}

// Only these browser-observed metrics are accepted. Subject, module, unit and
// timestamps are controlled by the server, never by the browser.
func (s *Server) telemetryActivity(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodPost {
		return store.Fail(405, "Method not allowed")
	}
	session, err := s.require(r)
	if err != nil {
		return err
	}
	if err = s.csrf(r, session.CSRF); err != nil {
		return err
	}
	var input struct {
		MetricType string `json:"metric_type"`
		Value      int64  `json:"value"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&input); err != nil {
		return store.Fail(400, "请求格式无效")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return store.Fail(400, "请求格式无效")
	}
	limit := int64(0)
	switch input.MetricType {
	case "active_seconds":
		limit = 300
	case "articles_read":
		limit = 20
	}
	if input.Value < 1 || input.Value > limit {
		return store.Fail(400, "活动指标或数值无效")
	}
	s.telemetry.Record(session.Hash, input.MetricType, input.Value)
	reply(w, r, http.StatusAccepted, map[string]bool{"ok": true})
	return nil
}
