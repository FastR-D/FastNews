package jobs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/FastR-D/FastNews/internal/catalog"
)

const snapshotURL = "https://huggingface.co/datasets/nielsr/iclr-2027-reviews/tree/2326cc2c1059e9ea8188fb7261a58d031c462ce4/data"
const snapshotDigest = "e7a681da67ff8c0e1a587cee3a2f795540c6725cba2c52b75fd02350366c5efd"
const snapshotAccepted = 10876

func snapshotURLs(conf string, year int) ([]string, error) {
	if conf != "iclr" || year != 2027 {
		return nil, fmt.Errorf("snapshot only available for ICLR 2027")
	}
	return []string{snapshotURL}, nil
}

func fetchSnapshot(ctx context.Context, r PaperRequest) ([]map[string]any, error) {
	if len(r.URLs) != 1 || r.URLs[0] != snapshotURL {
		return nil, fmt.Errorf("snapshot URL cannot be overridden")
	}
	data, err := os.ReadFile(filepath.Join(r.Root, "top-conf/data/snapshots/iclr_2027.jsonl"))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != snapshotDigest {
		return nil, fmt.Errorf("ICLR snapshot checksum mismatch")
	}
	return parseSnapshot(ctx, data, snapshotAccepted)
}

func parseSnapshot(ctx context.Context, data []byte, count int) ([]map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	rows := make([]map[string]any, 0, count)
	seen := map[string]bool{}
	for dec.More() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var v struct {
			ID, Title, Abstract, License, Status, Decision string
			Venue                                          string `json:"venue_id"`
			Area                                           string `json:"primary_area"`
			Link                                           string `json:"forum_url"`
			Keywords                                       []string
			AreaZH                                         string `json:"area_zh"`
			Decided                                        int    `json:"area_decided"`
		}
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if v.Venue != "ICLR.cc/2027/Conference" || v.Status != "Submission" || v.Decision != "Accept" || v.ID == "" || seen[v.ID] || v.Link != "https://openreview.net/forum?id="+v.ID || strings.TrimSpace(v.Title) == "" || v.Area == "" || strings.TrimSpace(v.Abstract) == "" {
			return nil, fmt.Errorf("invalid ICLR snapshot record %q", v.ID)
		}
		seen[v.ID] = true
		rows = append(rows, map[string]any{"_id": v.Link, "link": v.Link, "title": v.Title, "description": v.Abstract, "keywords": v.Keywords, "primary_area": v.Area, "area_zh": v.AreaZH, "area_decided": v.Decided, "track": "conference", "decision": v.Decision, "license": v.License, "source_url": snapshotURL})
	}
	if len(rows) != count {
		return nil, fmt.Errorf("incomplete ICLR snapshot: %d records", len(rows))
	}
	return rows, nil
}

func snapshotIntro() catalog.ReportNode {
	return catalog.ReportNode{Tag: "p", Children: []catalog.ReportNode{
		{Text: fmt.Sprintf("ICLR 2027 主会 · %d 篇正式录用。按投稿主领域分组，展示原始摘要或已生成的中文总结。公开快照共 42,762 条投稿，其中 32,951 条有决定，另有 19 篇条件录用未计入。快照未提供作者，署名和后续变更请查阅各篇原文。数据来源为 ", snapshotAccepted)},
		{Tag: "a", Href: snapshotURL, Children: []catalog.ReportNode{{Text: "OpenReview 公开快照（2026-12-18）"}}},
	}}
}

// Use original submission areas and keyword frequencies, independent of AI checkpoints.
func snapshotOverview(rows []map[string]any) []catalog.ReportNode {
	areas := map[string]int{}
	denominators := map[string]string{}
	keywords := map[string]int{}
	for _, row := range rows {
		if catalog.Str(row, "provider") != "iclr-snapshot" {
			return nil
		}
		area := catalog.Str(row, "area_zh")
		areas[area]++
		denominators[area] = catalog.Str(row, "area_decided")
		seen := map[string]bool{}
		values, _ := row["keywords"].([]any)
		for _, v := range values {
			word, ok := v.(string)
			word = strings.ToLower(strings.TrimSpace(word))
			if ok && word != "" && !seen[word] {
				keywords[word]++
				seen[word] = true
			}
		}
	}
	top := func(m map[string]int, n int) string {
		keys := slices.Sorted(maps.Keys(m))
		sort.SliceStable(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] })
		out := []string{}
		for _, key := range keys[:min(n, len(keys))] {
			out = append(out, fmt.Sprintf("%s（%d 篇）", key, m[key]))
		}
		return strings.Join(out, "、")
	}
	table := catalog.ReportNode{Tag: "table", Children: []catalog.ReportNode{{Tag: "thead"}, {Tag: "tbody"}}}
	addRow := func(tag string, values ...string) {
		tr := catalog.ReportNode{Tag: "tr"}
		for _, v := range values {
			tr.Children = append(tr.Children, catalog.ReportNode{Tag: tag, Children: []catalog.ReportNode{{Text: v}}})
		}
		i := 1
		if tag == "th" {
			i = 0
		}
		table.Children[i].Children = append(table.Children[i].Children, tr)
	}
	addRow("th", "投稿主领域", "有决定", "正式录用", "录用率")
	keys := slices.Sorted(maps.Keys(areas))
	sort.SliceStable(keys, func(i, j int) bool { return areas[keys[i]] > areas[keys[j]] })
	for _, area := range keys {
		n, _ := strconv.Atoi(denominators[area])
		if n > 0 {
			addRow("td", area, strconv.Itoa(n), strconv.Itoa(areas[area]), fmt.Sprintf("%.1f%%", float64(areas[area])*100/float64(n)))
		}
	}
	return []catalog.ReportNode{snapshotIntro(),
		{Tag: "p", Children: []catalog.ReportNode{{Text: fmt.Sprintf("正式录用占有决定投稿的 %.2f%%。共 %d 个主领域，录用篇数最多的三个领域为 %s。", 100.0*snapshotAccepted/32951, len(areas), top(areas, 3))}}},
		{Tag: "p", Children: []catalog.ReportNode{{Text: "高频作者关键词按论文去重，合并大小写，保留不同写法。前十项为 " + top(keywords, 10) + "。"}}}, table}
}
