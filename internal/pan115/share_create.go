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

	"github.com/SheltonZhu/115driver/pkg/driver"
)

var (
	shareSendEndpoint          = "https://webapi.115.com/share/send"
	shareUpdateEndpoint        = "https://webapi.115.com/share/updateshare"
	shareAllowProtocolEndpoint = "https://webapi.115.com/user/allow_protocol"
	shareRecvCodeRE            = regexp.MustCompile(`^[A-Za-z0-9]{4}$`)
)

type CreateShareOptions struct {
	Duration    int    `json:"duration"`               // 1 | 7 | 30 | -1 (永久); 0 = 115 default
	ReceiveCode string `json:"receive_code,omitempty"` // optional 4-char custom password
}

type CreatedShare struct {
	ShareCode     string `json:"share_code"`
	ReceiveCode   string `json:"receive_code"`
	ShareURL      string `json:"share_url"`
	ShareTitle    string `json:"share_title,omitempty"`
	ShareDuration int    `json:"share_duration"`
	FileCount     int    `json:"file_count,omitempty"`
	TotalSize     int64  `json:"total_size,omitempty"`
	Warning       string `json:"warning,omitempty"`
}

type ShareCreator interface {
	CreateShare(ctx context.Context, fileIDs []string, opts CreateShareOptions) (*CreatedShare, error)
}

type ShareProtocolAccepter interface {
	AcceptShareProtocol(ctx context.Context) error
}

