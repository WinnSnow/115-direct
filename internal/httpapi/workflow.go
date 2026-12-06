package httpapi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/local/115-direct/internal/netproxy"
	"github.com/local/115-direct/internal/organize"
	"github.com/local/115-direct/internal/store"
)

func (s *Server) mediaLinks(w http.ResponseWriter, r *http.Request) {
	media, err := s.Store.ListMedia(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	links, err := s.Store.ListLinks(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"media": media, "links": links})
}
func (s *Server) organizePreview(w http.ResponseWriter, r *http.Request) {
	var req organize.OrganizeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.Jobs.Preview(r.Context(), req)
	if err != nil {
		writeError(w, 400, "preview_failed", err.Error())
		return
	}
	writeJSON(w, 200, p)
}
func (s *Server) organizeExecute(w http.ResponseWriter, r *http.Request) {
	var req organize.OrganizeRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	j, err := s.Jobs.SubmitPlan(r.Context(), req)
	if err != nil {
		writeError(w, 400, "organize_failed", err.Error())
		return
	}
	writeJSON(w, 202, j)
}
func (s *Server) correctionPreview(w http.ResponseWriter, r *http.Request) {
	var req organize.CorrectionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.Jobs.PreviewCorrection(r.Context(), req)
	if err != nil {
		writeError(w, 400, "correction_preview_failed", err.Error())
		return
	}
	writeJSON(w, 200, p)
}
func (s *Server) correctionExecute(w http.ResponseWriter, r *http.Request) {
	var req organize.CorrectionRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	j, err := s.Jobs.SubmitCorrection(r.Context(), req)
	if err != nil {
		writeError(w, 400, "correction_failed", err.Error())
		return
	}
	writeJSON(w, 202, map[string]any{"ok": true, "job": j})
}
func (s *Server) templatePreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Template string            `json:"template"`
		Values   map[string]string `json:"values"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	path, err := organize.RenderTemplate(req.Template, req.Values)
	if err != nil {
		writeError(w, 400, "invalid_template", err.Error())
		return
	}
	writeJSON(w, 200, map[string]string{"path": path})
}
func (s *Server) organizationDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, organize.DefaultOptions())
}
func (s *Server) deletionPreview(w http.ResponseWriter, r *http.Request) {
	p, err := s.Jobs.PreviewDelete(r.Context(), urlParam(r, "id"))
	if err != nil {
		writeError(w, 400, "delete_preview_failed", err.Error())
		return
	}
	writeJSON(w, 200, p)
}
func (s *Server) deleteMedia(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Digest string `json:"digest"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if err := s.Jobs.Delete(r.Context(), urlParam(r, "id"), req.Digest); err != nil {
		writeError(w, 400, "delete_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) restoreMedia(w http.ResponseWriter, r *http.Request) {
	if err := s.Jobs.Restore(r.Context(), urlParam(r, "id")); err != nil {
		writeError(w, 400, "restore_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) deletionReviews(w http.ResponseWriter, r *http.Request) {
	items, err := s.Store.Reviews(r.Context())
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (s *Server) resolveReview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != "moved" && req.Status != "ignored" {
		writeError(w, 400, "invalid_status", "明确删除请使用删除预览")
		return
	}
	if err := s.Store.ResolveReviewStrict(r.Context(), urlParam(r, "id"), req.Status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "待审核记录不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
type executionView struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"`
	KindLabel    string    `json:"kind_label"`
	Status       string    `json:"status"`
	Title        string    `json:"title,omitempty"`
	Item         string    `json:"item,omitempty"`
	TargetPath   string    `json:"target_path,omitempty"`
	Source       string    `json:"source,omitempty"`
	Error        string    `json:"error"`
	ErrorSummary string    `json:"error_summary,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

var seasonDirPattern = regexp.MustCompile(`(?i)^season\s*\d+$|^specials$|^s\d{1,2}$`)

func inferMediaTitleFromPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" {
		return ""
	}
	dir := p
	ext := strings.ToLower(filepath.Ext(dir))
	if ext != "" && len(ext) <= 6 {
		dir = filepath.Dir(dir)
	}
	parts := strings.Split(strings.Trim(dir, "/"), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		seg := strings.TrimSpace(parts[i])
		if seg == "" || seg == "." || seasonDirPattern.MatchString(seg) {
			continue
		}
		if seg == "115-strm" || seg == "115-pending" || seg == "电影" || seg == "电视剧" || seg == "国漫" || seg == "欧美电影" || seg == "国产剧" {
			continue
		}
		return seg
	}
	return filepath.Base(p)
}

func kindLabelCN(kind string) string {
	switch kind {
	case "image":
		return "图片刮削"
	case "asset":
		return "元数据写入"
	case "organize":
		return "媒体整理"
	case "upload_archive":
		return "上传归档"
	case "delete":
		return "媒体删除"
	case "file":
		return "目录操作"
	case "share_receive":
		return "分享接收"
	default:
		return kind
	}
}

func describeArtifactName(dir, name string) string {
	lower := strings.ToLower(name)
	baseDir := filepath.Base(dir)
	seasonPrefix := ""
	if seasonDirPattern.MatchString(baseDir) {
		seasonPrefix = baseDir + " "
	}
	switch {
	case lower == "poster.jpg" || lower == "poster.png":
		if seasonPrefix != "" {
			return seasonPrefix + "季海报 (" + name + ")"
		}
		return "主海报 (" + name + ")"
	case lower == "fanart.jpg" || lower == "fanart.png" || lower == "backdrop.jpg":
		return "背景剧照 (" + name + ")"
	case strings.HasSuffix(lower, "-thumb.jpg") || strings.HasSuffix(lower, ".jpg"):
		return seasonPrefix + "刮削图片 (" + name + ")"
	case lower == "tvshow.nfo":
		return "剧集信息 (tvshow.nfo)"
	case lower == "movie.nfo":
		return "电影信息 (movie.nfo)"
	case strings.HasSuffix(lower, ".nfo"):
		return "单集/影片元数据 (" + name + ")"
	case strings.HasSuffix(lower, ".strm"):
		return "STRM 播放索引 (" + name + ")"
	default:
		return name
	}
}

func summarizeExecutionError(kind, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	lower := strings.ToLower(raw)
	targetHint := ""
	if strings.Contains(lower, "image.tmdb.org") {
		targetHint = "TMDB 图片服务器（image.tmdb.org）"
	} else if strings.Contains(lower, "api.themoviedb.org") {
		targetHint = "TMDB 接口（api.themoviedb.org）"
	} else if strings.Contains(lower, "115.com") || strings.Contains(lower, "115cdn") {
		targetHint = "115 网盘服务器"
	} else if strings.Contains(lower, "jellyfin") || strings.Contains(lower, "8096") {
		targetHint = "Jellyfin 媒体服务器"
	}
	switch {
	case strings.Contains(lower, "connection reset by peer") || strings.HasSuffix(lower, ": eof") || strings.Contains(lower, "unexpected eof"):
		if targetHint != "" {
			return "访问 " + targetHint + " 时连接被重置/中断（常见于直连受阻，建议在「代理与日志」启用对应服务代理后重试）"
		}
		return "网络传输中途被远端断开（connection reset / EOF），建议检查代理或稍后重试"
	case strings.Contains(lower, "no such host"):
		if targetHint != "" {
			return "无法解析 " + targetHint + " 的域名（请检查 DNS 或容器网络配置）"
		}
		return "目标主机域名无法解析（no such host），请检查 DNS 或容器网络配置"
	case strings.Contains(lower, "context deadline exceeded") || strings.Contains(lower, "timeout"):
		if targetHint != "" {
			return "连接 " + targetHint + " 超时，请检查网络或代理延迟"
		}
		return "操作或网络请求超时，请稍后重试"
	case strings.Contains(lower, "no such file or directory"):
		return "本地源文件或目标目录不存在（可能已被移动、重命名或删除）"
	case strings.Contains(lower, "permission denied"):
		return "本地目录读写权限不足（请检查宿主机挂载目录 UID/GID 权限）"
	case strings.Contains(lower, "429") || strings.Contains(lower, "rate limit"):
		return "触发上游接口限流（429），请稍后重试"
	case strings.Contains(lower, "404") || strings.Contains(lower, "not found"):
		return "远端资源不存在（404），对应海报或文件可能已失效"
	case kind == "image":
		return "下载 TMDB 刮削图片失败（不影响正片 STRM 播放）"
	default:
		return raw
	}
}

func buildExecutionView(e store.Execution) executionView {
	v := executionView{
		ID:           e.ID,
		Kind:         e.Kind,
		KindLabel:    kindLabelCN(e.Kind),
		Status:       e.Status,
		Error:        e.Error,
		ErrorSummary: summarizeExecutionError(e.Kind, e.Error),
		UpdatedAt:    e.UpdatedAt,
	}
	if len(e.Body) == 0 {
		return v
	}
	switch e.Kind {
	case "image":
		var b struct {
			Dir    string `json:"dir"`
			Name   string `json:"name"`
			Remote string `json:"remote"`
		}
		if json.Unmarshal(e.Body, &b) == nil {
			v.TargetPath = filepath.Join(b.Dir, b.Name)
			v.Title = inferMediaTitleFromPath(b.Dir)
			v.Item = describeArtifactName(b.Dir, b.Name)
			if b.Remote != "" {
				v.Source = "https://image.tmdb.org/t/p/w780" + b.Remote
			}
		}
	case "asset":
		var b struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(e.Body, &b) == nil && b.Path != "" {
			v.TargetPath = b.Path
			v.Title = inferMediaTitleFromPath(b.Path)
			v.Item = describeArtifactName(filepath.Dir(b.Path), filepath.Base(b.Path))
		}
	case "organize", "upload_archive":
		var b struct {
			Item struct {
				Media struct {
					Name string `json:"name"`
				} `json:"media"`
				Link struct {
					SourcePath string `json:"source_path"`
					OutputPath string `json:"output_path"`
				} `json:"link"`
			} `json:"item"`
		}
		if json.Unmarshal(e.Body, &b) == nil {
			v.TargetPath = b.Item.Link.OutputPath
			v.Source = b.Item.Link.SourcePath
			if b.Item.Link.OutputPath != "" {
				v.Title = inferMediaTitleFromPath(b.Item.Link.OutputPath)
				v.Item = describeArtifactName(filepath.Dir(b.Item.Link.OutputPath), filepath.Base(b.Item.Link.OutputPath))
			} else if b.Item.Media.Name != "" {
				v.Title = b.Item.Media.Name
				v.Item = b.Item.Media.Name
			}
		}
	case "delete":
		var b struct {
			Link struct {
				SourcePath string `json:"source_path"`
				OutputPath string `json:"output_path"`
			} `json:"link"`
		}
		if json.Unmarshal(e.Body, &b) == nil {
			p := b.Link.OutputPath
			if p == "" {
				p = b.Link.SourcePath
			}
			v.TargetPath = p
			v.Title = inferMediaTitleFromPath(p)
			if p != "" {
				v.Item = "删除媒体文件 (" + filepath.Base(p) + ")"
			}
		}
	case "file":
		var b struct {
			Request struct {
				Scope  string   `json:"scope"`
				Action string   `json:"action"`
				Target string   `json:"target"`
				Paths  []string `json:"paths"`
			} `json:"request"`
		}
		if json.Unmarshal(e.Body, &b) == nil {
			v.Item = fmt.Sprintf("目录操作：%s / %s", b.Request.Scope, b.Request.Action)
			v.TargetPath = b.Request.Target
			if len(b.Request.Paths) > 0 {
				v.Source = b.Request.Paths[0]
				v.Title = inferMediaTitleFromPath(b.Request.Paths[0])
			}
			if v.Title == "" && b.Request.Target != "" {
				v.Title = filepath.Base(b.Request.Target)
			}
		}
	case "share_receive":
		var b struct {
			Files []struct {
				Relative string `json:"relative"`
				Entry    struct {
					Name string `json:"name"`
				} `json:"entry"`
			} `json:"files"`
		}
		if json.Unmarshal(e.Body, &b) == nil && len(b.Files) > 0 {
			first := b.Files[0].Relative
			if first == "" {
				first = b.Files[0].Entry.Name
			}
			v.Title = inferMediaTitleFromPath(first)
			v.TargetPath = first
			v.Item = fmt.Sprintf("分享转存文件（共 %d 个）", len(b.Files))
		}
	}
	return v
}

func (s *Server) executions(w http.ResponseWriter, r *http.Request) {
	failedOnlyRaw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("failed_only")))
	failedOnly := failedOnlyRaw == "1" || failedOnlyRaw == "true"
	var (
		items []store.Execution
		err   error
	)
	if failedOnly {
		items, err = s.Store.FailedExecutions(r.Context(), 100)
	} else {
		items, err = s.Store.Executions(r.Context())
	}
	if err != nil {
		writeInternal(w, err)
		return
	}
	views := make([]executionView, 0, len(items))
	for _, item := range items {
		views = append(views, buildExecutionView(item))
	}
	writeJSON(w, 200, map[string]any{"items": views})
}
func (s *Server) retryExecution(w http.ResponseWriter, r *http.Request) {
	if err := s.Jobs.RetryExecution(r.Context(), urlParam(r, "id")); err != nil {
		writeError(w, 400, "retry_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) deleteExecution(w http.ResponseWriter, r *http.Request) {
	id := urlParam(r, "id")
	if err := s.Store.DeleteExecution(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "not_found", "执行步骤记录不存在")
			return
		}
		writeInternal(w, err)
		return
	}
	s.audit(r, "organize", "已清理执行步骤记录："+id)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) filePreview(w http.ResponseWriter, r *http.Request) {
	var req organize.FileRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	p, err := s.Jobs.PreviewFiles(r.Context(), req)
	if err != nil {
		writeError(w, 400, "file_preview_failed", err.Error())
		return
	}
	writeJSON(w, 200, p)
}
func (s *Server) fileExecute(w http.ResponseWriter, r *http.Request) {
	var req organize.FileRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	items, err := s.Jobs.ExecuteFiles(r.Context(), req)
	if err != nil {
		writeError(w, 400, "file_operation_failed", err.Error())
		return
	}
	for i := range items {
		items[i].Body = nil
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (s *Server) proxyTest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Service string `json:"service"`
		URL     string `json:"url"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Service == "pan_direct" {
		entries, err := s.Store.ListMedia(r.Context())
		if err != nil {
			writeInternal(w, err)
			return
		}
		for _, m := range entries {
			if m.Missing != 0 || m.PickCode == "" {
				continue
			}
			start := time.Now()
			link, _, err := s.Pan.DownloadURL(r.Context(), m.PickCode, r.UserAgent())
			if err != nil {
				writeError(w, 502, "direct_test_failed", "115直链验证失败")
				return
			}
			u, err := url.Parse(link)
			if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
				writeError(w, 502, "direct_test_failed", "115返回直链无效")
				return
			}
			writeJSON(w, 200, map[string]any{"connected": true, "status": 302, "elapsed_ms": time.Since(start).Milliseconds()})
			return
		}
		writeError(w, 400, "no_media", "先同步一个媒体文件再验证115直链")
		return
	}
	allowed := map[string]string{"tmdb": "https://api.themoviedb.org/3/configuration", "images": "https://image.tmdb.org/t/p/w92/", "pan": "https://webapi.115.com/", "wecom": "https://qyapi.weixin.qq.com/", "jellyfin": ""}
	endpoint, ok := allowed[req.Service]
	if !ok {
		writeError(w, 400, "invalid_service", "服务无效")
		return
	}
	if req.Service == "jellyfin" {
		if s.Jellyfin == nil {
			writeError(w, 400, "not_configured", "Jellyfin 未配置")
			return
		}
		cfg, err := s.Jellyfin.Config(r.Context())
		if err != nil || cfg.URL == "" {
			writeError(w, 400, "not_configured", "Jellyfin 未配置")
			return
		}
		endpoint = strings.TrimRight(cfg.URL, "/") + "/System/Info/Public"
	}
	tr := netproxy.New(s.Store, req.Service)
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	request, err := http.NewRequestWithContext(r.Context(), http.MethodGet, endpoint, nil)
	start := time.Now()
	if err == nil {
		var response *http.Response
		response, err = client.Do(request)
		if err == nil {
			response.Body.Close()
			writeJSON(w, 200, map[string]any{"connected": true, "status": response.StatusCode, "elapsed_ms": time.Since(start).Milliseconds()})
			return
		}
	}
	writeError(w, 502, "proxy_test_failed", "代理连接测试失败："+err.Error())
}
func decodeSetting(value map[string]any, out any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
