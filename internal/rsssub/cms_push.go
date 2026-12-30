package rsssub

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/wecom"
)

type CMSPushHealth struct {
	OK           bool   `json:"ok"`
	Mode         string `json:"mode,omitempty"`
	URL          string `json:"url"`
	StatusCode   int    `json:"status_code,omitempty"`
	LatencyMs    int64  `json:"latency_ms,omitempty"`
	TotalRecords int    `json:"total_records,omitempty"`
	Message      string `json:"message,omitempty"`
	Error        string `json:"error,omitempty"`
}

type CMSPushItem struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Kind  string `json:"kind,omitempty"`
}

type CMSPushItemResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	OK      bool   `json:"ok"`
	Status  string `json:"status,omitempty"` // submitted | success | skipped | failed
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
	// A timeout or gateway error can occur after delivery. Verify before retrying.
	uncertain bool
}

type CMSPushSummary struct {
	OK        bool                `json:"ok"`
	Mode      string              `json:"mode,omitempty"`
	Submitted int                 `json:"submitted"`
	Failed    int                 `json:"failed"`
	Results   []CMSPushItemResult `json:"results"`
}

var cmsAlreadyExistsRE = regexp.MustCompile(`已经转存过|已转存过|重复|无需重复|文件已接收|已接收`)

func randomNonce() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	v := 10000000 + (binary.BigEndian.Uint32(b[:]) % 89999999)
	return strconv.FormatUint(uint64(v), 10)
}

func resolveCMSListURL(forwardOrBase string) string {
	u, err := url.Parse(strings.TrimSpace(forwardOrBase))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + "/api/share_down/list"
}

func extractShareID(rawURL string) (shareID, code string) {
	_, key, pwd := Normalize115Share(rawURL, "", "")
	if strings.HasPrefix(key, "115:") {
		return strings.TrimPrefix(key, "115:"), pwd
	}
	return "", ""
}

// CheckCMSPushConfig checks connectivity and local key format without
// submitting a transfer or claiming that CMS write access was verified.
func CheckCMSPushConfig(ctx context.Context, client *http.Client, cfg ExternalSourcesConfig) CMSPushHealth {
	mode := cfg.EffectiveCMSMode()
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	if mode == "wecom_forward" {
		fwd := strings.TrimSpace(cfg.CMSForwardURL)
		if fwd == "" {
			return CMSPushHealth{OK: false, Mode: mode, Error: "未配置 CMS 企微转发地址（FORWARD_URL）"}
		}
		if _, err := validateCustomRSSURL(fwd); err != nil {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, Error: "CMS 转发地址须为有效的 http:// 或 https:// 地址"}
		}
		if strings.TrimSpace(cfg.CMSWeComCorpID) == "" || strings.TrimSpace(cfg.CMSWeComToken) == "" || strings.TrimSpace(cfg.CMSWeComAESKey) == "" {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, Error: "企微转发参数不完整，请填写 CorpID、Token 与 43 位 EncodingAESKey"}
		}
		if _, err := wecom.Encrypt(cfg.CMSWeComAESKey, cfg.CMSWeComCorpID, []byte("<xml><Content>probe</Content></xml>")); err != nil {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, Error: "EncodingAESKey 格式无效（须为 43 位 Base64 密钥）"}
		}

		listURL := resolveCMSListURL(fwd)
		probeURL := listURL + "?page=1&page_size=1"
		started := time.Now()
		probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, probeURL, nil)
		if err != nil {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, Error: err.Error()}
		}
		req.Header.Set("User-Agent", "115-direct/2.0")
		resp, err := client.Do(req)
		if err != nil {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, Error: err.Error()}
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
		resp.Body.Close()
		elapsed := time.Since(started).Milliseconds()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, StatusCode: resp.StatusCode, LatencyMs: elapsed, Error: fmt.Sprintf("CMS 回执接口返回 HTTP %d", resp.StatusCode)}
		}
		var listDoc struct {
			Total int               `json:"total"`
			Code  int               `json:"code"`
			Data  []json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &listDoc); err != nil || listDoc.Data == nil || (listDoc.Code != 0 && listDoc.Code != 200) {
			return CMSPushHealth{OK: false, Mode: mode, URL: fwd, StatusCode: resp.StatusCode, LatencyMs: elapsed, Error: "CMS 回执接口响应异常，请检查转发地址及访问权限"}
		}
		msg := fmt.Sprintf("CMS 回执接口可达（HTTP %d · %d ms）", resp.StatusCode, elapsed)
		if listDoc.Total > 0 {
			msg = fmt.Sprintf("CMS 回执接口可达 · 已有 %d 条转存记录（%d ms）", listDoc.Total, elapsed)
		}
		msg += "，未提交转存或验证写入权限"
		return CMSPushHealth{
			OK:           true,
			Mode:         mode,
			URL:          fwd,
			StatusCode:   resp.StatusCode,
			LatencyMs:    elapsed,
			TotalRecords: listDoc.Total,
			Message:      msg,
		}
	}

	return CheckCMSPush(ctx, client, cfg.CMSURL, cfg.CMSToken)
}