// AcceptShareProtocol submits the user's explicit consent to the 115 Public Share Protocol
// (POST https://webapi.115.com/user/allow_protocol with action=pubshare).
func (p *DriverProvider) AcceptShareProtocol(ctx context.Context) error {
	_, cookie, err := p.current()
	if err != nil {
		return err
	}
	if err := p.beginMutation(ctx); err != nil {
		return err
	}
	defer p.mutationMu.Unlock()

	p.mu.RLock()
	hc := p.http
	p.mu.RUnlock()
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	form := url.Values{"action": {"pubshare"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shareAllowProtocolEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", unifiedUA)
	req.Header.Set("Referer", "https://115.com/")

	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("提交 115 分享协议确认失败: %w", err)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	resp.Body.Close()
	if err != nil {
		return err
	}
	var doc struct {
		State   bool   `json:"state"`
		ErrNo   int    `json:"errno"`
		Error   string `json:"error"`
		Message string `json:"message"`
		Msg     string `json:"msg"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &doc); err != nil {
		return fmt.Errorf("解析 115 协议确认响应失败（HTTP %d）: %w", resp.StatusCode, err)
	}
	if !doc.State {
		msg := strings.TrimSpace(doc.Error)
		if msg == "" {
			msg = strings.TrimSpace(doc.Message)
		}
		if msg == "" {
			msg = strings.TrimSpace(doc.Msg)
		}
		if msg == "" {
			msg = fmt.Sprintf("确认 115 分享协议失败 (errno=%d)", doc.ErrNo)
		}
		return errors.New(msg)
	}
	return nil
}

func (p *DriverProvider) CreateShare(ctx context.Context, fileIDs []string, opts CreateShareOptions) (*CreatedShare, error) {
	c, cookie, err := p.current()
	if err != nil {
		return nil, err
	}
	cleaned := make([]string, 0, len(fileIDs))
	seen := map[string]bool{}
	for _, raw := range fileIDs {
		id := strings.TrimSpace(raw)
		if id == "" || id == "0" || seen[id] {
			continue
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil, fmt.Errorf("请至少选择一个 115 云端文件或文件夹再生成分享链接")
	}

	customCode := strings.TrimSpace(opts.ReceiveCode)
	if customCode != "" && !shareRecvCodeRE.MatchString(customCode) {
		return nil, fmt.Errorf("自定义提取码须为 4 位英文字母或数字")
	}
	if opts.Duration != 0 && opts.Duration != -1 && (opts.Duration < 1 || opts.Duration > 365) {
		return nil, fmt.Errorf("分享有效期仅支持 1~365 天或 -1（永久）")
	}

	if err := p.beginMutation(ctx); err != nil {
		return nil, err
	}
	defer p.mutationMu.Unlock()

	uid := extractUIDFromCookie(cookie)
	if uid == "" && c.UserID > 0 {
		uid = strconv.FormatInt(c.UserID, 10)
	}

	p.mu.RLock()
	hc := p.http
	p.mu.RUnlock()
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}

	form := url.Values{
		"file_ids":    {strings.Join(cleaned, ",")},
		"ignore_warn": {"1"},
		"is_asc":      {"1"},
		"order":       {"file_name"},
	}
	if uid != "" {
		form.Set("user_id", uid)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, shareSendEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", unifiedUA)
	req.Header.Set("Referer", "https://115.com/")

	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 115 创建分享失败: %w", err)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	resp.Body.Close()
	if err != nil {
		return nil, err
	}
	var doc struct {
		State   bool   `json:"state"`
		ErrNo   int    `json:"errno"`
		ErrCode int    `json:"errcode"`
		Error   string `json:"error"`
		ErrMsg  string `json:"error_msg"`
		Data    struct {
			ShareCode     string             `json:"share_code"`
			ReceiveCode   string             `json:"receive_code"`
			ShareURL      string             `json:"share_url"`
			ShareTitle    string             `json:"share_title"`
			ShareDuration driver.StringInt64 `json:"share_duration"`
			FileCount     driver.StringInt64 `json:"file_count"`
			TotalSize     driver.StringInt64 `json:"total_size"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &doc); err != nil {
		return nil, fmt.Errorf("解析 115 分享响应失败（HTTP %d）: %w", resp.StatusCode, err)
	}
	if !doc.State || strings.TrimSpace(doc.Data.ShareCode) == "" {
		msg := strings.TrimSpace(doc.Error)
		if msg == "" {
			msg = strings.TrimSpace(doc.ErrMsg)
		}
		code := doc.ErrNo
		if code == 0 {
			code = doc.ErrCode
		}
		if code == 4100001 || strings.Contains(msg, "同意分享协议") {
			return nil, fmt.Errorf("需要先同意《115生活用户分享服务协议》(errno=4100001)")
		}
		if msg == "" {
			msg = fmt.Sprintf("115 创建分享失败 (errno=%d)", code)
		} else if code != 0 {
			msg = fmt.Sprintf("%s (errno=%d)", msg, code)
		}
		return nil, errors.New(msg)
	}

	out := &CreatedShare{
		ShareCode:     strings.TrimSpace(doc.Data.ShareCode),
		ReceiveCode:   strings.TrimSpace(doc.Data.ReceiveCode),
		ShareTitle:    strings.TrimSpace(doc.Data.ShareTitle),
		ShareDuration: int(doc.Data.ShareDuration),
		FileCount:     int(doc.Data.FileCount),
		TotalSize:     int64(doc.Data.TotalSize),
	}

	// Optionally apply custom duration (-1 permanent, 7d, 30d) or custom receive_code via /share/updateshare.
	needUpdate := (opts.Duration != 0 && opts.Duration != out.ShareDuration) || (customCode != "" && !strings.EqualFold(customCode, out.ReceiveCode))
	if needUpdate {
		uForm := url.Values{
			"share_code":         {out.ShareCode},
			"auto_fill_recvcode": {"1"},
		}
		if opts.Duration != 0 {
			uForm.Set("share_duration", strconv.Itoa(opts.Duration))
		}
		if customCode != "" {
			uForm.Set("receive_code", customCode)
			uForm.Set("is_custom_code", "1")
		}
		uReq, uErr := http.NewRequestWithContext(ctx, http.MethodPost, shareUpdateEndpoint, strings.NewReader(uForm.Encode()))
		if uErr == nil {
			uReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			uReq.Header.Set("Cookie", cookie)
			uReq.Header.Set("User-Agent", unifiedUA)
			uReq.Header.Set("Referer", "https://115.com/")
			if uResp, err := hc.Do(uReq); err == nil {
				uRaw, _ := io.ReadAll(io.LimitReader(uResp.Body, 256<<10))
				uResp.Body.Close()
				var uDoc struct {
					State  bool   `json:"state"`
					ErrNo  int    `json:"errno"`
					Error  string `json:"error"`
					ErrMsg string `json:"error_msg"`
				}
				if json.Unmarshal(bytes.TrimSpace(uRaw), &uDoc) == nil && uDoc.State {
					if opts.Duration != 0 {
						out.ShareDuration = opts.Duration
					}
					if customCode != "" {
						out.ReceiveCode = customCode
					}
				} else {
					reason := strings.TrimSpace(uDoc.Error)
					if reason == "" {
						reason = strings.TrimSpace(uDoc.ErrMsg)
					}
					if reason == "" {
						reason = fmt.Sprintf("errno=%d", uDoc.ErrNo)
					}
					out.Warning = fmt.Sprintf("分享已创建，但更新有效期/提取码未生效（%s），当前按 115 默认配置生效", reason)
				}
			}
		}
	}

	out.ShareURL = "https://115cdn.com/s/" + out.ShareCode
	if out.ReceiveCode != "" {
		out.ShareURL += "?password=" + url.QueryEscape(out.ReceiveCode)
	}
	return out, nil
}
