package jobs

import (
	"context"
	"strings"
	"testing"
)

func TestICLRSnapshotScope(t *testing.T) {
	const good = `{"venue_id":"ICLR.cc/2027/Conference","status":"Submission","decision":"Accept","id":"abc","title":"Paper","abstract":"Abstract","primary_area":"optimization","forum_url":"https://openreview.net/forum?id=abc"}`
	rows, err := parseSnapshot(context.Background(), []byte(good), 1)
	if err != nil || len(rows) != 1 || rows[0]["_id"] != "https://openreview.net/forum?id=abc" || rows[0]["primary_area"] != "optimization" {
		t.Fatal(rows, err)
	}
	for _, bad := range []string{strings.Replace(good, "2027", "2026", 1), strings.Replace(good, "Accept", "Conditional Accept", 1), strings.Replace(good, "Accept", "Reject", 1), strings.Replace(good, "id=abc", "id=xyz", 1), good + "\n" + good, ""} {
		if _, err := parseSnapshot(context.Background(), []byte(bad), 1); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := ValidateConferenceSource("iclr", 2026, "iclr-snapshot"); err == nil {
		t.Fatal("accepted wrong year")
	}
	if _, err := ValidateConferenceSource("iclr", 2027, "iclr-snapshot"); err != nil {
		t.Fatal(err)
	}
}
