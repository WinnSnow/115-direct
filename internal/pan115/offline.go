package pan115

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	m115 "github.com/SheltonZhu/115driver/pkg/crypto/m115"
	"github.com/SheltonZhu/115driver/pkg/driver"
)

var (
	offlineAddSSPEndpoint = "https://clouddownload.115.com/lixianssp/"
	offlineSpaceEndpoint  = "https://115.com/?ct=offline&ac=space"
	offlineAddWebEndpoint = "https://clouddownload.115.com/web/"
	offlineSSPAppVer      = "36.2.28"
	errOfflineTryWeb      = errors.New("offline ssp fallback to web")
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
	c, cookie, err := p.current()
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

	uid := extractUIDFromCookie(cookie)
	if uid == "" {
		if c.UserID > 0 {
			uid = strconv.FormatInt(c.UserID, 10)
		} else {
			var uErr error
			_ = runContext(ctx, func() error {
				info, err := c.GetUser()
				if err != nil {
					uErr = err
					return err
				}
				c.UserID = info.UserID
				uid = strconv.FormatInt(info.UserID, 10)
				return nil
			})
			if uid == "" && uErr != nil {
				return nil, fmt.Errorf("获取 115 用户 UID 失败: %w", uErr)
			}
		}
	}

	p.mu.RLock()
	hc := p.http
	p.mu.RUnlock()
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}

	cid := strings.TrimSpace(targetCID)
	hashes, err := p.addOfflineTasksSSP(ctx, hc, cookie, uid, uris, cid)
	if err != nil && errors.Is(err, errOfflineTryWeb) {
		return p.addOfflineTasksWeb(ctx, hc, cookie, uid, uris, cid)
	}
	return hashes, err
}

func extractUIDFromCookie(cookie string) string {
	for _, part := range strings.Split(cookie, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "UID") {
			uid := strings.TrimSpace(strings.SplitN(kv[1], "_", 2)[0])
			if uid != "" {
				return uid
			}
		}
	}
	return ""
}

func safeM115Decode(encoded string, key m115.Key) (out []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("m115 decode panic: %v", r)
		}
	}()
	return m115.Decode(encoded, key)
}

type offlineAddItem struct {
	State    *bool  `json:"state"`
	InfoHash string `json:"info_hash"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	ErrNo    int    `json:"errno"`
	ErrCode  int    `json:"errcode"`
	ErrorMsg string `json:"error_msg"`
	ErrMsg   string `json:"errmsg"`
}

func (p *DriverProvider) addOfflineTasksSSP(ctx context.Context, hc *http.Client, cookie, uid string, uris []string, targetCID string) ([]string, error) {
	params := map[string]string{
		"ac":      "add_task_urls",
		"app_ver": offlineSSPAppVer,
		"uid":     uid,
	}
	if targetCID != "" {
		params["wp_path_id"] = targetCID
	}
	for i, uri := range uris {
		params[fmt.Sprintf("url[%d]", i)] = uri
	}
	paramsBytes, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	key := m115.GenerateKey()
	encoded := m115.Encode(paramsBytes, key)
	form := url.Values{"data": {encoded}}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, offlineAddSSPEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 115disk/%s 115Browser/%s 115wangpan_android/%s", offlineSSPAppVer, offlineSSPAppVer, offlineSSPAppVer))

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		// Non-JSON response (e.g. "decode fail!") -> automatically fall back to Web API.
		return nil, fmt.Errorf("%w: HTTP %d %s", errOfflineTryWeb, resp.StatusCode, string(trimmed[:min(80, len(trimmed))]))
	}
	return parseOfflineAddResponse(trimmed, &key)
}

func (p *DriverProvider) addOfflineTasksWeb(ctx context.Context, hc *http.Client, cookie, uid string, uris []string, targetCID string) ([]string, error) {
	sep := "&"
	if !strings.Contains(offlineSpaceEndpoint, "?") {
		sep = "?"
	}
	spaceURL := fmt.Sprintf("%s%s_=%d", offlineSpaceEndpoint, sep, time.Now().UnixMilli())
	sReq, err := http.NewRequestWithContext(ctx, http.MethodGet, spaceURL, nil)
	if err != nil {
		return nil, err
	}
	sReq.Header.Set("Cookie", cookie)
	sReq.Header.Set("User-Agent", unifiedUA)
	sReq.Header.Set("Referer", "https://115.com/")

	sResp, err := hc.Do(sReq)
	if err != nil {
		return nil, fmt.Errorf("获取 115 离线签名失败: %w", err)
	}
	sRaw, _ := io.ReadAll(io.LimitReader(sResp.Body, 256<<10))
	sResp.Body.Close()

	var spaceDoc struct {
		Sign string             `json:"sign"`
		Time driver.StringInt64 `json:"time"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(sRaw), &spaceDoc); err != nil || strings.TrimSpace(spaceDoc.Sign) == "" {
		return nil, fmt.Errorf("获取 115 离线签名失败（HTTP %d）", sResp.StatusCode)
	}

	form := url.Values{
		"ac":   {"add_task_urls"},
		"uid":  {uid},
		"sign": {spaceDoc.Sign},
		"time": {strconv.FormatInt(int64(spaceDoc.Time), 10)},
	}
	if targetCID != "" {
		form.Set("wp_path_id", targetCID)
	}
	for i, uri := range uris {
		form.Set(fmt.Sprintf("url[%d]", i), uri)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, offlineAddWebEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", unifiedUA)
	req.Header.Set("Referer", "https://115.com/")

	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return nil, fmt.Errorf("115 离线接口返回异常（HTTP %d）: %s", resp.StatusCode, string(trimmed[:min(80, len(trimmed))]))
	}
	return parseOfflineAddResponse(trimmed, nil)
}

