package uploader

import (
	"context"
	"sync"
	"time"

	"github.com/local/115-direct/internal/pan115"
	"github.com/local/115-direct/internal/store"
)

// Progress is a read-only view of the transfer to 115. A browser upload or
// qB seeding traffic never contributes to these counters.
type Progress struct {
	Stage          string `json:"stage"`
	Method         string `json:"method,omitempty"`
	Channel        string `json:"channel,omitempty"`
	UploadedBytes  int64  `json:"uploaded_bytes"`
	TotalBytes     int64  `json:"total_bytes"`
	BytesPerSecond int64  `json:"bytes_per_second"`
	CompletedFiles int    `json:"completed_files"`
}

type transferSample struct {
	at    time.Time
	bytes int64
}

const speedWindow = 5 * time.Second

type transferMeter struct {
	mu      sync.Mutex
	channel string
	latest  pan115.UploadProgress
	samples []transferSample
}

func (s *Service) trackTransfer(ctx context.Context, id, channel string) context.Context {
	// An OAuth fallback starts a new object transfer. Even a late event on the
	// old channel can only touch its own meter.
	m := &transferMeter{channel: channel}
	s.transfers.Store(id, m)
	return pan115.WithUploadProgress(ctx, func(p pan115.UploadProgress) {
		m.update(p, time.Now())
	})
}

func (m *transferMeter) update(p pan115.UploadProgress, now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p.Bytes < m.latest.Bytes || p.Total != m.latest.Total {
		// Restart from the last acknowledged part on retry.
		m.samples = m.samples[:0]
	}
	m.latest = p
	if n := len(m.samples); n > 0 && now.Sub(m.samples[n-1].at) < 250*time.Millisecond {
		return
	}
	for len(m.samples) > 0 && now.Sub(m.samples[0].at) > speedWindow {
		m.samples = m.samples[1:]
	}
	m.samples = append(m.samples, transferSample{now, p.Bytes})
}

func (m *transferMeter) snapshot(p Progress, now time.Time) Progress {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.Channel = m.channel
	if m.latest.Total <= 0 {
		return p
	}
	p.Stage = "transferring"
	p.Method = "direct"
	if m.latest.Multipart {
		p.Method = "multipart"
	}
	p.TotalBytes = m.latest.Total
	p.UploadedBytes = m.latest.Bytes
	if p.UploadedBytes >= p.TotalBytes {
		p.Stage = "confirming"
		return p
	}
	// Include idle time in the denominator. A stalled connection drops to
	// zero even if the provider never calls back again.
	for _, sample := range m.samples {
		elapsed := now.Sub(sample.at)
		if elapsed <= speedWindow && elapsed >= 250*time.Millisecond {
			p.BytesPerSecond = int64(float64(p.UploadedBytes-sample.bytes) / elapsed.Seconds())
			break
		}
	}
	return p
}

func (s *Service) Progress(t store.UploadTask) Progress {
	p := Progress{Stage: "queued", TotalBytes: t.Size, Channel: t.Channel}
	if t.Status == "completed" || (t.RemoteID != "" && t.FinishedAt != nil) {
		p.UploadedBytes = t.Size
		switch {
		case t.Rapid:
			p.Method = "rapid"
		case t.Channel == "cookie" || t.Size > pan115.OpenSingleUploadLimit:
			p.Method = "multipart"
		default:
			p.Method = "direct"
		}
		switch t.Status {
		case "completed":
			p.Stage = "completed"
			p.CompletedFiles = 1
		case "retry", "failed":
			p.Stage = "registration_failed"
		default:
			p.Stage = "registering"
		}
		return p
	}
	switch t.Status {
	case "uploading":
		p.Stage = "checking"
		if s != nil {
			if v, ok := s.transfers.Load(t.ID); ok {
				return v.(*transferMeter).snapshot(p, time.Now())
			}
		}
	case "failed", "retry":
		p.Stage = "failed"
	}
	return p
}

// GroupProgress weights a multi-file torrent by the sizes of its actual
// upload tasks. The torrent size can also include subtitles or other files.
func GroupProgress(ids []string, files map[string]Progress) *Progress {
	if len(ids) == 0 {
		return nil
	}
	var group Progress
	var method string
	for _, id := range ids {
		p, ok := files[id]
		if !ok {
			// Without the denominator, don't claim a misleading percentage.
			return nil
		}
		group.TotalBytes += p.TotalBytes
		group.UploadedBytes += p.UploadedBytes
		group.BytesPerSecond += p.BytesPerSecond
		group.CompletedFiles += p.CompletedFiles
		if method == "" {
			method = p.Method
		} else if p.Method != "" && method != p.Method {
			method = "mixed"
		}
		if stagePriority(p.Stage) > stagePriority(group.Stage) {
			group.Stage, group.Method, group.Channel = p.Stage, p.Method, p.Channel
		}
	}
	if group.Stage == "completed" {
		group.Method = method
	}
	return &group
}

func stagePriority(stage string) int {
	switch stage {
	case "transferring", "confirming", "registering", "checking":
		return 4
	case "failed", "registration_failed":
		return 3
	case "queued":
		return 2
	case "completed":
		return 1
	}
	return 0
}
