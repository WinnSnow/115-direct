package jellyfin

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The management client exposes a fixed set of routes, never arbitrary URLs,
// response bodies or authorization headers supplied by the caller.
const playbackPluginID = "2bfd1b9e-45e4-4ec9-9ecf-dc1115ee0096"

var playbackID = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

type ProbeSettings struct {
	InitialProbeBytes           int  `json:"initial_probe_bytes"`
	InitialAnalyzeSeconds       int  `json:"initial_analyze_seconds"`
	InitialTimeoutSeconds       int  `json:"initial_timeout_seconds"`
	ExtendedProbeBytes          int  `json:"extended_probe_bytes"`
	ExtendedAnalyzeSeconds      int  `json:"extended_analyze_seconds"`
	ExtendedTimeoutSeconds      int  `json:"extended_timeout_seconds"`
	MetadataMaxAgeHours         int  `json:"metadata_max_age_hours"`
	ProbeFailureCooldownSeconds *int `json:"probe_failure_cooldown_seconds"`
}

func (s ProbeSettings) Valid() bool {
	return s.InitialProbeBytes >= 32768 && s.ExtendedProbeBytes >= s.InitialProbeBytes && s.ExtendedProbeBytes <= 100000000 &&
		s.InitialAnalyzeSeconds >= 1 && s.ExtendedAnalyzeSeconds >= s.InitialAnalyzeSeconds && s.ExtendedAnalyzeSeconds <= 30 &&
		s.InitialTimeoutSeconds > 0 && s.ExtendedTimeoutSeconds > 0 && s.InitialTimeoutSeconds <= 90-s.ExtendedTimeoutSeconds &&
		s.MetadataMaxAgeHours >= 1 && s.MetadataMaxAgeHours <= 168 &&
		s.ProbeFailureCooldownSeconds != nil && *s.ProbeFailureCooldownSeconds >= 0 && *s.ProbeFailureCooldownSeconds <= 3600
}

type ProbeToday struct {
	Date      string   `json:"date"`
	Since     string   `json:"since"`
	TimeZone  string   `json:"time_zone"`
	Probes    int64    `json:"probes"`
	Reuses    int64    `json:"reuses"`
	Refreshes int64    `json:"refreshes"`
	Skipped   int64    `json:"skipped"`
	Failures  int64    `json:"failures"`
	HitRate   *float64 `json:"hit_rate"`
	AverageMS *float64 `json:"average_ms"`
}

type ProbeMedia struct {
	ID                string  `json:"id"`
	Title             string  `json:"title"`
	Status            string  `json:"status"`
	Source            string  `json:"source,omitempty"`
	RefreshedUTC      string  `json:"refreshed_utc,omitempty"`
	FailedUTC         string  `json:"failed_utc,omitempty"`
	InitialReason     string  `json:"initial_reason,omitempty"`
	Reason            string  `json:"reason,omitempty"`
	ErrorType         string  `json:"error_type,omitempty"`
	GatewayDNS        string  `json:"gateway_dns,omitempty"`
	GatewayStatus     int     `json:"gateway_status,omitempty"`
	GatewayStage      string  `json:"gateway_stage,omitempty"`
	CDNStatus         int     `json:"cdn_status,omitempty"`
	ElapsedMS         float64 `json:"elapsed_ms,omitempty"`
	RetryAfterSeconds int     `json:"retry_after_seconds"`
}
type ProbeMediaPage struct {
	Total   int          `json:"total"`
	Cached  int          `json:"cached"`
	Failed  int          `json:"failed"`
	Cooling int          `json:"cooling"`
	Items   []ProbeMedia `json:"items"`
}

type PlaybackPluginStatus struct {
	Online   bool            `json:"online"`
	Version  string          `json:"version"`
	Enabled  bool            `json:"enabled"`
	Reason   string          `json:"reason,omitempty"`
	Today    *ProbeToday     `json:"today,omitempty"`
	Settings *ProbeSettings  `json:"settings,omitempty"`
	Media    *ProbeMediaPage `json:"media,omitempty"`
}

type ProbeResult struct {
	OK                bool   `json:"ok"`
	State             string `json:"state"`
	Reason            string `json:"reason,omitempty"`
	GatewayDNS        string `json:"gateway_dns,omitempty"`
	RetryAfterSeconds int    `json:"retry_after_seconds"`
}

type PlaybackCheck struct {
	Target     string `json:"target"`
	OK         bool   `json:"ok"`
	Reason     string `json:"reason"`
	HTTPStatus int    `json:"http_status"`
	ElapsedMS  int64  `json:"elapsed_ms"`
}
type PlaybackConnectivity struct {
	Jellyfin PlaybackCheck   `json:"jellyfin"`
	Gateways []PlaybackCheck `json:"gateways"`
}

type pluginClient struct {
	cfg  Config
	http http.Client
}

func (c *Client) plugin(ctx context.Context) (*pluginClient, string) {
	if c == nil || c.Config == nil {
		return nil, "not_configured"
	}
	cfg, err := c.Config(ctx)
	if err != nil || cfg.Resolve() != nil || cfg.URL == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return nil, "not_configured"
	}
	client := http.Client{}
	if c.HTTP != nil {
		client.Transport = c.HTTP.Transport
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &pluginClient{cfg: cfg, http: client}, ""
}

