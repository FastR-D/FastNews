package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	fastcas "github.com/FastR-D/FastCAS/sdk/go"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fastReadTokenFixture struct{}

func (f *fastReadTokenFixture) ClientCredentials(_ context.Context, scopes []string) (*fastcas.TokenResponse, error) {
	if len(scopes) != 1 || scopes[0] != fastNewsImportScope {
		return nil, errors.New("scope denied")
	}
	return &fastcas.TokenResponse{AccessToken: "service-grant", ExpiresIn: 300}, nil
}

func bindFastReadTestUser(t *testing.T, h *harness, email string) string {
	t.Helper()
	var user string
	if e := h.app.Store.DB.QueryRow("SELECT id FROM users WHERE email=?", email).Scan(&user); e != nil {
		t.Fatal(e)
	}
	h.app.Config.CASIssuer = "https://cas.test"
	h.app.Config.CASClientID = "news"
	h.app.workspaceCAS = &readConnectionProvider{link: &fastcas.Link{ID: "link-1", ClientID: "news", Subject: "subject-1", LocalRef: user, State: "active", Version: 1}}
	if _, e := h.app.Store.DB.Exec(`INSERT INTO cas_links VALUES(?,?,?,?,?,?,?,?)`, "https://cas.test", "link-1", "news", user, "subject-1", "active", 1, "{}"); e != nil {
		t.Fatal(e)
	}
	return user
}

func newFastReadTarget(t *testing.T, seen *[]map[string]any) *httptest.Server {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer service-grant" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"detail":"unauthorized"}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if seen != nil {
			body["_path"] = r.URL.Path
			body["_idempotency"] = r.Header.Get("Idempotency-Key")
			*seen = append(*seen, body)
		}
		switch r.URL.Path {
		case "/api/integrations/fastnews/knowledge-bases":
			_, _ = w.Write([]byte(`{"items":[{"id":"kb-1","name":"论文合集","paper_count":3}]}`))
		case "/api/integrations/fastnews/import":
			_, _ = w.Write([]byte(`{"knowledge_base_id":"kb-1","batch_job_id":"job-1","results":[{"external_id":"paper-a","paper_id":"remote-a","created":true,"pdf":"queued"}]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(target.Close)
	return target
}

func TestFastReadKnowledgeBasesRequiresBinding(t *testing.T) {
	h := fixture(t)
	h.login(t, "kb-owner@example.test")
	if status, body, _ := h.request(t, "GET", "/api/integrations/fastread/knowledge-bases", nil, "", true); status != 200 || body["enabled"] != false {
		t.Fatalf("unconfigured got %d %v", status, body)
	}
	var seen []map[string]any
	h.app.fastRead = &fastReadService{base: newFastReadTarget(t, &seen).URL, tokens: &fastReadTokenFixture{}}
	if status, body, _ := h.request(t, "GET", "/api/integrations/fastread/knowledge-bases", nil, "", true); status != 409 {
		t.Fatalf("unbound user got %d %v", status, body)
	}
	bindFastReadTestUser(t, h, "kb-owner@example.test")
	status, body, _ := h.request(t, "GET", "/api/integrations/fastread/knowledge-bases", nil, "", true)
	if status != 200 || body["enabled"] != true {
		t.Fatalf("bound user got %d %v", status, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 || len(seen) != 1 || seen[0]["subject"] != "subject-1" {
		t.Fatalf("items %v, seen %v", body["items"], seen)
	}
}

func TestFastReadImportForwardsCanonicalCatalogMetadata(t *testing.T) {
	h := fixture(t)
	h.login(t, "import-owner@example.test")
	bindFastReadTestUser(t, h, "import-owner@example.test")
	var seen []map[string]any
	h.app.fastRead = &fastReadService{base: newFastReadTarget(t, &seen).URL, tokens: &fastReadTokenFixture{}}
	body := map[string]any{"knowledge_base_id": "kb-1", "paper_ids": []string{"paper-a"}, "organize": false, "idempotency_key": "batch-key-12345678"}
	status, response, _ := h.request(t, "POST", "/api/integrations/fastread/import", body, h.csrf, true)
	if status != 200 || response["batch_job_id"] != "job-1" {
		t.Fatalf("import got %d %v", status, response)
	}
	if len(seen) != 1 {
		t.Fatalf("fastread calls %d", len(seen))
	}
	call := seen[0]
	if call["_idempotency"] != "batch-key-12345678" || call["knowledge_base_id"] != "kb-1" || call["organize"] != false {
		t.Fatalf("unexpected forwarding: %v", call)
	}
	papers, _ := call["papers"].([]any)
	if len(papers) != 1 {
		t.Fatalf("papers %v", call["papers"])
	}
	paper, _ := papers[0].(map[string]any)
	if paper["external_id"] != "paper-a" || paper["title"] != "Prompt Injection in LLM Agents" || paper["url"] != "https://example.com/a" {
		t.Fatalf("paper %v", paper)
	}
	authors, _ := paper["authors"].([]any)
	if len(authors) != 1 || authors[0] != "Alice Researcher" {
		t.Fatalf("authors %v", paper["authors"])
	}
}

func TestFastReadImportRejectsUnknownPaper(t *testing.T) {
	h := fixture(t)
	h.login(t, "unknown-owner@example.test")
	bindFastReadTestUser(t, h, "unknown-owner@example.test")
	var seen []map[string]any
	h.app.fastRead = &fastReadService{base: newFastReadTarget(t, &seen).URL, tokens: &fastReadTokenFixture{}}
	body := map[string]any{"knowledge_base_id": "kb-1", "paper_ids": []string{"missing-paper"}, "idempotency_key": "batch-key-12345678"}
	if status, _, _ := h.request(t, "POST", "/api/integrations/fastread/import", body, h.csrf, true); status != 422 {
		t.Fatalf("unknown paper got %d", status)
	}
	if len(seen) != 0 {
		t.Fatalf("fastread should not be called: %v", seen)
	}
}

func TestFastReadImportRequiresCSRF(t *testing.T) {
	h := fixture(t)
	h.login(t, "csrf-owner@example.test")
	bindFastReadTestUser(t, h, "csrf-owner@example.test")
	h.app.fastRead = &fastReadService{base: newFastReadTarget(t, nil).URL, tokens: &fastReadTokenFixture{}}
	body := map[string]any{"knowledge_base_id": "kb-1", "paper_ids": []string{"paper-a"}, "idempotency_key": "batch-key-12345678"}
	if status, _, _ := h.request(t, "POST", "/api/integrations/fastread/import", body, "", true); status != 403 {
		t.Fatalf("missing csrf got %d", status)
	}
}
