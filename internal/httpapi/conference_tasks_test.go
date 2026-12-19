package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"github.com/FastR-D/FastNews/internal/catalog"
	"github.com/FastR-D/FastNews/internal/jobs"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type conferenceTransport struct{ base http.RoundTripper }

func (t conferenceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "conf.researchr.org" {
		body := `<div class="page-header"><a href="/home/ase-2025">ASE 2025</a><h1>Research Papers</h1></div><div id="event-overview"><table><tr><td><a data-event-modal="paper">A verified research paper</a></td></tr></table></div>`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	return t.base.RoundTrip(r)
}
func TestConferenceQueueAuthorizationValidationAndWorker(t *testing.T) {
	h := collectionAdmin(t)
	input := map[string]any{"conference": "ase", "year": 2025, "provider": "researchr", "mode": "collect", "abstractLimit": 30}
	if status, _, _ := h.request(t, "POST", "/api/admin/collection/conference", input, "", true); status != 403 {
		t.Fatal(status)
	}
	for _, invalid := range []map[string]any{{"conference": "ase", "year": 2026, "provider": "researchr", "mode": "collect"}, {"conference": "ase", "year": 2025, "provider": "html", "mode": "collect"}, {"conference": "ase", "year": 2025, "provider": "researchr", "mode": "invalid"}} {
		if status, _, _ := h.request(t, "POST", "/api/admin/collection/conference", invalid, h.csrf, true); status != 400 {
			t.Fatal(status, invalid)
		}
	}
	original := http.DefaultTransport
	http.DefaultTransport = conferenceTransport{original}
	defer func() { http.DefaultTransport = original }()
	for _, mode := range []string{"collect", "index"} {
		input["mode"] = mode
		status, result, _ := h.request(t, "POST", "/api/admin/collection/conference", input, h.csrf, true)
		if status != 202 {
			t.Fatal(status, result)
		}
		run := awaitCollection(t, h)
		if run["status"] != "completed" {
			t.Fatal(run)
		}
	}
	report, err := h.app.Catalog.ReadReport("top-conf/data/report/ASE_2025_Report.json")
	if err != nil || len(report.Content) != 1 || len(report.Content[0].Children) != 2 {
		t.Fatal(report, err)
	}
	rows, err := h.app.Catalog.ConferenceRows("ase", 2025)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
}
func TestConferenceQueuePersistsParametersWhileBusy(t *testing.T) {
	h := collectionAdmin(t)
	m := h.app.collection
	m.cancel = func() {}
	defer func() { m.cancel = nil }()
	input := map[string]any{"conference": "icml", "year": 2025, "provider": "pmlr", "mode": "full", "abstractLimit": 100}
	for range 2 {
		if status, _, _ := h.request(t, "POST", "/api/admin/collection/conference", input, h.csrf, true); status != 202 {
			t.Fatal(status)
		}
	}
	restored, err := newCollectionManager(filepath.Dir(m.file))
	if err != nil || len(restored.queue) != 1 {
		t.Fatal(err, restored)
	}
	paper := restored.queue[0].Paper
	if paper == nil || paper.Year != 2025 || paper.Mode != "full" || paper.AbstractLimit != 100 {
		t.Fatal(paper)
	}
}
func TestCalendarDailyClockSurvivesRunHistoryRotation(t *testing.T) {
	h := collectionAdmin(t)
	now := time.Now().UTC().Truncate(time.Second)
	file := filepath.Join(filepath.Dir(h.app.collection.file), "calendar-schedule.json")
	if err := saveCollectionJSON(file, now); err != nil {
		t.Fatal(err)
	}
	s := h.app.calendarScheduleLocked()
	if !s["nextRunAt"].(time.Time).Equal(now.Add(24 * time.Hour)) {
		t.Fatal(s)
	}
	h.app.collectCalendarIfDue(now.Add(23 * time.Hour))
	if len(h.app.collection.runs) != 0 {
		t.Fatal("daily job started too soon")
	}
	if err := saveCollectionJSON(file, "invalid"); err != nil {
		t.Fatal(err)
	}
	if h.app.calendarScheduleLocked()["enabled"] != false {
		t.Fatal("corrupt clock enabled")
	}
}
func TestCalendarBoundedSearchAndUnknownDates(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(time.Hour)
	data := catalog.ConferenceCalendar{}
	for i := 0; i < 30; i++ {
		data.Editions = append(data.Editions, catalog.ConferenceEdition{ID: string(rune('a' + i)), Title: "ASE", Category: "SE", Rank: "A", Year: now.Year() + 1, Events: []catalog.ConferenceDate{{At: &future}}})
	}
	data.Editions = append(data.Editions, catalog.ConferenceEdition{ID: "unknown", Title: "TBD", Year: now.Year() + 1})
	result := filterCalendar(data, url.Values{"page": {"2"}, "q": {"ase"}, "category": {"SE"}, "view": {"upcoming"}}, now)
	if result["total"] != 30 || result["page"] != 2 || len(result["editions"].([]catalog.ConferenceEdition)) != 12 {
		t.Fatal(result)
	}
	if len(filterCalendar(data, url.Values{"q": {"TBD"}, "view": {"upcoming"}}, now)["editions"].([]catalog.ConferenceEdition)) != 0 {
		t.Fatal("unknown deadline treated as known future date")
	}
}

type calendarTestTransport struct {
	base    http.RoundTripper
	archive []byte
}

func (t calendarTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.URL.Host == "api.github.com" {
		body = []byte(`{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)
	} else if r.URL.Host == "codeload.github.com" {
		body = t.archive
	} else {
		return t.base.RoundTrip(r)
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
}
func TestCalendarFirstRunThenDailyAndPreserveSnapshotOnFailure(t *testing.T) {
	h := collectionAdmin(t)
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	entry, _ := archive.Create("repo/conference/SE/test.yml")
	entry.Write([]byte(`- title: TEST
  sub: SE
  confs:
    - id: test27
      year: 2027
      timezone: AoE
      timeline:
        - deadline: TBD
`))
	archive.Close()
	original := http.DefaultTransport
	http.DefaultTransport = calendarTestTransport{original, buffer.Bytes()}
	defer func() { http.DefaultTransport = original }()
	h.app.collectCalendarIfDue(time.Now().UTC())
	run := awaitCollection(t, h)
	if run["status"] != "completed" || run["trigger"] != "scheduled" {
		t.Fatal(run)
	}
	snapshot, err := h.app.Catalog.Calendar()
	if err != nil || len(snapshot.Editions) != 1 {
		t.Fatal(snapshot, err)
	}
	h.app.collectCalendarIfDue(time.Now().Add(23 * time.Hour))
	if len(h.app.collection.runs) != 1 {
		t.Fatal("daily clock reset")
	}
	// Force a new upstream revision with malformed archive, leaving the successful data intact.
	snapshot.Revision = "old"
	if err = saveCollectionJSON(filepath.Join(h.app.Config.Root, "calendar/ccfddl.json"), snapshot); err != nil {
		t.Fatal(err)
	}
	http.DefaultTransport = calendarTestTransport{original, []byte("not an archive")}
	pipeline := jobs.New(h.app.Config)
	if _, err = pipeline.SyncConferenceCalendar(context.Background()); err == nil {
		t.Fatal("invalid archive accepted")
	}
	retained, err := h.app.Catalog.Calendar()
	if err != nil || retained.Revision != "old" || len(retained.Editions) != 1 {
		t.Fatal(retained, err)
	}
}

func TestCollectionDeadlineAndCancellation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		targets []collectionTarget
		bounded bool
	}{
		{"news", []collectionTarget{{}}, true},
		{"calendar", []collectionTarget{{Calendar: true}}, true},
		{"full", []collectionTarget{{Paper: &paperCollection{Mode: "full"}}}, false},
		{"resume", []collectionTarget{{Paper: &paperCollection{Mode: "summarize"}}}, false},
		{"mixed", []collectionTarget{{}, {Paper: &paperCollection{Mode: "collect"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := collectionContext(tc.targets)
			_, bounded := ctx.Deadline()
			cancel()
			if bounded != tc.bounded || ctx.Err() != context.Canceled {
				t.Fatalf("bounded=%v, after cancel=%v", bounded, ctx.Err())
			}
		})
	}
}
