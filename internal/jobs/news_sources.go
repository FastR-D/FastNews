package jobs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/FastR-D/FastNews/internal/catalog"
)

// NewsProgress reports committed rows and per-source failures to a task monitor.
type NewsProgress struct {
	Stage     string `json:"stage,omitempty"`
	Transport string `json:"transport,omitempty"`
	Source    string `json:"source"`
	State     string `json:"state"`
	Fetched   int    `json:"fetched"`
	Added     int    `json:"added"`
	Stale     int    `json:"stale"`
	Error     string `json:"error,omitempty"`
}

func (p *Pipeline) newsProgress(event NewsProgress) {
	if p.NewsProgress != nil {
		p.NewsProgress(event)
	}
}

func (p *Pipeline) newsSources(file string) ([]catalog.NewsSource, error) {
	return catalog.LoadNewsSources(p.Config.Root, file)
}

var arxivVersionSuffix = regexp.MustCompile(`v[0-9]+$`)

func newsLinkKey(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	if (strings.EqualFold(u.Hostname(), "arxiv.org") || strings.EqualFold(u.Hostname(), "www.arxiv.org")) && strings.HasPrefix(u.Path, "/abs/") {
		id := arxivVersionSuffix.ReplaceAllString(strings.TrimPrefix(u.Path, "/abs/"), "")
		return "arxiv:" + id
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	query := u.Query()
	for key := range query {
		if strings.HasPrefix(strings.ToLower(key), "utm_") || key == "fbclid" || key == "gclid" || key == "at_medium" || key == "at_campaign" {
			query.Del(key)
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func feedPublished(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC850, time.ANSIC, "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05.999999999", "2006-01-02"} {
		if parsed, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return parsed
		}
	}
	return time.Time{}
}

func (p *Pipeline) FetchNewsConfigured(ctx context.Context, selection, override, file string) error {
	sources, err := p.newsSources(file)
	if err != nil {
		return err
	}
	group := selection == "all" || catalog.ValidNewsChannel(selection)
	if override != "" && group {
		return fmt.Errorf("--url requires a single source")
	}
	selected := []catalog.NewsSource{}
	for _, source := range sources {
		if source.Disabled {
			continue
		}
		if selection == "all" || selection == source.ID || selection == source.Channel {
			selected = append(selected, source)
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("no enabled sources for %q", selection)
	}
	if override != "" {
		selected[0].URL = override
	}
	return p.FetchNewsSources(ctx, selected)
}

// FetchNewsSources collects an already validated snapshot of enabled sources.
func (p *Pipeline) FetchNewsSources(ctx context.Context, selected []catalog.NewsSource) error {
	// Load the archive once per batch. Slow-moving feeds must not reappear after
	// the old seven-day dedup window expires, including after a process restart.
	seen := map[string]bool{}
	dates, err := p.Catalog.Dates()
	if err != nil {
		return err
	}
	for _, day := range dates {
		rows, err := catalog.Rows(filepath.Join(p.Config.Root, "secnews/data/articles", day+".jsonl"))
		if err != nil {
			return err
		}
		for _, row := range rows {
			if id := catalog.Str(row, "_id"); id != "" {
				seen["id:"+id] = true
			}
			if link := catalog.Str(row, "link"); link != "" {
				seen["url:"+newsLinkKey(link)] = true
			}
		}
	}
	day := time.Now().UTC().Format("2006-01-02")
	var failures []error
	for _, source := range selected {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		p.newsProgress(NewsProgress{Source: source.ID, State: "running"})
		var rows []map[string]any
		var transport string
		var err error
		if query := arxivQuery(source, time.Now()); query != "" {
			rows, transport, err = p.fetchArxiv(ctx, source, query)
		} else if u, _ := url.Parse(source.URL); source.Channel == "arxiv" && u != nil && u.Hostname() == "rss.arxiv.org" {
			err = fmt.Errorf("arXiv 只采集 cs.* 主分类，请选择 CS 信源")
		} else {
			var raw []byte
			raw, transport, err = p.fetchSource(ctx, source)
			if err == nil {
				rows, err = parseNewsSource(raw, source)
			}
		}
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				p.newsProgress(NewsProgress{Source: source.ID, State: "cancelled"})
				return errors.Join(append(failures, ctx.Err())...)
			}
			p.newsProgress(NewsProgress{Source: source.ID, Transport: transport, State: "failed", Error: err.Error()})
			failures = append(failures, fmt.Errorf("%s: %w", source.ID, err))
			continue
		}
		out := []map[string]any{}
		pending := map[string]bool{}
		maxAge := source.MaxAgeDays
		if maxAge == 0 {
			maxAge = 14
		}
		cutoff := time.Now().UTC().AddDate(0, 0, -maxAge)
		stale := 0
		for _, row := range rows {
			if !catalog.InResearchScope(row) {
				continue
			}
			published := feedPublished(catalog.Str(row, "published"))
			if maxAge > 0 && !published.IsZero() && published.Before(cutoff) {
				stale++
				continue
			}
			id, link := "id:"+catalog.Str(row, "_id"), "url:"+newsLinkKey(catalog.Str(row, "link"))
			if seen[id] || seen[link] || pending[id] || pending[link] {
				continue
			}
			pending[id], pending[link] = true, true
			out = append(out, row)
		}
		if len(out) > 0 {
			if err := appendRows(filepath.Join(p.Config.Root, "secnews/data/articles", day+".jsonl"), out); err != nil {
				p.newsProgress(NewsProgress{Source: source.ID, Transport: transport, State: "failed", Error: err.Error()})
				return errors.Join(append(failures, err)...)
			}
			for key := range pending {
				seen[key] = true
			}
		}
		p.newsProgress(NewsProgress{Source: source.ID, Transport: transport, State: "completed", Fetched: len(rows), Added: len(out), Stale: stale})
		fmt.Fprintf(os.Stderr, "%s [%s]: fetched=%d stale=%d added=%d\n", source.ID, source.Channel, len(rows), stale, len(out))
	}
	return errors.Join(failures...)
}
