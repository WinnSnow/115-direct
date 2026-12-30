package jellyfin

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/local/115-direct/internal/notice"
)

func (g *Gateway) linkFailure(w http.ResponseWriter, r *http.Request, id string, result linkResult, probe bool) {
	if result.Stage == "client_canceled" {
		return
	}
	if result.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(result.RetryAfter))
	}
	w.Header().Set("Cache-Control", "no-store")
	mode, status := "link_failed", http.StatusBadGateway
	if result.Stage == "link_backoff" {
		mode, status = "link_backoff", http.StatusServiceUnavailable
	}
	g.recordDelivery(r, id, mode, status, result, probe)
	http.Error(w, "cannot create direct link", status)
}

type linkIncident struct {
	first, last time.Time
	count       int
	notified    chan struct{}
}

// Do not mix different media, players or cached responses from other UAs.
// Retry attempts, backoff responses and disconnected clients aren't incidents.
func (g *Gateway) trackDeliveryAlert(id, ua, mode, client string, result linkResult, now time.Time) {
	if g.OnAlert == nil || (mode != "cdn_redirect" && mode != "link_failed") {
		return
	}
	key := tokenHash(id + "|" + ua)[:24]
	g.mu.Lock()
	event := g.linkIncidents[key]
	if now.Sub(event.last) > 5*time.Minute {
		event = linkIncident{}
	}
	recovered := mode == "cdn_redirect"
	if recovered {
		delete(g.linkIncidents, key)
		g.mu.Unlock()
		if event.notified == nil {
			return
		}
	} else {
		if g.linkIncidents == nil {
			g.linkIncidents = make(map[string]linkIncident)
		}
		if len(g.linkIncidents) >= 4096 {
			for k, v := range g.linkIncidents {
				if now.Sub(v.last) > 5*time.Minute {
					delete(g.linkIncidents, k)
				}
			}
			if len(g.linkIncidents) >= 4096 && event.count == 0 {
				g.mu.Unlock()
				return
			}
		}
		if event.count == 0 {
			event.first = now
		}
		event.last = now
		event.count++
		if event.count == 3 {
			event.notified = make(chan struct{})
		}
		g.linkIncidents[key] = event
		g.mu.Unlock()
		if event.count != 3 {
			return
		}
	}
	go func() {
		if recovered {
			<-event.notified
		} else {
			defer close(event.notified)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		name := ""
		if g.Store != nil {
			if m, err := g.Store.GetMedia(ctx, id); err == nil && m != nil {
				name = notice.Line(strings.TrimSuffix(m.Name, filepath.Ext(m.Name)))
			}
		}
		title := fmt.Sprintf("播放直链连续失败 %d 次", event.count)
		action := "获取直链失败"
		dedup := "gateway:link_failed:" + key
		if result.Stage == "cdn_probe" {
			action = "直链连通性检查失败"
		}
		if recovered {
			title, action, dedup = "播放直链已恢复", "已重新返回直链", "gateway:link_recovered:"+key
		}
		body := "最近一次 · " + strings.TrimSpace(notice.Line(client)+" "+action)
		if name != "" {
			body += "\n影片 · " + name
		}
		body += fmt.Sprintf("\n持续 · %d 秒 · 失败 %d 次", int(now.Sub(event.first).Seconds()), event.count)
		if !recovered {
			if result.Reason != "" {
				body += "\n原因 · " + result.Reason
			}
			body += "\n请到「诊断与观测 → 链路诊断」检查账号和网络。"
		}
		g.OnAlert(ctx, "playback_fail", dedup, title, body)
	}()
}