// CheckCMSPush verifies reachability of a Cloud Media Sync (CMS) Open API backend without mutating state.
func CheckCMSPush(ctx context.Context, client *http.Client, baseURL, token string) CMSPushHealth {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return CMSPushHealth{OK: false, Mode: "open_api", Error: "未配置 CMS 服务地址"}
	}
	if _, err := validateCustomRSSURL(base); err != nil {
		return CMSPushHealth{OK: false, Mode: "open_api", URL: base, Error: "CMS 服务地址须为有效的 http:// 或 https:// 地址"}
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	started := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, base+"/", nil)
	if err != nil {
		return CMSPushHealth{OK: false, Mode: "open_api", URL: base, Error: err.Error()}
	}
	req.Header.Set("User-Agent", "115-direct/2.0")
	resp, err := client.Do(req)
	if err != nil {
		return CMSPushHealth{OK: false, Mode: "open_api", URL: base, Error: err.Error()}
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()

	elapsed := time.Since(started).Milliseconds()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return CMSPushHealth{OK: false, Mode: "open_api", URL: base, StatusCode: resp.StatusCode, LatencyMs: elapsed, Error: fmt.Sprintf("CMS 首页返回 HTTP %d", resp.StatusCode)}
	}
	msg := fmt.Sprintf("CMS 服务可达（HTTP %d · %d ms），未提交转存或验证写入权限", resp.StatusCode, elapsed)
	if strings.TrimSpace(token) == "" {
		msg += "，请确认已填写 CMS_API_TOKEN"
	}
	return CMSPushHealth{
		OK:         true,
		Mode:       "open_api",
		URL:        base,
		StatusCode: resp.StatusCode,
		LatencyMs:  elapsed,
		Message:    msg,
	}
}

// PushItemsToCMSConfig dispatches items to CMS using the configured transport mode
// ("wecom_forward" compatible with V2 /api/wx/message or "open_api" /api/cloud/add_share_down_by_token).
func PushItemsToCMSConfig(ctx context.Context, client *http.Client, cfg ExternalSourcesConfig, items []CMSPushItem) (CMSPushSummary, error) {
	return pushItemsToCMSConfig(ctx, client, cfg, items, true)
}

func pushItemsToCMSConfig(ctx context.Context, client *http.Client, cfg ExternalSourcesConfig, items []CMSPushItem, checkReceipt bool) (CMSPushSummary, error) {
	if cfg.EffectiveCMSMode() == "wecom_forward" {
		return pushItemsViaWeComForward(ctx, client, cfg.CMSForwardURL, cfg.CMSWeComCorpID, cfg.CMSWeComToken, cfg.CMSWeComAESKey, items, checkReceipt)
	}
	return PushItemsToCMS(ctx, client, cfg.CMSURL, cfg.CMSToken, items)
}

