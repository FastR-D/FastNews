package httpapi

import (
	"fmt"
	"github.com/FastR-D/FastNews/internal/catalog"
	"github.com/FastR-D/FastNews/internal/jobs"
	"github.com/FastR-D/FastNews/internal/store"
	"net/http"
	"time"
)

func paperTarget(p paperCollection) collectionTarget {
	return collectionTarget{NewsSource: catalog.NewsSource{ID: p.ID, Name: p.Name, Channel: "papers"}, Paper: &p}
}
func (s *Server) enqueueConference(w http.ResponseWriter, r *http.Request, actor string) error {
	var in struct {
		Conference    string `json:"conference"`
		Year          int    `json:"year"`
		Provider      string `json:"provider"`
		Mode          string `json:"mode"`
		AbstractLimit int    `json:"abstractLimit"`
	}
	if err := decode(w, r, &in, 2048); err != nil {
		return err
	}
	if _, err := jobs.ValidateConferenceSource(in.Conference, in.Year, in.Provider); err != nil {
		return store.Fail(400, err.Error())
	}
	if in.Mode != "collect" && in.Mode != "full" && in.Mode != "summarize" && in.Mode != "index" {
		return store.Fail(400, "请选择采集或整理步骤")
	}
	if in.AbstractLimit < 0 || in.AbstractLimit > 1000 {
		return store.Fail(400, "摘要补全上限应为 0 至 1000；0 表示全部")
	}
	meta := catalog.Conferences[in.Conference]
	p := paperCollection{ID: fmt.Sprintf("paper-%s-%d-%s-%s-%d", in.Conference, in.Year, in.Provider, in.Mode, in.AbstractLimit), Name: fmt.Sprintf("%s %d · %s · %s", meta.Name, in.Year, in.Provider, map[string]string{"index": "采集并生成分类报告", "collect": "采集", "full": "采集并整理", "summarize": "整理已有论文"}[in.Mode]), Domain: meta.Domain, Conference: in.Conference, Provider: in.Provider, Year: in.Year, Mode: in.Mode, AbstractLimit: in.AbstractLimit}
	return s.enqueueTask(w, r, collectionQueueItem{Source: p.ID, Name: p.Name, Paper: &p, RequestedBy: actor})
}

// Queue all conference work through the same durable claim and single worker.
func (s *Server) enqueueTask(w http.ResponseWriter, r *http.Request, item collectionQueueItem) error {
	m := s.collection
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return store.Fail(503, "服务正在关闭")
	}
	for _, q := range m.queue {
		if q.Source == item.Source {
			reply(w, r, 202, q)
			return nil
		}
	}
	for _, run := range m.runs {
		if run.Status == "running" || run.Status == "stopping" {
			for _, source := range run.Sources {
				if source.Source == item.Source {
					reply(w, r, 202, collectionQueueItem{ID: run.ID, Source: item.Source, Name: item.Name, State: "running"})
					return nil
				}
			}
		}
	}
	if len(m.queue) >= 100 {
		return store.Fail(409, "采集队列已满")
	}
	item.ID = store.Random()
	item.State = "queued"
	item.RequestedAt = time.Now().UTC()
	next := append(append([]collectionQueueItem{}, m.queue...), item)
	if err := saveCollectionJSON(m.queueFile(), next); err != nil {
		return err
	}
	m.queue = next
	s.startQueuedCollectionLocked()
	if m.queueClaimed(item.ID) {
		item.State = "running"
	}
	reply(w, r, 202, item)
	return nil
}
func (s *Server) calendarHTTP(w http.ResponseWriter, r *http.Request) error {
	if r.Method != http.MethodGet {
		return store.Fail(405, "Method not allowed")
	}
	if err := s.viewer(r); err != nil {
		return err
	}
	data, err := s.Catalog.Calendar()
	if err != nil {
		return err
	}
	// Return only the requested page; keep the complete synchronized snapshot on the server.
	result := filterCalendar(data, r.URL.Query(), time.Now())
	reply(w, r, 200, result)
	return nil
}
