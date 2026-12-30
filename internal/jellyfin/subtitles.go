package jellyfin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/google/uuid"
)

// RefreshSubtitles maps paths relative to the STRM root across container
// mounts. Refresh only unambiguous matches and leave the probe cache intact.
func (c *Client) RefreshSubtitles(ctx context.Context, relative []string) error {
	_, err := c.refreshByPath(ctx, relative, false)
	return err
}

// RefreshRescraped includes series/season directories and local artwork.
// Count only accepted refresh requests, not completed Jellyfin background jobs.
func (c *Client) RefreshRescraped(ctx context.Context, relative []string) (int, error) {
	return c.refreshByPath(ctx, relative, true)
}

func (c *Client) refreshByPath(ctx context.Context, relative []string, rescraped bool) (int, error) {
	if len(relative) == 0 {
		return 0, nil
	}
	cfg, err := c.Config(ctx)
	if err != nil || cfg.Resolve() != nil || cfg.URL == "" || cfg.APIKey == "" {
		return 0, errors.New("Jellyfin 未配置")
	}
	types, images := "Movie,Episode", "None"
	if rescraped {
		types, images = "Movie,Episode,Series,Season", "Default"
	}
	wanted := map[string][]string{}
	for _, s := range relative {
		key := path.Clean(strings.ReplaceAll(s, "\\", "/"))
		if key == "." || key == ".." || strings.HasPrefix(key, "/") || strings.HasPrefix(key, "../") || (!rescraped && !strings.EqualFold(path.Ext(key), ".strm")) {
			return 0, errors.New("STRM 相对路径无效")
		}
		wanted[key] = nil
	}
	for start := 0; ; {
		var result struct {
			Items []struct {
				ID   string `json:"Id"`
				Path string `json:"Path"`
			}
			TotalRecordCount int
		}
		endpoint := fmt.Sprintf("/Items?Recursive=true&IncludeItemTypes=%s&Fields=Path&EnableImages=false&EnableUserData=false&Limit=250&StartIndex=%d", types, start)
		if err := c.fetchJSON(ctx, cfg, endpoint, &result); err != nil {
			return 0, err
		}
		if len(result.Items) == 0 && start < result.TotalRecordCount {
			return 0, errors.New("Jellyfin 返回的媒体清单不完整")
		}
		for _, item := range result.Items {
			key := strings.TrimRight(strings.ReplaceAll(item.Path, "\\", "/"), "/")
			for {
				if _, ok := wanted[key]; ok {
					wanted[key] = append(wanted[key], item.ID)
				}
				_, rest, ok := strings.Cut(key, "/")
				if !ok {
					break
				}
				key = rest
			}
		}
		start += len(result.Items)
		if len(result.Items) == 0 || start >= result.TotalRecordCount {
			break
		}
	}
	var accepted, unmatched, failed int
	for _, ids := range wanted {
		if err := ctx.Err(); err != nil {
			return accepted, err
		}
		if len(ids) != 1 || uuid.Validate(ids[0]) != nil {
			unmatched++
			continue
		}
		endpoint := cfg.URL + "/Items/" + ids[0] + "/Refresh?MetadataRefreshMode=Default&ImageRefreshMode=" + images + "&ReplaceAllMetadata=false&ReplaceAllImages=false&Recursive=false"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
		if err != nil {
			return accepted, err
		}
		setAuthHeaders(req, cfg.APIKey)
		resp, err := c.HTTP.Do(req)
		if err != nil {
			failed++
			continue
		}
		resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			failed++
		} else {
			accepted++
		}
	}
	if unmatched != 0 || failed != 0 {
		return accepted, fmt.Errorf("%d 个条目未唯一匹配，%d 个条目通知失败", unmatched, failed)
	}
	return accepted, nil
}
