package pan115

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/SheltonZhu/115driver/pkg/driver"
)

type OfflineTask struct {
	InfoHash     string    `json:"info_hash"`
	Name         string    `json:"name"`
	Size         int64     `json:"size"`
	URL          string    `json:"url"`
	Status       int       `json:"status"`
	StatusText   string    `json:"status_text"`
	Percent      float64   `json:"percent"`
	Peers        int64     `json:"peers"`
	RateDownload float64   `json:"rate_download"`
	LeftTime     int64     `json:"left_time"`
	FileID       string    `json:"file_id,omitempty"`
	DirID        string    `json:"dir_id,omitempty"`
	AddedAt      time.Time `json:"added_at,omitempty"`
	UpdatedAt    time.Time `json:"updated_at,omitempty"`
}

type OfflineListResult struct {
	Tasks     []OfflineTask `json:"tasks"`
	Total     int64         `json:"total"`
	Count     int64         `json:"count"`
	Page      int64         `json:"page"`
	PageCount int64         `json:"page_count"`
	Quota     int64         `json:"quota"`
}

type OfflineProvider interface {
	ListOfflineTasks(ctx context.Context, page int64) (*OfflineListResult, error)
	AddOfflineTasks(ctx context.Context, uris []string, targetCID string) ([]string, error)
	DeleteOfflineTasks(ctx context.Context, hashes []string, deleteFiles bool) error
	ClearOfflineTasks(ctx context.Context, flag int64) error
}

var (
	magnetRE = regexp.MustCompile(`(?i)magnet:\?xt=urn:btih:[A-Za-z0-9]{32,40}[^\s"'<>]*`)
	ed2kRE   = regexp.MustCompile(`(?i)ed2k://\|file\|[^\s"'<>]+\|/`)
	directRE = regexp.MustCompile(`(?i)(?:https?|ftp)://[^\s"'<>]+`)
)

// ExtractOfflineLinks parses magnet and ed2k links (and optionally http/ftp links
// when allowHTTP is true) from arbitrary text, deduplicated while preserving order.
func ExtractOfflineLinks(text string, allowHTTP bool) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	for _, m := range magnetRE.FindAllString(text, -1) {
		add(m)
	}
	for _, m := range ed2kRE.FindAllString(text, -1) {
		add(m)
	}
	if allowHTTP {
		for _, line := range strings.Split(text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(strings.ToLower(line), "magnet:") || strings.HasPrefix(strings.ToLower(line), "ed2k:") {
				continue
			}
			for _, m := range directRE.FindAllString(line, -1) {
				lower := strings.ToLower(m)
				if strings.Contains(lower, "115.com/s/") || strings.Contains(lower, "115cdn.com/s/") || strings.Contains(lower, "anxia.com/s/") {
					continue
				}
				add(m)
			}
		}
	}
	return out
}

func offlineStatusText(status int) string {
	switch status {
	case 0:
		return "等待开始"
	case 1:
		return "下载中"
	case 2:
		return "已完成"
	case -1:
		return "下载失败"
	default:
		return fmt.Sprintf("状态 %d", status)
	}
}

func (p *DriverProvider) ListOfflineTasks(ctx context.Context, page int64) (*OfflineListResult, error) {
	c, _, err := p.current()
	if err != nil {
		return nil, err
	}
	if page < 1 {
		page = 1
	}
	var resp driver.OfflineTaskResp
	if err := runContext(ctx, func() error {
		var callErr error
		resp, callErr = c.ListOfflineTask(page)
		return callErr
	}); err != nil {
		return nil, err
	}
	tasks := make([]OfflineTask, 0, len(resp.Tasks))
	for _, item := range resp.Tasks {
		if item == nil {
			continue
		}
		t := OfflineTask{
			InfoHash:     item.InfoHash,
			Name:         item.Name,
			Size:         item.Size,
			URL:          item.Url,
			Status:       item.Status,
			StatusText:   offlineStatusText(item.Status),
			Percent:      item.Percent,
			Peers:        item.Peers,
			RateDownload: item.RateDownload,
			LeftTime:     item.LeftTime,
			FileID:       item.FileId,
			DirID:        item.DirId,
		}
		if item.AddTime > 0 {
			t.AddedAt = time.Unix(item.AddTime, 0).UTC()
		}
		if item.UpdateTime > 0 {
			t.UpdatedAt = time.Unix(item.UpdateTime, 0).UTC()
		}
		tasks = append(tasks, t)
	}
	return &OfflineListResult{
		Tasks:     tasks,
		Total:     resp.Total,
		Count:     resp.Count,
		Page:      resp.Page,
		PageCount: resp.PageCount,
		Quota:     resp.Quota,
	}, nil
}

func (p *DriverProvider) AddOfflineTasks(ctx context.Context, uris []string, targetCID string) ([]string, error) {
	c, _, err := p.current()
	if err != nil {
		return nil, err
	}
	if len(uris) == 0 {
		return nil, fmt.Errorf("请至少提供一条磁力、ED2K 或下载链接")
	}
	if err := p.beginMutation(ctx); err != nil {
		return nil, err
	}
	defer p.mutationMu.Unlock()
	var hashes []string
	if err := runContext(ctx, func() error {
		var callErr error
		hashes, callErr = c.AddOfflineTaskURIs(uris, strings.TrimSpace(targetCID))
		return callErr
	}); err != nil {
		return nil, err
	}
	return hashes, nil
}

func (p *DriverProvider) DeleteOfflineTasks(ctx context.Context, hashes []string, deleteFiles bool) error {
	c, _, err := p.current()
	if err != nil {
		return err
	}
	if len(hashes) == 0 {
		return fmt.Errorf("请选择要删除的离线任务")
	}
	if err := p.beginMutation(ctx); err != nil {
		return err
	}
	defer p.mutationMu.Unlock()
	return runContext(ctx, func() error {
		return c.DeleteOfflineTasks(hashes, deleteFiles)
	})
}

func (p *DriverProvider) ClearOfflineTasks(ctx context.Context, flag int64) error {
	c, _, err := p.current()
	if err != nil {
		return err
	}
	if err := p.beginMutation(ctx); err != nil {
		return err
	}
	defer p.mutationMu.Unlock()
	return runContext(ctx, func() error {
		return c.ClearOfflineTasks(flag)
	})
}
