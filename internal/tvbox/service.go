package tvbox

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const settingKey = "tvbox"

var (
	ErrBusy     = errors.New("影视源正在更新，稍后重试")
	ErrNotFound = errors.New("影视源或频道不存在")
	ErrSave     = errors.New("影视源保存失败，原有配置未更改")
)

type settingsStore interface {
	GetSetting(context.Context, string, any) error
	PutSetting(context.Context, string, any) error
}

type Settings struct {
	Enabled      bool   `json:"enabled"`
	BaseURL      string `json:"base_url"`
	RefreshHours int    `json:"refresh_hours"`
	// A legacy settings client omits this field. Preserve the current MOV options.
	MOV *MOVSettings `json:"mov,omitempty"`
}

type Subscription struct {
	Name               string                    `json:"name"`
	URL                string                    `json:"url"`
	Content            string                    `json:"content,omitempty"`
	Enabled            *bool                     `json:"enabled,omitempty"`
	DisabledSites      []string                  `json:"disabled_sites,omitempty"`
	DisabledLines      []string                  `json:"disabled_lines,omitempty"`
	SiteReviews        map[string]string         `json:"site_reviews,omitempty"`
	SiteReviewContexts map[string]string         `json:"site_review_contexts,omitempty"`
	MOVVODReviews      map[string]MOVVODDecision `json:"mov_vod_reviews,omitempty"`
	PreferredLive      *LivePreference           `json:"preferred_live,omitempty"`
	// nil leaves an existing mapping alone; [] explicitly removes it.
	MOVLivePairs []MOVLivePair `json:"mov_live_pairs"`
}

type LivePreference struct {
	FeedID string `json:"feed_id"`
	ListID string `json:"list_id"` // empty restores the upstream order
}

type ChannelRule struct {
	Name   string `json:"name"`
	Group  string `json:"group"`
	Logo   string `json:"logo"`
	Order  int    `json:"order"`
	Hidden bool   `json:"hidden"`
}

type state struct {
	Settings Settings
	Token    string
	MOVToken string `json:",omitempty"`
	HubID    string `json:",omitempty"`
	MOVFirst string `json:",omitempty"` // MOV-only stable card key, not the global TVBox sort order
	Sources  []source
	Rules    map[string]ChannelRule
}

type Service struct {
	db     settingsStore
	client *http.Client
	// Only writers serialize. During a slow upstream update the last committed
	// snapshot stays available to clients, without hitting the network or SQLite.
	writer      sync.Mutex
	probing     sync.Mutex
	current     atomic.Pointer[catalog]
	lastRequest atomic.Pointer[ClientRequest]
}

func New(db settingsStore, baseURL string) (*Service, error) {
	s := &Service{db: db, client: metadataClient()}
	data := state{Settings: Settings{RefreshHours: 12, BaseURL: strings.TrimRight(baseURL, "/")}}
	if err := db.GetSetting(context.Background(), settingKey, &data); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if data.Rules == nil {
		data.Rules = make(map[string]ChannelRule)
	}
	for i := range data.Sources {
		data.Sources[i].migrateLineFilters()
	}
	c, err := prepareCatalog(data)
	if err != nil {
		return nil, err
	}
	s.current.Store(c)
	return s, nil
}

func (s *Service) update(ctx context.Context, edit func(*state) error) error {
	return s.updateChecked(ctx, edit, nil)
}

