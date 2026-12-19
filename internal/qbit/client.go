package qbit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"
)

type TorrentInfo struct {
	Hash         string  `json:"hash"`
	Name         string  `json:"name"`
	State        string  `json:"state"`
	Progress     float64 `json:"progress"`
	Size         int64   `json:"size"`
	TotalSize    int64   `json:"total_size"`
	AmountLeft   int64   `json:"amount_left"`
	DlSpeed      int64   `json:"dlspeed"`
	UpSpeed      int64   `json:"upspeed"`
	Ratio        float64 `json:"ratio"`
	SavePath     string  `json:"save_path"`
	ContentPath  string  `json:"content_path"`
	Category     string  `json:"category"`
	Tags         string  `json:"tags"`
	AddedOn      int64   `json:"added_on"`
	CompletionOn int64   `json:"completion_on"`
}

func (t TorrentInfo) HasTag(tag string) bool {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return false
	}
	for _, part := range strings.Split(t.Tags, ",") {
		if strings.EqualFold(strings.TrimSpace(part), tag) {
			return true
		}
	}
	return false
}

type Client struct {
	baseURL  string
	username string
	password string
	http     *http.Client

	mu       sync.Mutex
	loggedIn bool
}

func NewClient(baseURL, username, password string, baseTransport http.RoundTripper) *Client {
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{
		Jar:     jar,
		Timeout: 20 * time.Second,
	}
	if baseTransport != nil {
		hc.Transport = baseTransport
	}
	return &Client{
		baseURL:  strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		username: strings.TrimSpace(username),
		password: password,
		http:     hc,
	}
}

func (c *Client) applyHeaders(req *http.Request) {
	req.Header.Set("Referer", c.baseURL+"/")
	req.Header.Set("Origin", c.baseURL)
}

func (c *Client) Login(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loginLocked(ctx)
}

func (c *Client) loginLocked(ctx context.Context) error {
	if c.baseURL == "" {
		return fmt.Errorf("未配置 qBittorrent 地址")
	}
	form := url.Values{
		"username": {c.username},
		"password": {c.password},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	c.applyHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := strings.TrimSpace(string(raw))

	// qBittorrent 4.x–5.2 returns 200 "Ok.", while qBittorrent 5.3+ returns 204 No Content with QBT_SID_* cookie.
	if resp.StatusCode == http.StatusNoContent {
		c.loggedIn = true
		return nil
	}
	if resp.StatusCode == http.StatusOK {
		if strings.EqualFold(body, "Fails.") {
			c.loggedIn = false
			return fmt.Errorf("qBittorrent 用户名或密码错误")
		}
		if strings.EqualFold(body, "Ok.") || body == "" {
			c.loggedIn = true
			return nil
		}
	}
	if resp.StatusCode == http.StatusForbidden {
		c.loggedIn = false
		return fmt.Errorf("qBittorrent 拒绝登录（IP 暂时被封禁或 CSRF 拦截，HTTP 403）")
	}
	c.loggedIn = false
	return fmt.Errorf("qBittorrent 登录失败（HTTP %d: %s）", resp.StatusCode, body)
}

func (c *Client) doAuthed(ctx context.Context, buildReq func() (*http.Request, error)) (*http.Response, error) {
	c.mu.Lock()
	needLogin := !c.loggedIn
	c.mu.Unlock()
	if needLogin {
		if err := c.Login(ctx); err != nil {
			return nil, err
		}
	}

	req, err := buildReq()
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusForbidden {
		return resp, nil
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()

	// Session expired -> re-login once and retry.
	if err := c.Login(ctx); err != nil {
		return nil, err
	}
	req2, err := buildReq()
	if err != nil {
		return nil, err
	}
	c.applyHeaders(req2)
	return c.http.Do(req2)
}

func (c *Client) Version(ctx context.Context) (string, error) {
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/v2/app/version", nil)
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("获取 qBittorrent 版本失败（HTTP %d）", resp.StatusCode)
	}
	return strings.TrimSpace(string(raw)), nil
}

func (c *Client) EnsureTagAndCategory(ctx context.Context, tag, category string) error {
	if tag = strings.TrimSpace(tag); tag != "" {
		resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
			form := url.Values{"tags": {tag}}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/createTags", strings.NewReader(form.Encode()))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return req, nil
		})
		if err != nil {
			return fmt.Errorf("创建 qB 标签失败: %w", err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
	}
	if category = strings.TrimSpace(category); category != "" {
		resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
			form := url.Values{"category": {category}, "savePath": {""}}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/createCategory", strings.NewReader(form.Encode()))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return req, nil
		})
		if err != nil {
			return fmt.Errorf("创建 qB 分类失败: %w", err)
		}
		// 409 Conflict means the category already exists — safe to ignore.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
	}
	return nil
}