func pluginNetworkReason(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &dns):
		return "dns_failure"
	case errors.As(err, &cert):
		return "tls_failure"
	default:
		return "connection_failed"
	}
}

func (p *pluginClient) request(ctx context.Context, method, path string, payload, out any) (int, string) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return 0, "invalid_settings"
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, p.cfg.URL+path, body)
	if err != nil {
		return 0, "not_configured"
	}
	setAuthHeaders(req, p.cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := p.http
	client.Timeout = 8 * time.Second
	if strings.HasSuffix(path, "/Probe") {
		client.Timeout = 105 * time.Second
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, pluginNetworkReason(err)
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	switch status {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return status, "access_denied"
	case http.StatusNotFound:
		return status, "not_found"
	case http.StatusBadRequest:
		return status, "invalid_request"
	case http.StatusConflict:
		return status, "busy_or_disabled"
	case http.StatusInsufficientStorage:
		return status, "save_failed"
	default:
		return status, "http_error"
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || json.Unmarshal(data, out) != nil {
		return status, "invalid_response"
	}
	return status, ""
}

func (c *Client) PlaybackPlugin(ctx context.Context, filter, query string, page, size int) PlaybackPluginStatus {
	p, reason := c.plugin(ctx)
	if p == nil {
		return PlaybackPluginStatus{Reason: reason}
	}
	values := url.Values{"filter": {filter}, "q": {query}, "page": {strconv.Itoa(page)}, "size": {strconv.Itoa(size)}}
	var result PlaybackPluginStatus
	_, reason = p.request(ctx, http.MethodGet, "/DirectPlayback/Status?"+values.Encode(), nil, &result)
	if reason == "not_found" {
		// Older plugins have no controller. Report the installed version without
		// misrepresenting a missing management endpoint as an empty dashboard.
		var installed []struct{ ID, Name, Version, Status string }
		if _, reason = p.request(ctx, http.MethodGet, "/Plugins", nil, &installed); reason == "" {
			for _, plugin := range installed {
				if strings.EqualFold(strings.ReplaceAll(plugin.ID, "-", ""), strings.ReplaceAll(playbackPluginID, "-", "")) || plugin.Name == "115 Direct Playback" {
					reason = "upgrade_required"
					if plugin.Status != "Active" {
						reason = "plugin_inactive"
					}
					return PlaybackPluginStatus{Version: plugin.Version, Reason: reason}
				}
			}
			reason = "plugin_missing"
		}
	}
	if reason != "" {
		return PlaybackPluginStatus{Reason: reason}
	}
	if result.Version == "" || result.Today == nil || result.Media == nil || result.Settings == nil || !result.Settings.Valid() {
		return PlaybackPluginStatus{Reason: "invalid_response"}
	}
	if result.Media.Items == nil {
		result.Media.Items = []ProbeMedia{}
	}
	result.Online = true
	return result
}

func (c *Client) UpdateProbeSettings(ctx context.Context, settings ProbeSettings) (ProbeSettings, string) {
	var updated ProbeSettings
	if !settings.Valid() {
		return updated, "invalid_settings"
	}
	p, reason := c.plugin(ctx)
	if p == nil {
		return updated, reason
	}
	_, reason = p.request(ctx, http.MethodPut, "/DirectPlayback/Settings", settings, &updated)
	if reason == "" && !updated.Valid() {
		reason = "invalid_response"
	}
	return updated, reason
}

func (c *Client) ManageProbe(ctx context.Context, id string, clearCache bool) (ProbeResult, string) {
	var result ProbeResult
	if !playbackID.MatchString(id) {
		return result, "invalid_id"
	}
	p, reason := c.plugin(ctx)
	if p == nil {
		return result, reason
	}
	action := "Probe"
	if clearCache {
		action = "Clear"
	}
	_, reason = p.request(ctx, http.MethodPost, "/DirectPlayback/Items/"+id+"/"+action, nil, &result)
	if reason == "" && result.State == "" {
		reason = "invalid_response"
	}
	return result, reason
}

func (c *Client) PlaybackConnectivity(ctx context.Context) PlaybackConnectivity {
	p, reason := c.plugin(ctx)
	check := PlaybackConnectivity{Jellyfin: PlaybackCheck{Reason: reason}, Gateways: []PlaybackCheck{}}
	if p == nil {
		return check
	}
	check.Jellyfin.Target = p.cfg.URL
	start := time.Now()
	var info struct{ ID string }
	code, reason := p.request(ctx, http.MethodGet, "/System/Info", nil, &info)
	if reason == "" && info.ID == "" {
		reason = "invalid_response"
	}
	check.Jellyfin.ElapsedMS = time.Since(start).Milliseconds()
	check.Jellyfin.HTTPStatus, check.Jellyfin.Reason, check.Jellyfin.OK = code, reason, reason == ""
	if reason != "" {
		return check
	}
	check.Jellyfin.Reason = "ok"
	var back struct {
		Gateways []PlaybackCheck `json:"gateways"`
	}
	code, reason = p.request(ctx, http.MethodPost, "/DirectPlayback/Connectivity", nil, &back)
	if reason == "" && len(back.Gateways) == 0 {
		reason = "invalid_response"
	}
	if reason != "" {
		check.Gateways = []PlaybackCheck{{Reason: reason, HTTPStatus: code}}
	} else {
		check.Gateways = back.Gateways
	}
	return check
}
