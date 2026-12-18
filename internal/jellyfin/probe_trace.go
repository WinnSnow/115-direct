package jellyfin

import (
	"net/http"
	"strings"
	"time"
)

// The plugin only sees a generic empty result in some Jellyfin versions.
// Keep a bounded record of backend requests for the admin failure panel.
// Do not retain URLs, query parameters, headers or media bytes.
type probeTrace struct {
	source    string
	at        time.Time
	status    int
	stage     string
	cdnStatus int
}

func (g *Gateway) recordProbeTrace(r *http.Request, w *timedPlaybackWriter) {
	const maxTraces = 4096
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	source := strings.ToUpper(tokenHash(scheme + "://" + r.Host + r.URL.RequestURI())[:12])
	stage := w.Header().Get("X-115-Direct-Error")
	if stage == "" {
		stage = w.timing.link.Stage
	}
	if stage == "" {
		switch w.status {
		case http.StatusForbidden:
			stage = "invalid_media_signature"
		case http.StatusNotFound:
			stage = "media_lookup"
		case http.StatusServiceUnavailable:
			stage = "service_unavailable"
		}
	}
	trace := probeTrace{source: source, at: time.Now(), status: w.status, stage: stage, cdnStatus: w.timing.link.ProbeStatus}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.probeTraces) < maxTraces {
		g.probeTraces = append(g.probeTraces, trace)
		return
	}
	g.probeTraces[g.nextProbeTrace] = trace
	g.nextProbeTrace = (g.nextProbeTrace + 1) % maxTraces
}

// AnnotateProbeFailures adds gateway evidence only when the source digest
// matches a request in the final probe window. A 302 does not prove that the
// subsequent read from the CDN succeeded.
func (g *Gateway) AnnotateProbeFailures(items []ProbeMedia) {
	type window struct {
		row                *ProbeMedia
		start, end, latest time.Time
	}
	windows := make(map[string]*window)
	for i := range items {
		row := &items[i]
		if row.Source == "" || row.FailedUTC == "" || row.ElapsedMS < 0 || row.ElapsedMS > 100000 {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, row.FailedUTC)
		if err != nil {
			continue
		}
		// The plugin can spend up to 500 ms resolving a hostname after ffprobe exits.
		windows[row.Source] = &window{row: row, start: t.Add(-time.Duration(row.ElapsedMS*float64(time.Millisecond)) - time.Second), end: t.Add(250 * time.Millisecond)}
	}
	if len(windows) == 0 {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, tr := range g.probeTraces {
		w := windows[tr.source]
		if w == nil || tr.at.Before(w.start) || tr.at.After(w.end) || tr.at.Before(w.latest) {
			continue
		}
		w.latest = tr.at
		w.row.GatewayStatus, w.row.GatewayStage, w.row.CDNStatus = tr.status, tr.stage, tr.cdnStatus
	}
}
