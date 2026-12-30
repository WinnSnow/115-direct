package tvbox

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"
)

type CheckResult struct {
	Status   string    `json:"status"`
	Detail   string    `json:"detail"`
	Code     int       `json:"code,omitempty"`
	Failures int       `json:"failures,omitempty"`
	Manual   string    `json:"manual,omitempty"`
	At       time.Time `json:"at"`
}

// Inspection describes an entry before any filters. Keep transport data private:
// the admin receives source labels and IDs, not playable URLs or request headers.
type Inspection struct {
	ID        string            `json:"id"`
	Kind      string            `json:"kind"`
	Name      string            `json:"name"`
	Type      string            `json:"type,omitempty"`
	List      string            `json:"list"`
	ListID    string            `json:"list_id"`
	Group     string            `json:"group,omitempty"`
	Variant   string            `json:"variant,omitempty"`
	Enabled   bool              `json:"enabled"`
	Checkable bool              `json:"checkable"`
	Result    CheckResult       `json:"result"`
	MOVVOD    *MOVVODInspection `json:"mov_vod,omitempty"`
	cacheKey  string
	request   line
}

func inspect(src source) []Inspection {
	items := []Inspection{}
	seen := make(map[string]bool)
	add := func(item Inspection) {
		if seen[item.ID] {
			return
		}
		seen[item.ID] = true
		if item.MOVVOD != nil && item.MOVVOD.Type3 != nil && item.MOVVOD.Type3.Kind == "ambiguous" {
			// A pre-upgrade result cannot identify which duplicate was tested.
			item.Result = CheckResult{Status: "client", Detail: "站点标识有歧义，请先核对订阅"}
		} else if r, ok := src.Checks[item.cacheKey]; ok {
			item.Result = r
		} else if item.Checkable {
			item.Result = CheckResult{Status: "pending", Detail: "尚未检测"}
		} else {
			item.Result = CheckResult{Status: "client", Detail: "需客户端验证"}
		}
		items = append(items, item)
	}
	for _, f := range src.Feeds {
		name := src.Name
		if src.Kind == "depot" {
			name = f.Name
		}
		labels := make(map[string]string)
		if len(f.Config) != 0 {
			v, _ := parseJSON(f.Config)
			doc := object(v)
			vod := newMOVVODScope(doc)
			var feedStamp string
			for _, raw := range array(siteContainer(doc)["sites"]) {
				m := object(raw)
				key, typ := siteKey(m), first(field(m, "type"), "0")
				id := stableID(f.ID, key)
				req := line{URL: field(m, "api")}
				applyHeaders(&req, m)
				review := vod.review(f, m, id, src.MOVVODReviews[id])
				cacheKey := siteCheckKey(id, doc, m)
				if typ == "3" {
					if feedStamp == "" {
						feedStamp = type3FeedStamp(doc)
					}
					review.Type3 = type3Input(m, review.Status, cacheKey, feedStamp)
				}
				add(Inspection{
					ID: id, Kind: "site", Name: first(field(m, "name"), key), Type: typ, List: name, ListID: f.ID,
					Enabled:   !slices.Contains(src.DisabledSites, id),
					Checkable: (typ == "0" || typ == "1") && isHTTP(req.URL),
					MOVVOD:    &review,
					cacheKey:  cacheKey, request: req,
				})
			}
			for i, raw := range array(doc["lives"]) {
				m := object(raw)
				labels[liveKey(f.ID, m)] = first(field(m, "name"), field(m, "group"), fmt.Sprintf("列表 %d", i+1))
			}
		}
		for _, p := range f.Lists {
			list := stableID(f.ID, p.Key)
			label := first(labels[p.Key], name)
			if src.Kind == "depot" && label != name {
				label = name + " · " + label
			}
			number := 0
			for _, l := range p.Rows {
				id := lineKey(list, l)
				if seen[id] {
					continue
				}
				number++
				variant := fmt.Sprintf("线路 %d", number)
				if tag := movText(l.Label, ""); tag != "" {
					variant += " · " + tag
				}
				add(Inspection{
					ID: id, Kind: "line", Name: l.Name, List: label, ListID: list, Group: l.Group, Variant: variant,
					Enabled: !src.DisabledLines[id], Checkable: isHTTP(l.URL),
					cacheKey: id, request: l,
				})
			}
		}
	}
	return items
}

// A refresh can rotate signed URLs or replace a plugin. Never carry a failure
// over to a new upstream address. Unchanged entries retain their exact rules.
func pruneChecks(src *source, previous map[string]feed) {
	if len(src.Checks)+len(src.DisabledLines)+len(src.MOVVODReviews) == 0 {
		return
	}
	keep := make(map[string]CheckResult)
	disabled := make(map[string]bool)
	approved := make(map[string]string)
	stamps := make(map[string]string)
	for _, item := range inspect(*src) {
		if r, ok := src.Checks[item.cacheKey]; ok {
			if item.MOVVOD != nil && item.MOVVOD.Type3 != nil && !item.MOVVOD.Type3.unchanged(previous[item.ListID], stamps) {
				continue
			}
			keep[item.cacheKey] = r
		}
		if item.Kind == "line" && !item.Enabled {
			disabled[item.ID] = true
		}
		if item.MOVVOD != nil && item.MOVVOD.Status == "approved" {
			approved[item.ID] = item.MOVVOD.ReviewID
		}
	}
	src.Checks, src.DisabledLines, src.MOVVODReviews = keep, disabled, approved
}