func (s *Service) updateChecked(ctx context.Context, edit func(*state) error, validate func(*catalog) error) error {
	if !s.writer.TryLock() {
		return ErrBusy
	}
	defer s.writer.Unlock()
	prev := s.current.Load()
	next := prev.state
	next.Sources = slices.Clone(next.Sources)
	next.Rules = maps.Clone(next.Rules)
	if err := edit(&next); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if raw := marshal(next); len(raw) == 0 || len(raw) > 32<<20 {
		return errors.New("影视源缓存已满，请减少订阅数量或拆分列表")
	}
	// Build and validate every representation before committing. Readers continue
	// to use the previous immutable snapshot during both preparation and I/O.
	c, err := prepareCatalog(next)
	if err != nil {
		return err
	}
	if prev.recheck != nil {
		c, err = prev.recheck(c)
		if err != nil {
			return err
		}
	}
	if validate != nil {
		if err := validate(c); err != nil {
			return err
		}
	}
	if prev.overview.MOV.hasContent() && c.overview.MOV.isEmpty() &&
		ctx.Value(confirmEmptyKey{}) != prev.overview.MOV.Revision {
		return ErrConfirmMOVEmpty
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.db.PutSetting(ctx, settingKey, c.state); err != nil {
		return ErrSave
	}
	s.current.Store(c)
	return nil
}

func (s *Service) View() Overview {
	v := s.current.Load().overview
	opts := defaultMOVSettings()
	if v.Settings.MOV != nil {
		opts = *v.Settings.MOV
	}
	v.Settings.MOV = &opts
	if v.MOV != nil {
		stats := *v.MOV
		v.MOV = &stats
	}
	// A caller editing a pair must not change another reader's snapshot.
	v.Sources = slices.Clone(v.Sources)
	for i := range v.Sources {
		v.Sources[i].MOVLivePairs = slices.Clone(v.Sources[i].MOVLivePairs)
	}
	return v
}

var tokenPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{24,96}$`)

func (s *Service) Configure(ctx context.Context, opts Settings, token string) error {
	opts.BaseURL = strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	u, err := url.Parse(opts.BaseURL)
	if (opts.Enabled || opts.BaseURL != "") && (err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || strings.ContainsAny(opts.BaseURL, "?#\\\"\r\n ") || len(opts.BaseURL) > 512) {
		return errors.New("请填写客户端可访问的 HTTP(S) 网关根地址，不包含账号、参数或片段")
	}
	if opts.RefreshHours < 0 || opts.RefreshHours > 720 {
		return errors.New("更新周期须为 0–720 小时，0 表示仅手动更新")
	}
	if token != "" && !tokenPattern.MatchString(token) {
		return errors.New("访问令牌需为 24–96 位字母、数字、横线或下划线")
	}
	return s.update(ctx, func(next *state) error {
		next.Token = first(token, next.Token, rand.Text())
		if err := next.configureMOV(&opts); err != nil {
			return err
		}
		next.Settings = opts
		return nil
	})
}

func (s *Service) Rotate(ctx context.Context) error {
	return s.update(ctx, func(next *state) error {
		next.Token = rand.Text()
		return nil
	})
}

func findSource(st *state, id string) int {
	return slices.IndexFunc(st.Sources, func(src source) bool { return src.ID == id })
}

func (s *Service) SaveSource(ctx context.Context, id string, input Subscription) error {
	input.URL, input.Name, input.Content = strings.TrimSpace(input.URL), strings.TrimSpace(input.Name), strings.TrimSpace(input.Content)
	if len(input.Name) > 160 || len(input.URL) > 8192 || strings.ContainsAny(input.Name, "\r\n") {
		return errors.New("订阅名称或地址无效")
	}
	if input.URL != "" && input.Content != "" {
		return errors.New("订阅地址和本地内容请二选一")
	}
	if input.URL != "" {
		u, err := url.Parse(input.URL)
		if err != nil || validateRemote(u) != nil {
			return errAddress
		}
	}
	return s.update(ctx, func(next *state) error {
		pos := findSource(next, id)
		if id != "" && pos < 0 {
			return ErrNotFound
		}
		prev := source{ID: rand.Text(), Enabled: true}
		if pos >= 0 {
			prev = next.Sources[pos]
		} else if len(next.Sources) >= 32 {
			return errors.New("最多可添加 32 份订阅")
		}
		src := prev
		if input.URL != "" || input.Content != "" {
			src.URL, src.Inline = input.URL, input.Content
		}
		if src.URL == "" && src.Inline == "" {
			return errors.New("请填写订阅地址或粘贴订阅内容")
		}
		for _, other := range next.Sources {
			if other.ID != id && src.URL == other.URL && src.Inline == other.Inline {
				return errors.New("此订阅已存在")
			}
		}
		src.Name = first(input.Name, src.Name, suggestedName(src.URL))
		if input.Enabled != nil {
			src.Enabled = *input.Enabled
		}
		if input.DisabledSites != nil {
			src.DisabledSites = slices.Clone(input.DisabledSites)
		}
		if len(input.SiteReviews)+len(input.SiteReviewContexts) > 0 {
			if len(input.SiteReviewContexts) > 0 && (pos < 0 || src.URL != prev.URL || src.Inline != prev.Inline) {
				return errors.New("请先保存新来源，再复核 Type 3 站点")
			}
			if err := saveReviews(&src, input.SiteReviews, input.SiteReviewContexts); err != nil {
				return err
			}
		}
		if input.DisabledLines != nil {
			allowed := make(map[string]bool)
			for _, f := range src.Feeds {
				for _, p := range f.Lists {
					list := stableID(f.ID, p.Key)
					for _, l := range p.Rows {
						allowed[lineKey(list, l)] = true
					}
				}
			}
			src.DisabledLines = make(map[string]bool, len(input.DisabledLines))
			for _, id := range input.DisabledLines {
				if !allowed[id] {
					return errors.New("直播列表已变化，请重新打开筛选页面")
				}
				src.DisabledLines[id] = true
			}
		}
		if pref := input.PreferredLive; pref != nil {
			if pos < 0 || !slices.ContainsFunc(s.View().Sources[pos].LiveMenus, func(menu LiveMenu) bool {
				return menu.FeedID == pref.FeedID && (pref.ListID == "" || slices.ContainsFunc(menu.Lists, func(l LiveOption) bool {
					return l.ID == pref.ListID
				}))
			}) {
				return errors.New("请选择当前仓中的直播列表")
			}
			src.PreferredLives = maps.Clone(src.PreferredLives)
			if pref.ListID == "" {
				delete(src.PreferredLives, pref.FeedID)
			} else {
				if src.PreferredLives == nil {
					src.PreferredLives = make(map[string]string)
				}
				src.PreferredLives[pref.FeedID] = pref.ListID
			}
		}
		if pos < 0 || src.URL != prev.URL || src.Inline != prev.Inline {
			if len(input.MOVVODReviews) != 0 {
				return errors.New("请先保存并检查新订阅，再审核 MOV 点播站点")
			}
			if len(input.MOVLivePairs) != 0 {
				return errors.New("请先保存并检查新订阅，再关联 MOV 直播分组")
			}
			src.Feeds, src.Guide, src.DisabledSites = nil, nil, nil
			src.PreferredLives = nil
			src.MOVLivePairs = nil
			src.MOVVODReviews = nil
			src.DisabledLines, src.Checks = nil, nil
			loaded, err := importSource(ctx, s.client, src)
			if err != nil {
				return err
			}
			src = loaded
		}
		if len(input.MOVVODReviews) != 0 {
			if err := saveMOVVODReviews(&src, input.MOVVODReviews); err != nil {
				return err
			}
		}
		if input.MOVLivePairs != nil {
			if err := validateMOVLivePairs(src, input.MOVLivePairs); err != nil {
				return err
			}
			src.MOVLivePairs = slices.Clone(input.MOVLivePairs)
		}
		if pos < 0 {
			next.Sources = append(next.Sources, src)
		} else {
			next.Sources[pos] = src
		}
		return nil
	})
}

func (s *Service) Delete(ctx context.Context, id string) error {
	return s.update(ctx, func(next *state) error {
		pos := findSource(next, id)
		if pos < 0 {
			return ErrNotFound
		}
		next.Sources = slices.Delete(next.Sources, pos, pos+1)
		if len(next.Sources) == 0 {
			clear(next.Rules)
		}
		return nil
	})
}

func (s *Service) Move(ctx context.Context, id string, delta int) error {
	return s.update(ctx, func(next *state) error {
		pos := findSource(next, id)
		if pos < 0 {
			return ErrNotFound
		}
		if (delta != 1 && delta != -1) || pos+delta < 0 || pos+delta >= len(next.Sources) {
			return errors.New("无效的订阅顺序")
		}
		next.Sources[pos], next.Sources[pos+delta] = next.Sources[pos+delta], next.Sources[pos]
		return nil
	})
}

func (s *Service) Refresh(ctx context.Context, id string) error {
	return s.refresh(ctx, id, time.Time{})
}

var errRefreshSkipped = errors.New("订阅已停用或不再需要自动更新")

func due(st *state, src *source, now time.Time) bool {
	opts := st.Settings
	return opts.Enabled && opts.RefreshHours > 0 && src.Enabled && now.Sub(src.CheckedAt) >= time.Duration(opts.RefreshHours)*time.Hour
}

func (s *Service) refresh(ctx context.Context, id string, tick time.Time) error {
	var updateErr error
	var previous *catalog
	err := s.update(ctx, func(next *state) error {
		previous = s.current.Load()
		pos := findSource(next, id)
		if pos < 0 {
			return ErrNotFound
		}
		src := next.Sources[pos]
		// The timer may be looking at an old list following a slow update.
		// Re-check inside the same lock as the fetch; never re-enable a source.
		if !tick.IsZero() && !due(next, &src, tick) {
			return errRefreshSkipped
		}
		loaded, err := importSource(ctx, s.client, src)
		if err != nil {
			src.CheckedAt, src.LastError = time.Now().UTC(), err.Error()
			next.Sources[pos] = src
			updateErr = err
			return nil
		}
		next.Sources[pos] = loaded
		return nil
	})
	if errors.Is(err, ErrConfirmMOVEmpty) {
		// An automatic refresh cannot confirm an empty publication. Record
		// the failure against the same snapshot to avoid a retry every minute.
		// A concurrent admin edit takes priority over this diagnostic.
		_ = s.update(ctx, func(next *state) error {
			if s.current.Load() != previous {
				return ErrBusy
			}
			src := &next.Sources[findSource(next, id)]
			src.CheckedAt = time.Now().UTC()
			src.LastError = "更新将清空 MOV 目录，请核对来源后手动更新并确认"
			return nil
		})
	}
	if err != nil {
		return err
	}
	return updateErr
}

func (s *Service) EditChannel(ctx context.Context, id string, v ChannelRule) error {
	v.Name, v.Group, v.Logo = strings.TrimSpace(v.Name), strings.TrimSpace(v.Group), strings.TrimSpace(v.Logo)
	if len(v.Name) > 240 || len(v.Group) > 160 || strings.ContainsAny(v.Name+v.Group, "\r\n,") || v.Order < 0 || v.Order > 99999 {
		return errors.New("频道名和分组不可含逗号或换行，排序范围 0–99999")
	}
	if v.Logo != "" {
		u, err := url.Parse(v.Logo)
		if err != nil || validateRemote(u) != nil {
			return errors.New("请填写有效的台标链接")
		}
	}
	return s.update(ctx, func(next *state) error {
		if !slices.ContainsFunc(s.View().Channels, func(ch ChannelView) bool { return ch.ID == id }) {
			return ErrNotFound
		}
		if v == (ChannelRule{}) {
			delete(next.Rules, id)
		} else {
			next.Rules[id] = v
		}
		return nil
	})
}

// Run is started with the application lifecycle only in read/write mode.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			s.refreshDue(ctx, now)
		}
	}
}

func (s *Service) refreshDue(ctx context.Context, now time.Time) {
	st := &s.current.Load().state
	for i := range st.Sources {
		if ctx.Err() != nil {
			return
		}
		src := &st.Sources[i]
		if due(st, src, now) {
			_ = s.refresh(ctx, src.ID, now)
		}
	}
}
