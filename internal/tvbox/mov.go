package tvbox

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	manifestFile = "manifest.json"
	maxManifest  = 32 << 20
)

type MOVPolicy struct {
	AutoSwitch        bool `json:"autoSwitch"`
	SearchParallelism int  `json:"searchParallelism"`
	MaxAttempts       int  `json:"maxAttempts"`
}

type MOVSettings struct {
	Enabled bool      `json:"enabled"`
	Name    string    `json:"name"`
	BaseURL string    `json:"base_url,omitempty"` // optional HTTPS origin if legacy links use HTTP
	Policy  MOVPolicy `json:"policy"`
}

// Public counts refer to the published view, not to the device's installed adapters.
type MOVStats struct {
	Revision    string `json:"revision"`
	Warehouses  int    `json:"warehouses"`
	Sites       int    `json:"sites"`
	Channels    int    `json:"channels"`
	Lines       int    `json:"lines"`
	HasEPG      bool   `json:"has_epg"`
	Unsupported int    `json:"unsupported"`
}

func (s *MOVStats) hasContent() bool { return s != nil && (s.Sites > 0 || s.Channels > 0) }
func (s *MOVStats) isEmpty() bool    { return s != nil && !s.hasContent() }

var ErrConfirmMOVEmpty = errors.New("本次操作将清空 MOV 的全部站点和频道。确认后，设备下次刷新将显示空目录，绑定和历史仍保留。是否继续？")

type confirmEmptyKey struct{}

// ConfirmMOVEmpty binds a second, deliberate admin action to the current public
// revision. A stale confirmation cannot remove a newer catalog.
func ConfirmMOVEmpty(ctx context.Context, revision string) context.Context {
	return context.WithValue(ctx, confirmEmptyKey{}, revision)
}

func defaultMOVSettings() MOVSettings {
	return MOVSettings{Name: "家庭资源站", Policy: MOVPolicy{AutoSwitch: true, SearchParallelism: 4, MaxAttempts: 3}}
}

func (p MOVPolicy) validate() error {
	if p.SearchParallelism < 1 || p.SearchParallelism > 4 || p.MaxAttempts < 1 || p.MaxAttempts > 3 {
		return errors.New("MOV 搜索并发范围 1–4，播放候选数范围 1–3")
	}
	return nil
}

// Distinguish omitted policy fields from explicit false/zero. Keep the
// settings API's strict unknown-field check even with nested defaults.
func (opts *MOVSettings) UnmarshalJSON(raw []byte) error {
	type plain MOVSettings
	v := plain(defaultMOVSettings())
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	if err := v.Policy.validate(); err != nil {
		return err
	}
	*opts = MOVSettings(v)
	return nil
}

func validPort(u *url.URL) bool {
	if strings.HasSuffix(u.Host, ":") {
		return false
	}
	if u.Port() == "" {
		return true
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port != 0
}

func validMOVRoot(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Path == "" &&
		len(raw) <= 512 && !strings.ContainsAny(raw, "?#\\\"\r\n ") && validPort(u)
}

func (st *state) configureMOV(settings *Settings) error {
	opts := defaultMOVSettings()
	if st.Settings.MOV != nil {
		opts = *st.Settings.MOV
	}
	if settings.MOV != nil {
		opts = *settings.MOV
	}
	opts.Name = first(opts.Name, defaultMOVSettings().Name)
	opts.BaseURL = strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if utf8.RuneCountInString(opts.Name) > 64 || strings.IndexFunc(opts.Name, unicode.IsControl) >= 0 {
		return errors.New("MOV 资源站名称最多 64 个字符，不能含控制字符")
	}
	if opts.Policy == (MOVPolicy{}) {
		opts.Policy = defaultMOVSettings().Policy
	}
	if err := opts.Policy.validate(); err != nil {
		return err
	}
	if (opts.Enabled && settings.Enabled || opts.BaseURL != "") && !validMOVRoot(first(opts.BaseURL, settings.BaseURL)) {
		return errors.New("MOV 需要可信的 HTTPS 网关根地址，仅含主机名和可选端口")
	}
	if opts.Enabled {
		if st.MOVToken == "" {
			st.MOVToken = rand.Text()
		}
		if st.HubID == "" {
			st.HubID = "hub-" + rand.Text()
		}
	}
	if st.MOVToken != "" && st.MOVToken == st.Token {
		return errors.New("MOV 与其他订阅必须使用不同的令牌")
	}
	settings.MOV = &opts
	return nil
}

func (s *Service) RotateMOV(ctx context.Context) error {
	return s.update(ctx, func(st *state) error {
		if st.MOVToken == "" {
			return errors.New("请先启用 MOV 统一订阅")
		}
		st.MOVToken = rand.Text()
		return nil
	})
}

func (c *catalog) movEnabled() bool {
	return c.state.Settings.Enabled && len(c.manifest) > 0
}

func (c *catalog) movLink() string {
	return first(c.state.Settings.MOV.BaseURL, c.state.Settings.BaseURL) + "/tvbox/" + manifestFile + "?token=" + url.QueryEscape(c.state.MOVToken)
}

func prepareCatalog(st state) (*catalog, error) {
	c := publish(st)
	opts := st.Settings.MOV
	if opts == nil || !opts.Enabled {
		return c, nil
	}
	if st.MOVToken == "" || st.HubID == "" || st.MOVToken == st.Token {
		return nil, errors.New("MOV 分发标识或令牌无效")
	}
	m, stats := buildManifest(c)
	if st.MOVFirst != "" && (len(m.Channels) == 0 || movCardKey(m.Channels[0]) != st.MOVFirst) {
		// Removing the anchor clears the preference, not just the display.
		c.state.MOVFirst = ""
	}
	return sealMOVCatalog(c, m, stats)
}

// Only seal a private catalog under construction. The revision describes
// the effective wire data, never internal review records or an earlier tag.
func sealMOVCatalog(c *catalog, m movManifest, stats MOVStats) (*catalog, error) {
	st := c.state
	m.Revision = ""
	// The content hash includes hubId, order, effective headers and policy.
	// Timestamps, raw probe results, keys and the revision itself are absent.
	// A check only affects the revision if it changes published line order.
	raw := marshal(m)
	if len(raw) == 0 || len(raw) > maxManifest {
		return nil, errManifestSize
	}
	m.Revision = "r-" + stableID(string(raw))
	body := marshal(m)
	if len(body) == 0 || len(body) > maxManifest {
		return nil, errManifestSize
	}
	for _, secret := range []string{st.MOVToken, st.Token} {
		if secret != "" && bytes.Contains(body, []byte(secret)) {
			return nil, errors.New("MOV 清单含分发凭据，请检查来源与显示字段")
		}
	}
	stats.Revision = m.Revision
	c.editID = rand.Text()
	c.overview.MOV = &stats
	c.manifest = body
	return c, nil
}

var errManifestSize = errors.New("MOV 清单无效或超过 32 MiB，请减少站点或线路")