// PushItemsViaWeComForward mirrors V2's transfer/wecom_cms.py:
// encrypts a WeCom text XML message with AES-256-CBC + SHA1 signature and POSTs it directly
// to CMS's WeCom endpoint (e.g. http://<cms>:9527/api/wx/message?source=wx), then optionally
// checks /api/share_down/list for an immediate transfer receipt.
func PushItemsViaWeComForward(ctx context.Context, client *http.Client, forwardURL, corpID, token, aesKey string, items []CMSPushItem) (CMSPushSummary, error) {
	return pushItemsViaWeComForward(ctx, client, forwardURL, corpID, token, aesKey, items, true)
}

func pushItemsViaWeComForward(ctx context.Context, client *http.Client, forwardURL, corpID, token, aesKey string, items []CMSPushItem, checkReceipt bool) (CMSPushSummary, error) {
	fwd := strings.TrimSpace(forwardURL)
	corp := strings.TrimSpace(corpID)
	tok := strings.TrimSpace(token)
	aesK := strings.TrimSpace(aesKey)
	if fwd == "" || corp == "" || tok == "" || aesK == "" {
		return CMSPushSummary{}, fmt.Errorf("CMS 企微加密转发配置不完整，请先填写转发地址、CorpID、Token 与 EncodingAESKey")
	}
	if len(items) == 0 {
		return CMSPushSummary{}, fmt.Errorf("请至少选择一条要转存到 CMS 的资源")
	}
	if len(items) > 20 {
		return CMSPushSummary{}, fmt.Errorf("单次最多推送 20 条资源到 CMS")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	summary := CMSPushSummary{
		Mode:    "wecom_forward",
		Results: make([]CMSPushItemResult, 0, len(items)),
	}
	sep := "?"
	if strings.Contains(fwd, "?") {
		sep = "&"
	}

	submittedIndices := make([]int, 0, len(items))
	for _, it := range items {
		rawURL := strings.TrimSpace(it.URL)
		if rawURL == "" {
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:  it.Title,
				OK:     false,
				Status: "failed",
				Error:  "缺少有效的 115 分享链接或磁力链接",
			})
			continue
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := randomNonce()
		plainXML := fmt.Sprintf(
			"<xml><ToUserName><![CDATA[%s]]></ToUserName><FromUserName><![CDATA[115_direct]]></FromUserName><CreateTime>%s</CreateTime><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[%s]]></Content></xml>",
			corp, ts, rawURL,
		)
		encB64, err := wecom.Encrypt(aesK, corp, []byte(plainXML))
		if err != nil {
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:  it.Title,
				URL:    rawURL,
				OK:     false,
				Status: "failed",
				Error:  "企微 XML 加密失败：" + err.Error(),
			})
			continue
		}
		sig := wecom.Signature(tok, ts, nonce, encB64)
		targetURL := fmt.Sprintf("%s%smsg_signature=%s&timestamp=%s&nonce=%s", fwd, sep, url.QueryEscape(sig), url.QueryEscape(ts), url.QueryEscape(nonce))
		bodyXML := fmt.Sprintf("<xml><ToUserName><![CDATA[%s]]></ToUserName><Encrypt><![CDATA[%s]]></Encrypt></xml>", corp, encB64)

		reqCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, strings.NewReader(bodyXML))
		if err != nil {
			cancel()
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{Title: it.Title, URL: rawURL, OK: false, Status: "failed", Error: err.Error()})
			continue
		}
		req.Header.Set("Content-Type", "application/xml")
		req.Header.Set("User-Agent", "115-direct/2.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{Title: it.Title, URL: rawURL, OK: false, Status: "failed", Error: err.Error(), uncertain: true})
			continue
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
		resp.Body.Close()
		cancel()

		respText := strings.TrimSpace(string(respBytes))
		if resp.StatusCode >= 400 {
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:     it.Title,
				URL:       rawURL,
				OK:        false,
				Status:    "failed",
				Error:     fmt.Sprintf("CMS 转发接口返回 HTTP %d", resp.StatusCode),
				uncertain: resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout,
			})
			continue
		}
		if strings.Contains(respText, "转存失败") || strings.Contains(respText, "失败") {
			if cmsAlreadyExistsRE.MatchString(respText) {
				summary.Submitted++
				summary.Results = append(summary.Results, CMSPushItemResult{
					Title:   it.Title,
					URL:     rawURL,
					OK:      true,
					Status:  "skipped",
					Message: "CMS 提示已存在该资源（已跳过）",
				})
				continue
			}
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:  it.Title,
				URL:    rawURL,
				OK:     false,
				Status: "failed",
				Error:  respText,
			})
			continue
		}
		summary.Submitted++
		submittedIndices = append(submittedIndices, len(summary.Results))
		summary.Results = append(summary.Results, CMSPushItemResult{
			Title:   it.Title,
			URL:     rawURL,
			OK:      true,
			Status:  "submitted",
			Message: "已加密推送至 CMS 转存队列",
		})
	}

	// Best-effort quick receipt check via CMS /api/share_down/list (non-blocking if unavailable).
	if checkReceipt && len(submittedIndices) > 0 && len(submittedIndices) <= 5 {
		if listURL := resolveCMSListURL(fwd); listURL != "" {
			enrichCMSReceipts(ctx, client, listURL, &summary, submittedIndices)
		}
	}

	summary.OK = summary.Submitted > 0 && summary.Failed == 0
	return summary, nil
}

