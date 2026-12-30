package tmdb

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/local/115-direct/internal/store"
)

// MetadataRefresh is private to one work in a manual scrape. Reads never use
// the recognition cache, even if the very last lookup was only seconds ago.
// Do not evict a good response before the caller has checked the selected IDs.
type MetadataRefresh struct {
	client *Client
	cache  *store.Store
	writes []refreshEntry
}

type refreshEntry struct {
	key, kind, path string
	body            []byte
}

func (c *Client) NewMetadataRefresh() *MetadataRefresh {
	r := &MetadataRefresh{cache: c.Cache}
	r.client = &Client{HTTP: c.HTTP, ImageHTTP: c.ImageHTTP, BaseURL: c.BaseURL, Token: c.Token, refresh: r}
	return r
}

// This includes translated names and credits looked up by Details and
// EnrichMetadata. Never change cache settings on the shared client.
func (r *MetadataRefresh) fetch(ctx context.Context, path string, params url.Values, out any) error {
	var raw json.RawMessage
	if err := r.client.getUncached(ctx, path, params, &raw); err != nil {
		return err
	}
	var identity struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(raw, &identity) != nil || identity.ID <= 0 || !strings.HasSuffix(path, "/"+strconv.FormatInt(identity.ID, 10)) {
		return fmt.Errorf("TMDB 作品 ID 不匹配")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return err
	}
	r.writes = append(r.writes, refreshEntry{r.client.cacheKey(path, params), "details", path, raw})
	return nil
}

func (r *MetadataRefresh) Details(ctx context.Context, kind string, id int64, credits bool) (*Details, error) {
	d, err := r.client.Details(ctx, kind, id)
	if err == nil && credits {
		err = r.client.EnrichMetadata(ctx, d)
	}
	return d, err
}

func (r *MetadataRefresh) Image(ctx context.Context, path string) ([]byte, error) {
	return r.client.Image(ctx, path)
}

// Prefer the complete response that includes images. A plain season request
// may still be stale at the upstream edge even after bypassing our own cache.
func (r *MetadataRefresh) Season(ctx context.Context, series *Details, number int) (*SeasonDetails, error) {
	if series == nil || series.Kind != "tv" || series.ID <= 0 || number < 0 || number > 99 {
		return nil, fmt.Errorf("无效的季信息")
	}
	path := fmt.Sprintf("/tv/%d/season/%d", series.ID, number)
	params := seasonArtworkParams()
	plain := url.Values{"language": {"zh-CN"}}
	var raw json.RawMessage
	expanded := true
	if err := r.client.getUncached(ctx, path, params, &raw); err != nil {
		expanded = false
		if err := r.client.getUncached(ctx, path, plain, &raw); err != nil {
			return nil, err
		}
	}
	var s seasonWithImages
	if err := json.Unmarshal(raw, &s); err != nil || s.Number != number || s.ID <= 0 || len(s.Episodes) == 0 {
		return nil, fmt.Errorf("TMDB 第 %d 季数据无效", number)
	}
	for _, ref := range series.Seasons {
		if ref.Number == number && ref.ID > 0 && ref.ID != s.ID {
			return nil, fmt.Errorf("TMDB 第 %d 季 ID 不匹配", number)
		}
	}
	seen := make(map[int]bool, len(s.Episodes))
	seenIDs := make(map[int64]bool, len(s.Episodes))
	for i := range s.Episodes {
		ep := &s.Episodes[i]
		if ep.ID <= 0 || ep.Number <= 0 || seen[ep.Number] || seenIDs[ep.ID] ||
			(ep.ShowID != 0 && ep.ShowID != series.ID) || (ep.Season != nil && *ep.Season != number) {
			return nil, fmt.Errorf("TMDB 第 %d 季集号或 ID 异常", number)
		}
		seen[ep.Number], seenIDs[ep.ID] = true, true
		if !validArtworkPath(ep.StillPath) {
			ep.StillPath = ""
		}
	}
	s.PosterPath = s.poster()
	if expanded {
		r.writes = append(r.writes, refreshEntry{r.client.cacheKey(path, params), "season", path, raw})
	}
	// Publish the normal typed season separately, without the images payload.
	// A subsequent automatic import must not resurrect the previous NFO data.
	body, err := json.Marshal(s.SeasonDetails)
	if err != nil {
		return nil, err
	}
	r.writes = append(r.writes, refreshEntry{r.client.cacheKey(path, plain), "season", path, body})
	return &s.SeasonDetails, nil
}

func (r *MetadataRefresh) Commit(ctx context.Context) {
	if r.cache != nil {
		for _, v := range r.writes {
			if err := r.cache.PutCached(ctx, v.key, v.kind, v.path, v.body); err != nil {
				r.cache.Log(ctx, "scrape", "warning", "更新 TMDB 缓存失败："+v.path)
			}
		}
	}
	r.writes = nil
}