func (s *Service) Inspect(id string) ([]Inspection, error) {
	c := s.current.Load()
	pos := findSource(&c.state, id)
	if pos < 0 {
		return nil, ErrNotFound
	}
	return inspect(c.state.Sources[pos]), nil
}

var reviewLabels = map[string]string{
	"pass": "已验证播放", "home": "首页异常", "search": "搜索异常", "details": "详情或选集异常",
	"play": "播放异常", "login": "需登录或配置",
}

func saveReviews(src *source, reviews, expected map[string]string) error {
	items := inspect(*src)
	keys := make(map[string]string)
	contexts := make(map[string]string)
	for _, item := range items {
		if item.Kind == "site" {
			keys[item.ID] = item.cacheKey
			if item.MOVVOD != nil && item.MOVVOD.Type3 != nil {
				contexts[item.ID] = item.MOVVOD.Type3.ContextID
			}
		}
	}
	for id, stamp := range expected {
		if _, ok := reviews[id]; !ok || stamp == "" || stamp != contexts[id] {
			return errors.New("Type 3 站点或仓库规则已变化，请重新打开站点并复核")
		}
	}
	src.Checks = maps.Clone(src.Checks)
	if src.Checks == nil {
		src.Checks = make(map[string]CheckResult)
	}
	for id, code := range reviews {
		key := keys[id]
		if stamp, ok := contexts[id]; ok && (stamp == "" || expected != nil && expected[id] != stamp) {
			return errors.New("Type 3 站点标识重复或验证依据已变化，请复核订阅")
		}
		if key == "" || (code != "" && reviewLabels[code] == "") {
			return errors.New("站点或验证结果无效")
		}
		if code == "" {
			delete(src.Checks, key)
		} else {
			src.Checks[key] = CheckResult{Status: "manual", Manual: code, Detail: "人工记录：" + reviewLabels[code], At: time.Now().UTC()}
		}
	}
	return nil
}

// Check is an explicit, cancellable admin action. No automatic refresh, gateway
// request or publication can cause network probes. Never accept a raw target.
func (s *Service) Check(ctx context.Context, sourceID string, ids []string) (map[string]CheckResult, error) {
	if len(ids) == 0 || len(ids) > 6 {
		return nil, errors.New("每批请选择 1–6 项")
	}
	if !s.probing.TryLock() {
		return nil, ErrBusy
	}
	defer s.probing.Unlock()
	c := s.current.Load()
	pos := findSource(&c.state, sourceID)
	if pos < 0 {
		return nil, ErrNotFound
	}
	src := c.state.Sources[pos]
	var targets []Inspection
	for _, item := range inspect(src) {
		if item.Checkable && slices.Contains(ids, item.ID) {
			targets = append(targets, item)
		}
	}
	if len(targets) != len(ids) {
		return nil, errors.New("检测项已变化、重复或需在客户端验证")
	}
	// Do not hold the publication lock during I/O; reads and unrelated edits
	// continue to use the current snapshot.
	var wg sync.WaitGroup
	for worker := 0; worker < min(2, len(targets)); worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := worker; i < len(targets) && ctx.Err() == nil; i += 2 {
				item := &targets[i]
				work, cancel := context.WithTimeout(ctx, 11*time.Second)
				result := probe(work, s.client, *item)
				cancel()
				result.At = time.Now().UTC()
				if result.Status == "failed" {
					result.Failures = 1
					if item.Result.Status == "failed" && result.Code == item.Result.Code && result.Detail == item.Result.Detail {
						result.Failures += item.Result.Failures
					}
				}
				item.Result = result
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make(map[string]CheckResult, len(targets))
	err := s.update(ctx, func(st *state) error {
		n := findSource(st, sourceID)
		if n < 0 || !st.Sources[n].UpdatedAt.Equal(src.UpdatedAt) {
			return errors.New("订阅已更新，请刷新后重试")
		}
		curr := &st.Sources[n]
		curr.Checks = maps.Clone(curr.Checks)
		if curr.Checks == nil {
			curr.Checks = make(map[string]CheckResult)
		}
		for _, item := range targets {
			if curr.Checks[item.cacheKey] != src.Checks[item.cacheKey] {
				return ErrBusy
			}
			curr.Checks[item.cacheKey] = item.Result
			out[item.ID] = item.Result
		}
		return nil
	})
	return out, err
}
