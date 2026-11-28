package jobs

import (
	"archive/zip"
	"bytes"
	"testing"
	"time"
)

func calendarZIP(t *testing.T, body string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("repo/conference/SE/example.yml")
	w.Write([]byte(body))
	z.Close()
	return b.Bytes()
}
func TestCalendarTimeZonesAndUnknownDates(t *testing.T) {
	for _, v := range []struct{ raw, zone, want string }{{"2027-01-11 23:59:59", "AoE", "2027-01-12T11:59:59Z"}, {"2027-07-01 23:59:59", "PT", "2027-07-02T06:59:59Z"}, {"2027-01-01 23:59:59", "PT", "2027-01-02T07:59:59Z"}, {"2027-01-01 12:00:00", "UTC+8", "2027-01-01T04:00:00Z"}} {
		at := calendarTime(v.raw, v.zone)
		if at == nil || at.Format(time.RFC3339) != v.want {
			t.Fatal(v, at)
		}
	}
	if calendarTime("TBD", "AoE") != nil || calendarTime("2027-01-01 12:00:00", "invalid") != nil {
		t.Fatal("unknown dates guessed")
	}
}
func TestCalendarArchiveKeepsRoundsAndRejectsDuplicateEditions(t *testing.T) {
	body := `- title: EXAMPLE
  description: Example conference
  sub: SE
  rank: {ccf: A}
  confs:
    - id: example27
      year: 2027
      timezone: AoE
      timeline:
        - deadline: '2027-01-11 23:59:59'
          abstract_deadline: TBD
          comment: Round 1
        - deadline: '2027-05-01 23:59:59'
          decision_deadline: '2027-06-01 23:59:59'
          comment: Round 2
`
	d, err := ParseCalendarArchive(calendarZIP(t, body), "revision")
	if err != nil || len(d.Editions) != 1 || len(d.Editions[0].Events) != 4 {
		t.Fatal(d, err)
	}
	if d.Editions[0].Events[0].At != nil || d.Editions[0].Events[3].Round != "Round 2" {
		t.Fatal(d)
	}
	if _, err := ParseCalendarArchive(calendarZIP(t, body+body), "revision"); err == nil {
		t.Fatal("duplicate accepted")
	}
}