func parseOfflineAddResponse(raw []byte, decryptKey *m115.Key) ([]string, error) {
	var env struct {
		State    *bool            `json:"state"`
		ErrNo    int              `json:"errno"`
		ErrCode  int              `json:"errcode"`
		ErrorMsg string           `json:"error_msg"`
		ErrMsg   string           `json:"errmsg"`
		Data     json.RawMessage  `json:"data"`
		Result   []offlineAddItem `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("解析 115 离线响应失败: %w", err)
	}
	if env.State != nil && !*env.State {
		msg := strings.TrimSpace(env.ErrorMsg)
		if msg == "" {
			msg = strings.TrimSpace(env.ErrMsg)
		}
		code := env.ErrCode
		if code == 0 {
			code = env.ErrNo
		}
		if msg == "" {
			msg = fmt.Sprintf("115 拒绝离线任务 (code=%d)", code)
		} else if code != 0 {
			msg = fmt.Sprintf("%s (code=%d)", msg, code)
		}
		return nil, errors.New(msg)
	}

	items := env.Result
	if len(items) == 0 && len(env.Data) > 0 {
		dTrim := bytes.TrimSpace(env.Data)
		var decodedBytes []byte
		if len(dTrim) > 0 && dTrim[0] == '"' && decryptKey != nil {
			var encStr string
			if json.Unmarshal(dTrim, &encStr) == nil && encStr != "" {
				if plain, err := safeM115Decode(encStr, *decryptKey); err == nil {
					decodedBytes = bytes.TrimSpace(plain)
				}
			}
		} else if len(dTrim) > 0 && (dTrim[0] == '{' || dTrim[0] == '[') {
			decodedBytes = dTrim
		}
		if len(decodedBytes) > 0 {
			if decodedBytes[0] == '[' {
				_ = json.Unmarshal(decodedBytes, &items)
			} else {
				var inner struct {
					State    *bool            `json:"state"`
					ErrNo    int              `json:"errno"`
					ErrCode  int              `json:"errcode"`
					ErrorMsg string           `json:"error_msg"`
					ErrMsg   string           `json:"errmsg"`
					Result   []offlineAddItem `json:"result"`
				}
				if err := json.Unmarshal(decodedBytes, &inner); err == nil {
					if inner.State != nil && !*inner.State && len(inner.Result) == 0 {
						msg := strings.TrimSpace(inner.ErrorMsg)
						if msg == "" {
							msg = strings.TrimSpace(inner.ErrMsg)
						}
						code := inner.ErrCode
						if code == 0 {
							code = inner.ErrNo
						}
						if msg == "" {
							msg = fmt.Sprintf("115 离线任务失败 (code=%d)", code)
						}
						return nil, errors.New(msg)
					}
					items = inner.Result
				}
			}
		}
	}

	if len(items) == 0 {
		return []string{}, nil
	}
	hashes := make([]string, 0, len(items))
	var firstErr string
	okCount := 0
	for _, it := range items {
		code := it.ErrCode
		if code == 0 {
			code = it.ErrNo
		}
		failed := (it.State != nil && !*it.State) || (code != 0 && code != 10008 && it.InfoHash == "")
		if !failed && code == 10008 {
			// Task already exists in 115 offline list.
			if it.InfoHash != "" {
				hashes = append(hashes, it.InfoHash)
				okCount++
				continue
			}
			failed = true
		}
		if failed {
			if firstErr == "" {
				msg := strings.TrimSpace(it.ErrorMsg)
				if msg == "" {
					msg = strings.TrimSpace(it.ErrMsg)
				}
				if msg == "" {
					msg = fmt.Sprintf("离线任务提交被拒 (code=%d)", code)
				} else if code != 0 {
					msg = fmt.Sprintf("%s (code=%d)", msg, code)
				}
				firstErr = msg
			}
			continue
		}
		okCount++
		if it.InfoHash != "" {
			hashes = append(hashes, it.InfoHash)
		}
	}
	if okCount == 0 && firstErr != "" {
		return nil, errors.New(firstErr)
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
