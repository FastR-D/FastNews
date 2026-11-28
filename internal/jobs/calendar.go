package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/FastR-D/FastNews/internal/catalog"
	"gopkg.in/yaml.v3"
)

type calendarVenue struct {
	Title       string `yaml:"title"`
	Description string `yaml:"description"`
	Sub         string `yaml:"sub"`
	Rank        struct {
		CCF string `yaml:"ccf"`
	} `yaml:"rank"`
	Confs []struct {
		ID       string              `yaml:"id"`
		Year     int                 `yaml:"year"`
		Link     string              `yaml:"link"`
		Date     string              `yaml:"date"`
		Place    string              `yaml:"place"`
		Timezone string              `yaml:"timezone"`
		Timeline []map[string]string `yaml:"timeline"`
	} `yaml:"confs"`
}

var revisionPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)
var utcZone = regexp.MustCompile(`^UTC([+-])(\d{1,2})(?::(\d{2}))?$`)

func calendarTime(raw, zone string) *time.Time {
	var location *time.Location
	switch zone {
	case "AoE":
		location = time.FixedZone("AoE", -12*3600)
	case "UTC":
		location = time.UTC
	case "PT":
		location, _ = time.LoadLocation("America/Los_Angeles")
	default:
		if match := utcZone.FindStringSubmatch(zone); match != nil {
			h, _ := strconv.Atoi(match[2])
			m, _ := strconv.Atoi(match[3])
			if h > 14 || m > 59 {
				return nil
			}
			offset := (h*60 + m) * 60
			if match[1] == "-" {
				offset = -offset
			}
			location = time.FixedZone(zone, offset)
		} else {
			location, _ = time.LoadLocation(zone)
		}
	}
	if location == nil {
		return nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04"} {
		if at, err := time.ParseInLocation(layout, raw, location); err == nil {
			utc := at.UTC()
			return &utc
		}
	}
	return nil
}
func ParseCalendarArchive(raw []byte, revision string) (catalog.ConferenceCalendar, error) {
	out := catalog.ConferenceCalendar{Source: "https://github.com/ccfddl/ccf-deadlines", Revision: revision, Editions: []catalog.ConferenceEdition{}}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	total := int64(0)
	for _, file := range archive.File {
		parts := strings.Split(file.Name, "/")
		if len(parts) != 4 || parts[1] != "conference" || !strings.HasSuffix(parts[3], ".yml") {
			continue
		}
		if file.UncompressedSize64 > 2<<20 {
			return out, fmt.Errorf("calendar file exceeds size limit")
		}
		stream, err := file.Open()
		if err != nil {
			return out, err
		}
		body, err := io.ReadAll(io.LimitReader(stream, 2<<20+1))
		stream.Close()
		if err != nil {
			return out, err
		}
		total += int64(len(body))
		if len(body) > 2<<20 || total > 16<<20 {
			return out, fmt.Errorf("calendar data exceeds size limit")
		}
		var venues []calendarVenue
		if err = yaml.Unmarshal(body, &venues); err != nil {
			return out, fmt.Errorf("calendar YAML %s: %w", parts[3], err)
		}
		key := parts[2] + "/" + strings.TrimSuffix(parts[3], ".yml")
		for _, v := range venues {
			if v.Title == "" || v.Sub == "" {
				return out, fmt.Errorf("calendar venue identity missing")
			}
			for _, e := range v.Confs {
				id := key + "/" + e.ID
				if e.ID == "" || e.Year < 2000 || e.Year > 2100 || seen[id] {
					return out, fmt.Errorf("invalid or duplicate calendar edition %s", id)
				}
				seen[id] = true
				entry := catalog.ConferenceEdition{ID: id, Title: v.Title, Description: v.Description, Category: v.Sub, Rank: v.Rank.CCF, Year: e.Year, URL: e.Link, Date: e.Date, Place: e.Place, SourceURL: out.Source + "/blob/" + revision + "/conference/" + key + ".yml", Events: []catalog.ConferenceDate{}}
				for i, line := range e.Timeline {
					round := line["comment"]
					if round == "" && len(e.Timeline) > 1 {
						round = fmt.Sprintf("第 %d 轮", i+1)
					}
					for _, field := range []struct{ Key, Label string }{{"abstract_deadline", "摘要截止"}, {"deadline", "论文投稿"}, {"rebuttal_deadline", "Rebuttal 截止"}, {"decision_deadline", "录用通知"}, {"camera_ready_deadline", "终稿截止"}} {
						if value := strings.TrimSpace(line[field.Key]); value != "" {
							entry.Events = append(entry.Events, catalog.ConferenceDate{Kind: field.Key, Label: field.Label, Raw: value, Timezone: e.Timezone, Round: round, At: calendarTime(value, e.Timezone)})
						}
					}
				}
				out.Editions = append(out.Editions, entry)
			}
		}
	}
	if len(out.Editions) == 0 {
		return out, fmt.Errorf("calendar archive contains no conference editions")
	}
	sort.Slice(out.Editions, func(i, j int) bool { return out.Editions[i].ID < out.Editions[j].ID })
	return out, nil
}
func (p *Pipeline) SyncConferenceCalendar(ctx context.Context) (int, error) {
	raw, err := get(ctx, "https://api.github.com/repos/ccfddl/ccf-deadlines/commits/main")
	if err != nil {
		return 0, err
	}
	var head struct {
		SHA string `json:"sha"`
	}
	if err = json.Unmarshal(raw, &head); err != nil || !revisionPattern.MatchString(head.SHA) {
		return 0, fmt.Errorf("invalid CCF DDL revision")
	}
	old, err := p.Catalog.Calendar()
	if err != nil {
		return 0, err
	}
	if old.Revision == head.SHA && len(old.Editions) > 0 {
		now := time.Now().UTC()
		old.UpdatedAt = &now
		return len(old.Editions), writeJSON(filepath.Join(p.Config.Root, "calendar/ccfddl.json"), old)
	}
	raw, err = getWithLimit(ctx, "https://codeload.github.com/ccfddl/ccf-deadlines/zip/"+head.SHA, 3*time.Minute, 64<<20)
	if err != nil {
		return 0, err
	}
	next, err := ParseCalendarArchive(raw, head.SHA)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	next.UpdatedAt = &now
	// Validate everything before atomically replacing the last successful snapshot.
	if err = writeJSON(filepath.Join(p.Config.Root, "calendar/ccfddl.json"), next); err != nil {
		return 0, err
	}
	return len(next.Editions), nil
}
