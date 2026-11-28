package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type ConferenceDate struct {
	Kind     string     `json:"kind"`
	Label    string     `json:"label"`
	Raw      string     `json:"raw"`
	Timezone string     `json:"timezone"`
	At       *time.Time `json:"at,omitempty"`
	Round    string     `json:"round,omitempty"`
}
type ConferenceEdition struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Description string           `json:"description"`
	Category    string           `json:"category"`
	Rank        string           `json:"rank"`
	Year        int              `json:"year"`
	URL         string           `json:"url"`
	SourceURL   string           `json:"sourceUrl"`
	Date        string           `json:"date"`
	Place       string           `json:"place"`
	Events      []ConferenceDate `json:"events"`
}
type ConferenceCalendar struct {
	UpdatedAt *time.Time          `json:"updatedAt,omitempty"`
	Revision  string              `json:"revision"`
	Source    string              `json:"source"`
	Editions  []ConferenceEdition `json:"editions"`
}

func (c *Catalog) Calendar() (ConferenceCalendar, error) {
	out := ConferenceCalendar{Source: "https://github.com/ccfddl/ccf-deadlines", Editions: []ConferenceEdition{}}
	raw, err := os.ReadFile(filepath.Join(c.Root, "calendar", "ccfddl.json"))
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
