package jobs

import (
	"fmt"
	"github.com/FastR-D/FastNews/internal/catalog"
	"sort"
	"time"
)

type ConferenceSourceOption struct {
	Provider string `json:"provider"`
	Label    string `json:"label"`
	Years    []int  `json:"years,omitempty"`
	Notes    string `json:"notes"`
}
type ConferenceOption struct {
	ID      string                   `json:"id"`
	Name    string                   `json:"name"`
	Domain  string                   `json:"domain"`
	Sources []ConferenceSourceOption `json:"sources"`
}

func ConferenceOptions() []ConferenceOption {
	out := []ConferenceOption{}
	for id, c := range catalog.Conferences {
		var sources []ConferenceSourceOption
		switch c.Provider {
		case "html":
			sources = []ConferenceSourceOption{{"html", "会议官网", nil, "官网录用列表与原始详情；不同年份页面可能变化，未发布时保留已有数据。"}}
		case "dblp":
			sources = []ConferenceSourceOption{{"dblp", "DBLP", nil, "书目信息，无原始摘要；可能包含其他轨道，保留原 venue。当前服务器访问会触发反爬验证。"}}
		case "pmlr":
			sources = []ConferenceSourceOption{{"pmlr", "PMLR 论文集", []int{2025, 2024, 2023, 2022}, "正式卷索引与 RSS 摘要，核验论文完整集合。"}}
		case "neurips-proceedings":
			sources = []ConferenceSourceOption{{"neurips-proceedings", "NeurIPS 官方论文集", []int{2025, 2024, 2023, 2022}, "仅主会轨道；原始摘要从论文详情页分批补全。"}}
		case "openreview":
			sources = []ConferenceSourceOption{{"iclr-snapshot", "OpenReview 录用快照", []int{2027}, "2026-12-18 公开快照，仅含主会 Accept，排除条件录用。含摘要和投稿领域，不含作者。"}, {"iclr-proceedings", "ICLR 官方论文集", []int{2026, 2025, 2024}, "正式录用论文，摘要从详情页分批补全。"}, {"openreview", "OpenReview", nil, "只读取指定年份已录用的 Conference venue，保留作者与摘要。"}}
		}
		if id == "icse" || id == "fse" {
			sources = append([]ConferenceSourceOption{{"researchr", "官方 Research Papers", []int{2026}, "官网研究轨道录用列表，排除其他活动、保留作者单位；索引无原始摘要时留空。"}}, sources...)
		}
		if id == "ase" || id == "issta" {
			sources = append([]ConferenceSourceOption{{"researchr", "官方 Research Papers", []int{2025}, "官网研究轨道录用列表，替代当前不可用的 DBLP 通路；索引不提供原始摘要。"}}, sources...)
		}
		out = append(out, ConferenceOption{id, c.Name, c.Domain, sources})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
func ValidateConferenceSource(conf string, year int, provider string) ([]string, error) {
	if year < 2000 || year > time.Now().Year()+1 {
		return nil, fmt.Errorf("年份应为 2000 至 %d", time.Now().Year()+1)
	}
	for _, c := range ConferenceOptions() {
		if c.ID != conf {
			continue
		}
		for _, s := range c.Sources {
			if s.Provider != provider {
				continue
			}
			if len(s.Years) > 0 {
				found := false
				for _, y := range s.Years {
					found = found || y == year
				}
				if !found {
					return nil, fmt.Errorf("该来源尚未配置 %d 年的采集规则", year)
				}
			}
			return NewPaperSources()[provider].URLs(conf, year)
		}
	}
	return nil, fmt.Errorf("会议或采集来源无效")
}
