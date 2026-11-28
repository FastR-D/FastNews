package httpapi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Calendar synchronization has an independent daily clock, derived from durable
// run history so restarts and unrelated manual tasks cannot trigger duplicates.
func (s *Server) calendarScheduleLocked() map[string]any {
	var last *time.Time
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(s.collection.file), "calendar-schedule.json")); err == nil {
		if json.Unmarshal(raw, &last) != nil {
			return map[string]any{"enabled": false, "intervalHours": 24, "nextRunAt": time.Now().Add(24 * time.Hour), "error": "会议日程定时记录损坏，请检查服务器存储"}
		}
	} else if !os.IsNotExist(err) {
		return map[string]any{"enabled": false, "intervalHours": 24, "nextRunAt": time.Now().Add(24 * time.Hour), "error": "会议日程定时记录读取失败"}
	}
	for _, run := range s.collection.runs {
		if run.Selection == "conference-calendar" {
			at := run.StartedAt
			if last == nil || at.After(*last) {
				last = &at
			}
		}
	}
	data, err := s.Catalog.Calendar()
	if err == nil && data.UpdatedAt != nil && (last == nil || data.UpdatedAt.After(*last)) {
		last = data.UpdatedAt
	}
	next := time.Time{}
	if last != nil {
		next = last.Add(24 * time.Hour)
	}
	return map[string]any{"enabled": !s.Config.DisableCollectionScheduler, "intervalHours": 24, "lastRunAt": last, "nextRunAt": next, "updatedAt": data.UpdatedAt}
}
func (s *Server) collectCalendarIfDue(now time.Time) {
	m := s.collection
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.cancel != nil || s.Config.DisableCollectionScheduler {
		return
	}
	schedule := s.calendarScheduleLocked()
	if schedule["nextRunAt"].(time.Time).After(now) {
		return
	}
	targets, err := s.selectedCollectionSources("conference-calendar")
	if err != nil {
		return
	}
	_, _ = s.beginCollection("conference-calendar", "scheduled", "scheduler", targets)
}
