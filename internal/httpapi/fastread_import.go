package httpapi

// FastNews → FastRead knowledge base batch import.
//
// The browser selects papers on the Top Conf list; FastNews resolves the
// canonical catalog metadata, obtains a client_credentials service token as
// `fastnews-sync` (scope fastnews:import) and asserts the current user's
// FastCAS subject to FastRead, which resolves that subject through its own
// active account link and downloads PDFs from the paper landing pages.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	fastcas "github.com/FastR-D/FastCAS/sdk/go"
	"github.com/FastR-D/FastNews/internal/catalog"
	"github.com/FastR-D/FastNews/internal/config"
	"github.com/FastR-D/FastNews/internal/store"
)

const fastNewsImportScope = "fastnews:import"

type serviceTokenSource interface {
	ClientCredentials(context.Context, []string) (*fastcas.TokenResponse, error)
}

type fastReadService struct {
	base   string
	tokens serviceTokenSource
	mu     sync.Mutex
	cached string
	expiry time.Time
}

func newFastReadService(c config.Config, transactions fastcas.TransactionStore) (*fastReadService, error) {
	if !c.CASEnabled || c.SyncSecret == "" {
		return nil, nil
	}
	sdk, e := fastcas.New(fastcas.Config{
		Issuer:            c.CASIssuer,
		ClientID:          c.SyncClientID,
		ClientSecret:      c.SyncSecret,
		RedirectURI:       c.CASRedirect,
		AllowLoopbackHTTP: c.CASLoopback,
	}, transactions)
	if e != nil {
		return nil, e
	}
	return &fastReadService{base: c.FastReadAPIURL, tokens: sdk}, nil
}

func (f *fastReadService) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cached != "" && time.Now().Before(f.expiry) {
		return f.cached, nil
	}
	grant, e := f.tokens.ClientCredentials(ctx, []string{fastNewsImportScope})
	if e != nil || grant == nil || grant.AccessToken == "" {
		return "", store.Fail(502, "暂时无法获取 FastRead 服务令牌，请检查 fastnews-sync 配置")
	}
	lifetime := time.Duration(grant.ExpiresIn) * time.Second
	if lifetime <= 0 {
		lifetime = 5 * time.Minute
	}
	f.cached = grant.AccessToken
	f.expiry = time.Now().Add(lifetime - time.Minute)
	return f.cached, nil
}

func (f *fastReadService) invalidate() {
	f.mu.Lock()
	f.cached = ""
	f.expiry = time.Time{}
	f.mu.Unlock()
}

