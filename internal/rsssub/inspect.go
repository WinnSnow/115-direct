package rsssub

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
)

type InspectRequest struct {
	Kind       string `json:"kind"`
	InfoHash   string `json:"info_hash"`
	ShareURL   string `json:"share_url"`
	ShareCode  string `json:"share_code"`
	SeasonHint int    `json:"season_hint"`
}

type InspectFile struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	SizeBytes  int64  `json:"size_bytes,omitempty"`
	IsVideo    bool   `json:"is_video"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	EpisodeEnd int    `json:"episode_end,omitempty"`
}

type InspectResult struct {
	InfoHash               string          `json:"info_hash"`
	Kind                   string          `json:"kind"`
	Alive                  *bool           `json:"alive,omitempty"`
	Reason                 string          `json:"reason,omitempty"`
	RootName               string          `json:"root_name,omitempty"`
	TotalFiles             int             `json:"total_files"`
	VideoFiles             int             `json:"video_files"`
	TotalSizeBytes         int64           `json:"total_size_bytes,omitempty"`
	EpisodeSummary         string          `json:"episode_summary,omitempty"`
	EpisodeCount           int             `json:"episode_count,omitempty"`
	ProbedEpisodes         []ProbedEpisode `json:"probed_episodes,omitempty"`
	ProbedEpisodesComplete bool            `json:"probed_episodes_complete,omitempty"`
	DetectedResolution     int             `json:"detected_resolution,omitempty"`
	Files                  []InspectFile   `json:"files"`
	Truncated              bool            `json:"truncated,omitempty"`
}

// InspectResource never accepts a torrent URL from the caller. Only a feed's
// previously registered handle or hash can authorize a metadata download.
func (s *Service) InspectResource(ctx context.Context, req InspectRequest) (*InspectResult, error) {
	if strings.EqualFold(strings.TrimSpace(req.Kind), "share115") || strings.TrimSpace(req.ShareURL) != "" {
		return s.inspectShare(ctx, req)
	}
	key := strings.ToLower(strings.TrimSpace(req.InfoHash))
	if !strings.HasPrefix(key, "torrent:") {
		key = CanonicalInfoHash(key)
	}
	if key == "" || len(key) > 128 {
		return nil, fmt.Errorf("缺少有效的种子标识，请重新搜索")
	}
	preview, err := s.inspections.load(ctx, key, func() (*torrentPreview, error) {
		rawURL := s.lookupResolvedTorrentURL(ctx, key)
		if rawURL == "" && strings.HasPrefix(key, "torrent:") {
			if hash := s.lookupResolvedTorrentHash(ctx, key); hash != "" {
				rawURL = s.lookupResolvedTorrentURL(ctx, hash)
			}
			if rawURL == "" {
				return nil, fmt.Errorf("种子临时缓存已过期，请重新搜索后再预览")
			}
		}
		if rawURL == "" {
			return nil, fmt.Errorf("该条目为纯磁力链接，无种子文件头可供预览")
		}
		client := s.HTTP
		if client == nil {
			client = http.DefaultClient
		}
		fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		data, err := fetchTorrentBytes(fetchCtx, client, rawURL)
		if err != nil {
			return nil, fmt.Errorf("读取种子失败：%w", RedactURLInError(err, rawURL))
		}
		result, err := inspectTorrent(data, req.SeasonHint)
		if err != nil {
			return nil, err
		}
		s.saveResolvedTorrentHash(ctx, key, result.InfoHash)
		s.rememberResolvedTorrentURL(ctx, result.InfoHash, rawURL)
		return &torrentPreview{result: result, data: data, url: rawURL, seasonHint: req.SeasonHint, at: time.Now()}, nil
	})
	if err != nil {
		return nil, err
	}
	if preview.seasonHint != req.SeasonHint {
		// Re-map from the original filenames, without another PT request.
		return inspectTorrent(preview.data, req.SeasonHint)
	}
	// No caller may mutate the cached slices (including another HTTP request).
	out := *preview.result
	out.Files = slices.Clone(out.Files)
	out.ProbedEpisodes = slices.Clone(out.ProbedEpisodes)
	return &out, nil
}

func inspectTorrent(data []byte, seasonHint int) (*InspectResult, error) {
	hash, root, files, size, _, err := ParseTorrentFiles(data)
	if err != nil {
		return nil, fmt.Errorf("读取种子文件列表失败：%w", err)
	}
	out := &InspectResult{
		Kind: "magnet", InfoHash: hash, RootName: publicRSSText(root), TotalSizeBytes: size,
	}
	out.populateFiles(files, seasonHint)
	return out, nil
}

func (s *Service) inspectShare(ctx context.Context, req InspectRequest) (*InspectResult, error) {
	full, key, code := Normalize115Share(req.ShareURL, req.ShareCode, "")
	if key == "" {
		return nil, fmt.Errorf("无效的 115 分享链接")
	}
	statuses := s.CheckSharesBatch(ctx, []ShareCheckInput{{InfoHash: key, ShareURL: full, ShareCode: code}})
	st, ok := statuses[key]
	if !ok {
		return nil, fmt.Errorf("未取得 115 分享信息")
	}
	if len(st.ChildNames) == 0 {
		st = s.probe115ShareResolution(ctx, SearchItem{ShareURL: full, ShareCode: code}, st)
	}
	names := st.ChildNames
	if len(names) == 0 {
		names = st.TopNames
	}
	files := make([]TorrentFileEntry, 0, len(names))
	for _, name := range names {
		files = append(files, TorrentFileEntry{Path: name, Name: name})
	}
	out := &InspectResult{
		InfoHash: key, Kind: "share115", Alive: &st.Alive,
		Reason: publicRSSText(st.Reason), RootName: publicRSSText(st.Title),
		DetectedResolution: st.DetectedResolution,
	}
	seasonHint := req.SeasonHint
	if len(st.ProbedEpisodes) > 0 {
		// The share probe reports literal seasons. Don't remap the file rows
		// to a different season from the cached episode summary.
		seasonHint = 0
	}
	out.populateFiles(files, seasonHint)
	if len(st.ProbedEpisodes) != 0 {
		out.ProbedEpisodes = slices.Clone(st.ProbedEpisodes)
		out.EpisodeCount = len(out.ProbedEpisodes)
		out.EpisodeSummary = formatProbedEpisodesSummary(out.ProbedEpisodes)
	}
	// The public snapshot may be a directory or a single page of a large
	// share. Only the share probe knows whether it actually saw every video.
	out.ProbedEpisodesComplete = st.ProbedEpisodesComplete
	return out, nil
}

const maxInspectFiles = 300

func (out *InspectResult) populateFiles(entries []TorrentFileEntry, seasonHint int) {
	out.TotalFiles = len(entries)
	out.Files = make([]InspectFile, 0, len(entries))
	complete := true
	rootSeason := 0
	if seasonHint == 0 && out.RootName != "" {
		if sStart, _ := extractSeasonRange(out.RootName); sStart == 0 {
			rootSeason = extractExplicitSeason(out.RootName)
		}
	}
	for _, entry := range entries {
		f := InspectFile{Path: publicRSSText(entry.Path), Name: publicRSSText(entry.Name), SizeBytes: entry.SizeBytes}
		f.IsVideo = isVideoFileName(f.Name)
		if f.IsVideo {
			out.VideoFiles++
			hint := seasonHint
			if hint == 0 && extractSeason(f.Name) == 0 {
				if dirSeason := extractExplicitSeason(f.Path); dirSeason > 0 {
					hint = dirSeason
				} else if rootSeason > 0 {
					hint = rootSeason
				}
			}
			p := ParseRelease(f.Name, hint, 0)
			out.DetectedResolution = max(out.DetectedResolution, p.Quality.Resolution)
			if p.HasEpisode && p.Season > 0 && p.Episode > 0 {
				f.Season, f.Episode, f.EpisodeEnd = p.Season, p.Episode, max(p.Episode, p.EpisodeEnd)
			} else {
				complete = false
			}
		}
		out.Files = append(out.Files, f)
	}
	sort.SliceStable(out.Files, func(i, j int) bool {
		a, b := out.Files[i], out.Files[j]
		if a.IsVideo != b.IsVideo {
			return a.IsVideo
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		if a.Episode != b.Episode {
			return a.Episode < b.Episode
		}
		return naturalFileLess(a.Name, b.Name)
	})

	// Sorted intervals can be de-duplicated in one pass, including overlapping
	// episode ranges or multiple encodes of the same episode. Count before truncating.
	lastSeason, lastEpisode := 0, 0
	for _, f := range out.Files[:out.VideoFiles] {
		if f.Episode <= 0 {
			continue
		}
		if f.Season != lastSeason {
			lastSeason, lastEpisode = f.Season, 0
		}
		for n := max(f.Episode, lastEpisode+1); n <= f.EpisodeEnd; n++ {
			out.ProbedEpisodes = append(out.ProbedEpisodes, ProbedEpisode{Season: f.Season, Episode: n})
		}
		lastEpisode = max(lastEpisode, f.EpisodeEnd)
	}
	out.EpisodeCount = len(out.ProbedEpisodes)
	out.ProbedEpisodesComplete = complete && out.VideoFiles > 0
	out.EpisodeSummary = formatProbedEpisodesSummary(out.ProbedEpisodes)
	if len(out.Files) > maxInspectFiles {
		out.Truncated = true
		out.Files = slices.Clone(out.Files[:maxInspectFiles])
	}
}

// Compare digit runs by magnitude without converting possibly huge numbers.
func naturalFileLess(a, b string) bool {
	digits := func(s string) int {
		i := 0
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	for len(a) > 0 && len(b) > 0 {
		i, j := digits(a), digits(b)
		if i > 0 && j > 0 {
			x, y := strings.TrimLeft(a[:i], "0"), strings.TrimLeft(b[:j], "0")
			if len(x) != len(y) {
				return len(x) < len(y)
			}
			if x != y {
				return x < y
			}
			a, b = a[i:], b[j:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}