type cmsShareDownRecord struct {
	ShareID   string `json:"share_id"`
	SharePwd  string `json:"share_pwd"`
	ShareName string `json:"share_name"`
	FName     string `json:"f_name"`
	Status    int    `json:"status"`
	Remark    string `json:"remark"`
}

func enrichCMSReceipts(ctx context.Context, client *http.Client, listURL string, summary *CMSPushSummary, indices []int) {
	// Wait briefly for CMS to record the transfer (typically < 1.2s for 115 share links).
	select {
	case <-time.After(1200 * time.Millisecond):
	case <-ctx.Done():
		return
	}
	readCMSReceipts(ctx, client, listURL, summary, indices)
}

// readCMSReceipts is also used for delayed, read-only reconciliation.
func readCMSReceipts(ctx context.Context, client *http.Client, listURL string, summary *CMSPushSummary, indices []int) {
	pollCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pollCtx, http.MethodGet, listURL+"?page=1&page_size=20", nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return
	}
	var doc struct {
		Code int                  `json:"code"`
		Data []cmsShareDownRecord `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&doc) != nil || (doc.Code != 0 && doc.Code != 200) || len(doc.Data) == 0 {
		return
	}
	for _, idx := range indices {
		res := &summary.Results[idx]
		sid, spwd := extractShareID(res.URL)
		if sid == "" {
			continue
		}
		var match *cmsShareDownRecord
		for i := range doc.Data {
			rec := &doc.Data[i]
			if !strings.EqualFold(strings.TrimSpace(rec.ShareID), sid) {
				continue
			}
			password := strings.TrimSpace(rec.SharePwd)
			if spwd != "" && password != "" && !strings.EqualFold(password, spwd) {
				continue
			}
			if spwd != "" && password != "" {
				match = rec
				break
			}
			if match == nil {
				match = rec
			}
		}
		if match == nil {
			continue
		}
		name := strings.TrimSpace(nonEmpty(match.ShareName, match.FName))
		remark := strings.TrimSpace(match.Remark)
		switch match.Status {
		case 1:
			res.Status = "success"
			if name != "" {
				res.Message = "CMS 转存成功：" + name
			} else {
				res.Message = "CMS 转存成功"
			}
		case 2:
			if cmsAlreadyExistsRE.MatchString(remark) {
				res.Status = "skipped"
				res.Message = "CMS 已存在该资源：" + nonEmpty(remark, name)
			} else {
				res.Status = "failed"
				res.OK = false
				res.Error = "CMS 回执失败：" + nonEmpty(remark, "转存未成功")
				res.Message = ""
				if summary.Submitted > 0 {
					summary.Submitted--
				}
				summary.Failed++
			}
		}
	}
}

// PushItemsToCMS submits 115 share links or magnet links to Cloud Media Sync via its official Open API:
// POST <CMS_URL>/api/cloud/add_share_down_by_token  {"url": "...", "token": "..."}
func PushItemsToCMS(ctx context.Context, client *http.Client, baseURL, token string, items []CMSPushItem) (CMSPushSummary, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return CMSPushSummary{}, fmt.Errorf("未配置 CMS 服务地址，请先在「PanSou / TG / CMS 配置」中填写")
	}
	tok := strings.TrimSpace(token)
	if tok == "" {
		return CMSPushSummary{}, fmt.Errorf("未配置 CMS_API_TOKEN，请填写 CMS 启动环境变量 CMS_API_TOKEN 的值（默认 cloud_media_sync）")
	}
	if len(items) == 0 {
		return CMSPushSummary{}, fmt.Errorf("请至少选择一条要转存到 CMS 的资源")
	}
	if len(items) > 20 {
		return CMSPushSummary{}, fmt.Errorf("单次最多推送 20 条资源到 CMS")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	endpoint := base + "/api/cloud/add_share_down_by_token"
	summary := CMSPushSummary{
		Mode:    "open_api",
		Results: make([]CMSPushItemResult, 0, len(items)),
	}

	for _, it := range items {
		rawURL := strings.TrimSpace(it.URL)
		if rawURL == "" {
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:  it.Title,
				OK:     false,
				Status: "failed",
				Error:  "缺少有效的 115 分享链接或磁力链接",
			})
			continue
		}
		payload, _ := json.Marshal(map[string]string{
			"url":   rawURL,
			"token": tok,
		})
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			cancel()
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{Title: it.Title, URL: rawURL, OK: false, Status: "failed", Error: err.Error()})
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "115-direct/2.0")
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{Title: it.Title, URL: rawURL, OK: false, Status: "failed", Error: err.Error(), uncertain: true})
			continue
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		resp.Body.Close()
		cancel()

		var res struct {
			Code    *int   `json:"code"`
			Msg     string `json:"msg"`
			Message string `json:"message"`
			Detail  string `json:"detail"`
		}
		validJSON := json.Unmarshal(bodyBytes, &res) == nil
		msg := strings.TrimSpace(nonEmpty(res.Msg, nonEmpty(res.Message, res.Detail)))
		httpOK := resp.StatusCode >= 200 && resp.StatusCode < 300
		codeOK := res.Code == nil || *res.Code == 200 || *res.Code == 0
		if httpOK && validJSON && codeOK {
			if msg == "" {
				msg = "已提交至 CMS 转存队列"
			}
			summary.Submitted++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:   it.Title,
				URL:     rawURL,
				OK:      true,
				Status:  "submitted",
				Message: msg,
			})
		} else {
			errText := msg
			if errText == "" {
				errText = fmt.Sprintf("CMS 返回 HTTP %d", resp.StatusCode)
			} else if res.Code != nil && *res.Code != 200 && *res.Code != 0 {
				errText = fmt.Sprintf("CMS 错误(%d)：%s", *res.Code, errText)
			}
			summary.Failed++
			summary.Results = append(summary.Results, CMSPushItemResult{
				Title:     it.Title,
				URL:       rawURL,
				OK:        false,
				Status:    "failed",
				Error:     errText,
				uncertain: (httpOK && !validJSON) || resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout,
			})
		}
	}
	summary.OK = summary.Submitted > 0 && summary.Failed == 0
	return summary, nil
}
