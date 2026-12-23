package rsssub

import (
	"context"
	"sync"
	"time"
)

const (
	inspectTTL        = 30 * time.Minute
	inspectMaxKeys    = 256
	inspectByteBudget = 32 << 20
)

// Private metainfo is kept in memory only, never included in InspectResult.
// The same bytes can be handed directly to qB after the user previews a pack.
type torrentPreview struct {
	result     *InspectResult
	data       []byte
	url        string
	seasonHint int
	at         time.Time
}

type inspectFlight struct {
	done    chan struct{}
	preview *torrentPreview
	err     error
}

type torrentInspectCache struct {
	mu      sync.Mutex
	entries map[string]*torrentPreview
	pending map[string]*inspectFlight
}

func (c *torrentInspectCache) getLocked(key string) *torrentPreview {
	p := c.entries[key]
	if p != nil && time.Since(p.at) >= inspectTTL {
		delete(c.entries, key)
		return nil
	}
	return p
}

// Never reuse another tracker's credentials for a different download URL,
// even when two sites published the same info dictionary.
func (c *torrentInspectCache) forQB(key, rawURL string) *torrentPreview {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.getLocked(key); p != nil && p.url == rawURL {
		return p
	}
	return nil
}

// Collapse simultaneous expansions of a row. Never hold a lock across I/O
// and never cache a failed download, so retry remains possible.
func (c *torrentInspectCache) load(ctx context.Context, key string, fetch func() (*torrentPreview, error)) (*torrentPreview, error) {
	c.mu.Lock()
	if p := c.getLocked(key); p != nil {
		c.mu.Unlock()
		return p, nil
	}
	if f := c.pending[key]; f != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-f.done:
			return f.preview, f.err
		}
	}
	if c.pending == nil {
		c.pending = make(map[string]*inspectFlight)
		c.entries = make(map[string]*torrentPreview)
	}
	f := &inspectFlight{done: make(chan struct{})}
	c.pending[key] = f
	c.mu.Unlock()

	f.preview, f.err = fetch()

	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, key)
	if f.err == nil {
		c.entries[key] = f.preview
		c.entries[f.preview.result.InfoHash] = f.preview
		c.trimLocked()
	}
	close(f.done)
	return f.preview, f.err
}

// The byte limit also bounds unusually large .torrent files. Count aliases
// conservatively and release expired entries on every insertion.
func (c *torrentInspectCache) trimLocked() {
	for {
		var oldest string
		var size int
		for key, p := range c.entries {
			if time.Since(p.at) >= inspectTTL {
				delete(c.entries, key)
				continue
			}
			size += len(p.data) + 16*len(p.result.ProbedEpisodes)
			if oldest == "" || p.at.Before(c.entries[oldest].at) {
				oldest = key
			}
		}
		if len(c.entries) <= inspectMaxKeys && size <= inspectByteBudget {
			return
		}
		delete(c.entries, oldest)
	}
}
