package organize

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/local/115-direct/internal/store"
	"github.com/local/115-direct/internal/tmdb"
)

type CorrectionRequest struct {
	JobID          string   `json:"job_id,omitempty"`
	RecordID       string   `json:"record_id,omitempty"`
	RecordIDs      []string `json:"record_ids,omitempty"`
	Kind           string   `json:"kind"`
	TMDBID         int64    `json:"tmdb_id"`
	Scope          string   `json:"scope"`
	Season         *int     `json:"season,omitempty"`
	OverrideSeason *int     `json:"override_season,omitempty"`
	Episode        *int     `json:"episode,omitempty"`
	EpisodeEnd     *int     `json:"episode_end,omitempty"`
	AllowSpecial   bool     `json:"allow_special,omitempty"`
	AllowMulti     bool     `json:"allow_multi,omitempty"`
	Digest         string   `json:"digest,omitempty"`
}
type CorrectionItem struct {
	RemoteID   string `json:"remote_id"`
	Name       string `json:"name"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	EpisodeEnd int    `json:"episode_end,omitempty"`
	Output     string `json:"output"`
	Archive    string `json:"archive,omitempty"`
	Skip       string `json:"skip,omitempty"`
}
type CorrectionPreview struct {
	Items          []CorrectionItem `json:"items"`
	Total          int              `json:"total"`
	AlreadyCorrect int              `json:"already_correct"`
	Digest         string           `json:"digest"`
	Cloud          bool             `json:"cloud"`
}
type correctionInfo struct {
	ParentJobID string     `json:"parent_job_id,omitempty"`
	Whole       bool       `json:"whole"`
	Placement   *placement `json:"placement,omitempty"`
	Hint        tmdb.Hint  `json:"hint"`
}

func recordIdentity(id string) (task, remote string, err error) {
	if strings.HasPrefix(id, "media:") {
		return "", strings.TrimPrefix(id, "media:"), nil
	}
	p := strings.SplitN(id, ":", 3)
	if len(p) != 3 || (p[0] != "job" && p[0] != "organize") {
		return "", "", fmt.Errorf("整理记录无效")
	}
	return p[1], p[2], nil
}

// Resolve selections from durable provenance, never from the deduplicated UI rows.
func (s *Service) correctionSelection(ctx context.Context, r CorrectionRequest) ([]string, *store.TransferJob, bool, error) {
	if r.Scope == "records" {
		// A batch can span unrelated upload jobs. Never expand a checked row
		// to the parent job, or apply a single episode to all selected files.
		if len(r.RecordIDs) == 0 || len(r.RecordIDs) > 500 || r.RecordID != "" || r.JobID != "" || r.Season != nil || r.Episode != nil || r.EpisodeEnd != nil {
			return nil, nil, false, fmt.Errorf("批量纠错请选择 1 至 500 条记录，集号按文件保留")
		}
		if r.OverrideSeason != nil && (r.Kind != "tv" || *r.OverrideSeason < 0 || *r.OverrideSeason > 99) {
			return nil, nil, false, fmt.Errorf("目标季号无效")
		}
		ids := make([]string, 0, len(r.RecordIDs))
		for _, record := range r.RecordIDs {
			_, id, err := recordIdentity(record)
			if err != nil || id == "" {
				return nil, nil, false, fmt.Errorf("整理记录无效")
			}
			link, err := s.Store.MediaLink(ctx, id)
			if err != nil || link.Deleted != "" || link.Unavailable {
				return nil, nil, false, fmt.Errorf("所选文件已删除或不可用，请刷新后重选：%s", id)
			}
			ids = append(ids, id)
		}
		return ids, nil, false, nil
	}
	if len(r.RecordIDs) != 0 {
		return nil, nil, false, fmt.Errorf("批量记录与纠错范围不符")
	}
	if r.Scope != "work" && r.Scope != "season" && r.Scope != "file" {
		return nil, nil, false, fmt.Errorf("请选择整部作品、整季或当前文件")
	}
	jobID, remote := r.JobID, ""
	if r.RecordID != "" {
		task, id, err := recordIdentity(r.RecordID)
		if err != nil {
			return nil, nil, false, err
		}
		remote = id
		if jobID == "" {
			jobID = task
		}
		l, err := s.Store.MediaLink(ctx, remote)
		if err != nil {
			return nil, nil, false, err
		}
		if l.InboxID != "" {
			jobs, err := s.Store.OrganizationJobs(ctx)
			if err != nil {
				return nil, nil, false, err
			}
			for _, j := range jobs {
				if j.StageCID == l.InboxID && j.Source != "manual" && j.Source != "local" {
					jobID = j.ID
					break
				}
			}
		}
	}
	var job *store.TransferJob
	var ids []string
	if jobID != "" {
		var err error
		job, err = s.Store.GetJob(ctx, jobID)
		if err != nil {
			return nil, nil, false, err
		}
		if job.Status == "split" {
			return nil, nil, false, fmt.Errorf("合集已拆分，请选择具体影片匹配")
		}
		var p OrganizePlan
		if job.Source == "manual" {
			err = json.Unmarshal(job.Actual, &p)
		} else {
			err = s.Store.GetSetting(ctx, "organize_plan:"+job.ID, &p)
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, err
		}
		ids = append(ids, p.Request.IDs...)
		if len(ids) == 0 && job.Source == "local" {
			_ = json.Unmarshal(job.Expected, &ids)
		}
		if len(ids) == 0 && job.StageCID != "" && job.Source != "local" && job.Source != "manual" {
			links, err := s.Store.ListLinks(ctx)
			if err != nil {
				return nil, nil, false, err
			}
			for _, l := range links {
				if l.InboxID == job.StageCID {
					ids = append(ids, l.RemoteID)
				}
			}
		}
	}
	if r.Scope == "file" {
		if remote == "" {
			return nil, nil, false, fmt.Errorf("请从具体文件记录选择单文件纠错")
		}
		return []string{remote}, job, false, nil
	}
	if len(ids) == 0 {
		return nil, job, false, nil
	}
	if remote != "" {
		found := false
		for _, id := range ids {
			if id == remote {
				found = true
			}
		}
		if !found {
			return nil, nil, false, fmt.Errorf("文件已不属于该作品，请刷新记录")
		}
	}
	seen := map[string]bool{}
	selected := []string{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		if r.Scope == "season" {
			if r.Season == nil || *r.Season < 0 || *r.Season > 99 {
				return nil, nil, false, fmt.Errorf("请选择季号")
			}
			m, err := s.Store.GetMediaByRemoteID(ctx, id)
			if err != nil {
				return nil, nil, false, err
			}
			ep, ok := parseEpisode(m.Name)
			if !ok {
				return nil, nil, false, fmt.Errorf("季集不明确：%s", m.Name)
			}
			if ep.Season != *r.Season {
				continue
			}
		}
		selected = append(selected, id)
	}
	sort.Strings(selected)
	return selected, job, r.Scope == "work", nil
}

func (s *Service) correctionPlan(ctx context.Context, r CorrectionRequest) (*OrganizePlan, *CorrectionPreview, error) {
	ids, parent, whole, err := s.correctionSelection(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		return nil, nil, fmt.Errorf("没有可纠错的已接收文件，请先完成接收或选择具体文件")
	}
	jobs, err := s.Store.QueuedJobs(ctx)
	if err != nil {
		return nil, nil, err
	}
	selected := map[string]bool{}
	for _, id := range ids {
		selected[id] = true
	}
	for _, j := range jobs {
		if j.Status != "queued" && j.Status != "organizing" && j.Status != "matching" && j.Status != "verifying" && j.Status != "received" && j.Status != "retry" {
			continue
		}
		var p OrganizePlan
		if j.Source == "manual" {
			_ = json.Unmarshal(j.Actual, &p)
		} else {
			_ = s.Store.GetSetting(ctx, "organize_plan:"+j.ID, &p)
			if j.Source == "local" && len(p.Request.IDs) == 0 {
				_ = json.Unmarshal(j.Expected, &p.Request.IDs)
			}
		}
		for _, id := range p.Request.IDs {
			if selected[id] {
				return nil, nil, fmt.Errorf("作品已有整理任务进行中：%s", j.ID)
			}
		}
	}
	d, err := s.TMDB.Details(ctx, r.Kind, r.TMDBID)
	if err != nil {
		return nil, nil, err
	}
	orgReq := OrganizeRequest{
		IDs:              ids,
		Kind:             r.Kind,
		TMDBID:           r.TMDBID,
		Season:           r.OverrideSeason,
		Episode:          r.Episode,
		EpisodeEnd:       r.EpisodeEnd,
		AllowSpecial:     r.AllowSpecial,
		AllowMulti:       r.AllowMulti,
		PreserveEpisodes: r.Scope == "records",
		Manual:           true,
	}
	p, err := s.buildPlan(ctx, s.Directories(ctx), orgReq, d)
	if err != nil {
		return nil, nil, err
	}
	p.Correction = &correctionInfo{Whole: whole}
	if parent != nil {
		p.Correction.ParentJobID = parent.ID
		_ = s.Store.GetSetting(ctx, "recognition-hint:"+parent.ID, &p.Correction.Hint)
		if whole && parent.Source != "local" && parent.Source != "manual" {
			var saved placement
			err := s.Store.GetSetting(ctx, "placement:"+parent.ID, &saved)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, nil, err
			}
			if saved.CID != "" {
				p.Correction.Placement = &saved
			}
		}
	}
	p.Digest = ""
	raw, _ := json.Marshal(p)
	p.Digest = store.ContentHash(raw)
	preview := &CorrectionPreview{Total: len(p.Items), Digest: p.Digest, Cloud: p.Correction.Placement != nil, Items: []CorrectionItem{}}
	for _, i := range p.Items {
		item := CorrectionItem{RemoteID: i.Media.RemoteID, Name: i.Media.Name, Season: i.Link.Season, Episode: i.Link.Episode, EpisodeEnd: i.Link.EpisodeEnd, Output: i.Link.OutputPath, Skip: i.Skip}
		if i.Upload != nil {
			item.Archive = i.Upload.Relative
		}
		preview.Items = append(preview.Items, item)
		if i.Skip == "已完成相同整理" {
			preview.AlreadyCorrect++
		}
	}
	return p, preview, nil
}
func (s *Service) PreviewCorrection(ctx context.Context, r CorrectionRequest) (*CorrectionPreview, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	_, preview, err := s.correctionPlan(ctx, r)
	return preview, err
}
func (s *Service) SubmitCorrection(ctx context.Context, r CorrectionRequest) (*store.TransferJob, error) {
	s.operationMu.Lock()
	defer s.operationMu.Unlock()
	p, _, err := s.correctionPlan(ctx, r)
	if err != nil {
		return nil, err
	}
	if r.Digest == "" || r.Digest != p.Digest {
		return nil, fmt.Errorf("纠错范围已变化，请重新预览")
	}
	return s.queueCorrection(ctx, p)
}
func (s *Service) queueCorrection(ctx context.Context, p *OrganizePlan) (*store.TransferJob, error) {
	id, err := randomID(12)
	if err != nil {
		return nil, err
	}
	j := &store.TransferJob{ID: id, Source: "manual", Title: p.Details.Title, Status: "queued", TMDBKind: p.Details.Kind, TMDBID: p.Details.ID}
	j.Expected, _ = json.Marshal(p.Request.IDs)
	j.Actual, _ = json.Marshal(p)
	if err := s.Store.CreateJob(ctx, j); err != nil {
		return nil, err
	}
	if err := s.Store.UpdateJob(ctx, j); err != nil {
		return nil, err
	}
	if p.Correction.Whole && p.Correction.ParentJobID != "" {
		if err := s.Store.PutSetting(ctx, "correction-job:"+p.Correction.ParentJobID, j.ID); err != nil {
			return nil, err
		}
		parent, err := s.Store.GetJob(ctx, p.Correction.ParentJobID)
		if err != nil {
			return nil, err
		}
		parent.Status, parent.Error = "organizing", ""
		if err := s.Store.UpdateJob(ctx, parent); err != nil {
			return nil, err
		}
	}
	s.Store.Audit(ctx, "organize", fmt.Sprintf("作品纠错已排队：%s，%d 个文件，任务 %s", p.Details.Title, len(p.Items), id))
	s.Enqueue(id)
	return j, nil
}

func (s *Service) finishCorrection(ctx context.Context, j *store.TransferJob, p *OrganizePlan) error {
	info := p.Correction
	if info.Whole && info.Placement != nil {
		if err := s.reclassifyCorrection(ctx, j.ID, p); err != nil {
			return err
		}
	}
	// Rebase the plan after directory moves so future retries and projections use
	// the current paths while keeping old execution bodies as audit history.
	for n := range p.Items {
		i := &p.Items[n]
		m, err := s.Store.GetMediaByRemoteID(ctx, i.Media.RemoteID)
		if err != nil {
			return err
		}
		l, err := s.Store.MediaLink(ctx, i.Media.RemoteID)
		if err != nil {
			return err
		}
		i.Media = *m
		i.Link = *l
	}
	if info.Whole && info.ParentJobID != "" {
		parent, err := s.Store.GetJob(ctx, info.ParentJobID)
		if err != nil {
			return err
		}
		parent.Title, parent.TMDBKind, parent.TMDBID, parent.Status, parent.Error = p.Details.Title, p.Details.Kind, p.Details.ID, "completed", ""
		if parent.Source == "local" || parent.Source == "manual" {
			parent.Expected, _ = json.Marshal(p.Request.IDs)
		}
		if parent.Source == "manual" {
			parent.Actual, _ = json.Marshal(p)
		} else {
			if err := s.Store.PutSetting(ctx, "organize_plan:"+parent.ID, p); err != nil {
				return err
			}
		}
		if err := s.Store.UpdateJob(ctx, parent); err != nil {
			return err
		}
		s.cacheConfirmedMatch(ctx, info.Hint, p.Details)
	}
	j.Actual, _ = json.Marshal(p)
	return nil
}

func (s *Service) cacheConfirmedMatch(ctx context.Context, h tmdb.Hint, d *tmdb.Details) {
	if h.Title == "" {
		return
	}
	raw, _ := json.Marshal(tmdb.Candidate{Kind: d.Kind, ID: d.ID, Title: d.Title, Year: d.Year, Reasons: []string{"人工确认"}})
	_ = s.Store.PutCached(ctx, matchCacheKey(h), "match", h.Title, raw)
	h.Kind = d.Kind
	_ = s.Store.PutCached(ctx, matchCacheKey(h), "match", h.Title, raw)
}

// Move the existing classified copy, keeping its file IDs and the receive originals.
func (s *Service) reclassifyCorrection(ctx context.Context, jobID string, p *OrganizePlan) error {
	old := *p.Correction.Placement
	c := s.Directories(ctx)
	category, sub := s.mediaDirectories(ctx, p.Details)
	if sub == "" {
		return fmt.Errorf("目标分类不明确")
	}
	newPath := filepath.Join(category, sub, filepath.Base(old.Path))
	if newPath == old.Path {
		return nil
	}
	cat, err := s.ensureDir(ctx, c.LibraryCID, category)
	if err != nil {
		return err
	}
	target, err := s.ensureDir(ctx, cat, sub)
	if err != nil {
		return err
	}
	if err := s.correctionFileOperation(ctx, "correction-cloud:"+jobID, FileRequest{Scope: "115", Action: "move", Paths: []string{old.CID}, Target: target}); err != nil {
		return err
	}
	// Local source paths are managed by the same durable file-operation journal.
	if err := s.correctionFileOperation(ctx, "correction-pending:"+jobID, FileRequest{Scope: "pending", Action: "rename", Paths: []string{old.Path}, Target: newPath}); err != nil {
		return err
	}
	saved := old
	saved.Path = newPath
	return s.Store.PutSetting(ctx, "placement:"+p.Correction.ParentJobID, saved)
}
func (s *Service) correctionFileOperation(ctx context.Context, id string, r FileRequest) error {
	e, err := s.Store.Execution(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		p, err := s.previewFiles(ctx, r)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(p)
		e = &store.Execution{ID: id, Kind: "file", Status: "planned", Body: raw}
		if err := s.Store.PutExecution(ctx, *e); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return s.resumeOperation(ctx, e)
}
