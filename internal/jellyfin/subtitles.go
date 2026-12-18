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
	if len(relative) == 0 {
		return nil
	}
	cfg, err := c.Config(ctx)
	if err != nil || cfg.Resolve() != nil || cfg.URL == "" || cfg.APIKey == "" {
		return errors.New("Jellyfin 未配置")
	}
	wanted := map[string][]string{}
	for _, s := range relative {
		key := path.Clean(strings.ReplaceAll(s, "\\", "/"))
		if key == "." || strings.HasPrefix(key, "/") || strings.HasPrefix(key, "../") || !strings.EqualFold(path.Ext(key), ".strm") {
			return errors.New("STRM 相对路径无效")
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
		endpoint := fmt.Sprintf("/Items?Recursive=true&IncludeItemTypes=Movie,Episode&Fields=Path&EnableImages=false&EnableUserData=false&Limit=250&StartIndex=%d", start)
		if err := c.fetchJSON(ctx, cfg, endpoint, &result); err != nil {
			return err
		}
		for _, item := range result.Items {
			key := strings.ReplaceAll(item.Path, "\\", "/")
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
	var failed int
	for _, ids := range wanted {
		if len(ids) != 1 || uuid.Validate(ids[0]) != nil {
			failed++
			continue
		}
		endpoint := cfg.URL + "/Items/" + ids[0] + "/Refresh?MetadataRefreshMode=Default&ImageRefreshMode=None&ReplaceAllMetadata=false&ReplaceAllImages=false&Recursive=false"
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
		if err != nil {
			return err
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
		}
	}
	if failed != 0 {
		return fmt.Errorf("%d 个条目尚未刷新", failed)
	}
	return nil
}
