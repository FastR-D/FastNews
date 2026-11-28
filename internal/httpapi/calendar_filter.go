package httpapi

import (
	"github.com/FastR-D/FastNews/internal/catalog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

func filterCalendar(data catalog.ConferenceCalendar, q url.Values, now time.Time) map[string]any {
	rows := []catalog.ConferenceEdition{}
	years := map[int]bool{}
	categories := map[string]bool{}
	next := func(e catalog.ConferenceEdition) time.Time {
		at := time.Time{}
		for _, v := range e.Events {
			if v.At != nil && !v.At.Before(now) && (at.IsZero() || v.At.Before(at)) {
				at = *v.At
			}
		}
		return at
	}
	for _, e := range data.Editions {
		years[e.Year] = true
		categories[e.Category] = true
		if query := strings.ToLower(strings.TrimSpace(q.Get("q"))); query != "" && !strings.Contains(strings.ToLower(e.Title+" "+e.Description+" "+e.Place), query) {
			continue
		}
		if v := q.Get("year"); v != "" && strconv.Itoa(e.Year) != v {
			continue
		}
		if v := q.Get("category"); v != "" && e.Category != v {
			continue
		}
		if v := q.Get("rank"); v != "" && e.Rank != v {
			continue
		}
		if q.Get("view") != "all" && next(e).IsZero() && e.Year < now.Year() {
			continue
		}
		if q.Get("view") == "upcoming" && next(e).IsZero() {
			continue
		}
		rows = append(rows, e)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := next(rows[i]), next(rows[j])
		if a.IsZero() != b.IsZero() {
			return !a.IsZero()
		}
		if !a.Equal(b) {
			return a.Before(b)
		}
		if rows[i].Year != rows[j].Year {
			return rows[i].Year > rows[j].Year
		}
		return rows[i].ID < rows[j].ID
	})
	page, _ := strconv.Atoi(q.Get("page"))
	pages := max(1, (len(rows)+11)/12)
	page = max(1, min(page, pages))
	start := (page - 1) * 12
	ys := []int{}
	for y := range years {
		ys = append(ys, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ys)))
	cats := []string{}
	for c := range categories {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	return map[string]any{"editions": rows[start:min(start+12, len(rows))], "total": len(rows), "page": page, "pages": pages, "years": ys, "categories": cats, "source": data.Source, "revision": data.Revision, "updatedAt": data.UpdatedAt}
}