// request posts JSON to FastRead with the cached service token, retrying once
// with a fresh token if FastRead reports it invalid.
func (f *fastReadService) request(ctx context.Context, path, key string, body any) (int, map[string]any, error) {
	payload, e := json.Marshal(body)
	if e != nil {
		return 0, nil, e
	}
	client := &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for attempt := 0; ; attempt++ {
		token, e := f.accessToken(ctx)
		if e != nil {
			return 0, nil, e
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, f.base+path, bytes.NewReader(payload))
		if e != nil {
			return 0, nil, e
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		resp, e := client.Do(req)
		if e != nil {
			return 0, nil, store.Fail(502, "暂时无法连接 FastRead")
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if readErr != nil {
			return 0, nil, store.Fail(502, "FastRead 响应读取失败")
		}
		var result map[string]any
		_ = json.Unmarshal(data, &result)
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			f.invalidate()
			continue
		}
		return resp.StatusCode, result, nil
	}
}

func fastReadFailure(status int, payload map[string]any) error {
	detail, _ := payload["detail"].(string)
	switch status {
	case http.StatusUnauthorized:
		return store.Fail(502, "FastRead 服务授权失败，请检查 fastnews-sync 的 fastnews:import 授权")
	case http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		if detail != "" {
			return store.Fail(status, detail)
		}
		return store.Fail(status, "FastRead 拒绝了这次导入")
	case http.StatusNotFound:
		return store.Fail(502, "FastRead 版本不支持论文批量导入")
	default:
		return store.Fail(502, "FastRead 暂时无法完成导入")
	}
}

// fastReadSubject resolves the logged-in FastNews account to its active
// FastCAS subject and re-validates the local and central binding.
func (s *Server) fastReadSubject(r *http.Request, userID string) (string, error) {
	var subject string
	e := s.Store.DB.QueryRowContext(r.Context(), "SELECT subject FROM cas_links WHERE issuer=? AND client_id=? AND user_id=? AND state='active' ORDER BY version DESC LIMIT 1", s.Config.CASIssuer, s.Config.CASClientID, userID).Scan(&subject)
	if errors.Is(e, sql.ErrNoRows) {
		return "", store.Fail(409, "请先在 FastNews 认证 FastCAS 账号，并在 FastRead 绑定同一身份后再导入")
	}
	if e != nil {
		return "", e
	}
	account, _, e := s.readCASAccount(r.Context(), subject)
	if e != nil {
		return "", e
	}
	if account != userID {
		return "", store.Fail(409, "FastCAS 绑定已更改，请重新认证")
	}
	return subject, nil
}

func fastReadKnowledgeBases(w http.ResponseWriter, r *http.Request, s *Server) error {
	if r.Method != http.MethodGet {
		return store.Fail(405, "Method not allowed")
	}
	session, e := s.require(r)
	if e != nil {
		return e
	}
	if s.fastRead == nil {
		reply(w, r, 200, map[string]any{"enabled": false, "items": []any{}})
		return nil
	}
	subject, e := s.fastReadSubject(r, session.UserID)
	if e != nil {
		return e
	}
	status, payload, e := s.fastRead.request(r.Context(), "/api/integrations/fastnews/knowledge-bases", "", map[string]any{"subject": subject})
	if e != nil {
		return e
	}
	if status != http.StatusOK {
		return fastReadFailure(status, payload)
	}
	reply(w, r, 200, map[string]any{"enabled": true, "items": payload["items"]})
	return nil
}

type fastReadImportInput struct {
	KnowledgeBaseID string   `json:"knowledge_base_id"`
	PaperIDs        []string `json:"paper_ids"`
	Organize        bool     `json:"organize"`
	IdempotencyKey  string   `json:"idempotency_key"`
}

func fastNewsPaperBody(paper catalog.Paper) map[string]any {
	authors := []string{}
	for _, scholar := range paper.AuthorsList {
		if name := strings.TrimSpace(scholar.Name); name != "" {
			authors = append(authors, name)
		}
	}
	if len(authors) == 0 {
		for _, scholar := range catalog.SplitAuthors(paper.Author) {
			if name := strings.TrimSpace(scholar.Name); name != "" {
				authors = append(authors, name)
			}
		}
	}
	body := map[string]any{
		"external_id": paper.ID,
		"title":       paper.Title,
		"authors":     authors,
		"abstract":    paper.Summary,
		"venue":       paper.Venue,
	}
	if paper.Year > 0 {
		body["year"] = strconv.Itoa(paper.Year)
	}
	if link, e := url.Parse(strings.TrimSpace(paper.Link)); e == nil && link.Hostname() != "" && (link.Scheme == "http" || link.Scheme == "https") && link.User == nil {
		body["url"] = paper.Link
	}
	return body
}

func fastReadImport(w http.ResponseWriter, r *http.Request, s *Server) error {
	if r.Method != http.MethodPost {
		return store.Fail(405, "Method not allowed")
	}
	session, e := s.require(r)
	if e != nil {
		return e
	}
	if e = s.csrf(r, session.CSRF); e != nil {
		return e
	}
	if s.fastRead == nil {
		return store.Fail(503, "批量导入未配置：请设置 FASTNEWS_SYNC_CLIENT_SECRET")
	}
	var input fastReadImportInput
	if e = decode(w, r, &input, 64<<10); e != nil {
		return e
	}
	input.KnowledgeBaseID = strings.TrimSpace(input.KnowledgeBaseID)
	if input.KnowledgeBaseID == "" {
		return store.Fail(400, "请选择目标知识库")
	}
	if len(input.PaperIDs) < 1 || len(input.PaperIDs) > 100 {
		return store.Fail(400, "请选择 1–100 篇论文")
	}
	if len(input.IdempotencyKey) < 8 || len(input.IdempotencyKey) > 120 {
		return store.Fail(400, "导入请求缺少有效幂等键，请刷新后重试")
	}
	ids := make([]string, 0, len(input.PaperIDs))
	seen := map[string]bool{}
	for _, id := range input.PaperIDs {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) > 100 {
		return store.Fail(400, "请选择 1–100 篇论文")
	}
	sort.Strings(ids)
	papers, e := s.Catalog.Papers()
	if e != nil {
		return e
	}
	byID := make(map[string]catalog.Paper, len(papers))
	for _, paper := range papers {
		byID[paper.ID] = paper
	}
	payloadPapers := make([]any, 0, len(ids))
	for _, id := range ids {
		paper, ok := byID[id]
		if !ok {
			return store.Fail(422, "论文不存在或已下线："+id)
		}
		payloadPapers = append(payloadPapers, fastNewsPaperBody(paper))
	}
	subject, e := s.fastReadSubject(r, session.UserID)
	if e != nil {
		return e
	}
	status, payload, e := s.fastRead.request(r.Context(), "/api/integrations/fastnews/import", input.IdempotencyKey, map[string]any{
		"subject":           subject,
		"knowledge_base_id": input.KnowledgeBaseID,
		"organize":          input.Organize,
		"papers":            payloadPapers,
	})
	if e != nil {
		return e
	}
	if status != http.StatusOK {
		return fastReadFailure(status, payload)
	}
	reply(w, r, 200, map[string]any{
		"knowledge_base_id": payload["knowledge_base_id"],
		"batch_job_id":      payload["batch_job_id"],
		"results":           payload["results"],
		"read_url":          s.Config.FastReadURL,
	})
	return nil
}