func (c *Client) AddTorrentURL(ctx context.Context, uri, tag, category, savePath string) error {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return fmt.Errorf("下载地址为空")
	}
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("urls", uri)
		if strings.TrimSpace(tag) != "" {
			_ = w.WriteField("tags", strings.TrimSpace(tag))
		}
		if strings.TrimSpace(category) != "" {
			_ = w.WriteField("category", strings.TrimSpace(category))
		}
		if strings.TrimSpace(savePath) != "" {
			_ = w.WriteField("savepath", strings.TrimSpace(savePath))
		}
		_ = w.Close()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/add", bytes.NewReader(buf.Bytes()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("提交磁力到 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := strings.TrimSpace(string(raw))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("qBittorrent 拒绝任务（HTTP %d: %s）", resp.StatusCode, body)
	}
	if strings.EqualFold(body, "Fails.") {
		return fmt.Errorf("qBittorrent 添加任务失败")
	}
	return nil
}

func (c *Client) AddTorrentFile(ctx context.Context, filename string, data []byte, tag, category, savePath string) error {
	if len(data) == 0 {
		return fmt.Errorf("种子文件内容为空")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "task.torrent"
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".torrent") {
		filename += ".torrent"
	}
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("torrents", filename)
		if err != nil {
			return nil, err
		}
		if _, err := part.Write(data); err != nil {
			return nil, err
		}
		if strings.TrimSpace(tag) != "" {
			_ = w.WriteField("tags", strings.TrimSpace(tag))
		}
		if strings.TrimSpace(category) != "" {
			_ = w.WriteField("category", strings.TrimSpace(category))
		}
		if strings.TrimSpace(savePath) != "" {
			_ = w.WriteField("savepath", strings.TrimSpace(savePath))
		}
		_ = w.Close()
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/add", bytes.NewReader(buf.Bytes()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", w.FormDataContentType())
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("上传种子到 qBittorrent 失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	body := strings.TrimSpace(string(raw))
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("qBittorrent 拒绝种子文件（HTTP %d: %s）", resp.StatusCode, body)
	}
	if strings.EqualFold(body, "Fails.") {
		return fmt.Errorf("qBittorrent 添加种子失败")
	}
	return nil
}

func (c *Client) ListTorrents(ctx context.Context, tag string) ([]TorrentInfo, error) {
	endpoint := c.baseURL + "/api/v2/torrents/info"
	if strings.TrimSpace(tag) != "" {
		endpoint += "?tag=" + url.QueryEscape(strings.TrimSpace(tag))
	}
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	})
	if err != nil {
		return nil, fmt.Errorf("拉取 qBittorrent 任务列表失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("拉取 qBittorrent 任务列表失败（HTTP %d）", resp.StatusCode)
	}
	var items []TorrentInfo
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("解析 qBittorrent 任务列表失败: %w", err)
	}
	for i := range items {
		items[i].Hash = strings.ToLower(strings.TrimSpace(items[i].Hash))
	}
	return items, nil
}

func (c *Client) AddTags(ctx context.Context, hashes []string, tags string) error {
	if len(hashes) == 0 || strings.TrimSpace(tags) == "" {
		return nil
	}
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		form := url.Values{
			"hashes": {strings.Join(hashes, "|")},
			"tags":   {strings.TrimSpace(tags)},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/addTags", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req, nil
	})
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("设置 qB 标签失败（HTTP %d）", resp.StatusCode)
	}
	return nil
}

func (c *Client) DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error {
	if len(hashes) == 0 {
		return nil
	}
	del := "false"
	if deleteFiles {
		del = "true"
	}
	resp, err := c.doAuthed(ctx, func() (*http.Request, error) {
		form := url.Values{
			"hashes":      {strings.Join(hashes, "|")},
			"deleteFiles": {del},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/torrents/delete", strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return req, nil
	})
	if err != nil {
		return fmt.Errorf("删除 qBittorrent 任务失败: %w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("删除 qBittorrent 任务失败（HTTP %d）", resp.StatusCode)
	}
	return nil
}
