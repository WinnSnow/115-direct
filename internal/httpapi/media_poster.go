package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/local/115-direct/internal/store"
)

type cachedPoster struct {
	data        []byte
	contentType string
	etag        string
	cachedAt    time.Time
}

const (
	posterCacheMaxEntries = 64
	posterCacheTTL        = 30 * time.Minute
)

var (
	posterCacheMu sync.RWMutex
	posterCache   = map[string]cachedPoster{}
)

// mediaPoster serves a media poster image, preferring already-scraped local
// poster/fanart files inside STRMRoot (zero network latency) and falling back
// to cached TMDB details + TMDB image proxy when a tmdb_id is provided.
// Supports optional ?w=<160..800> thumbnail resizing, in-memory caching, and ETag/304.
func (s *Server) mediaPoster(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawOutput := strings.TrimSpace(q.Get("output_path"))
	kind := strings.TrimSpace(q.Get("kind"))
	tmdbID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("tmdb_id")), 10, 64)
	reqWidth, _ := strconv.Atoi(strings.TrimSpace(q.Get("w")))
	if reqWidth > 0 {
		if reqWidth < 160 {
			reqWidth = 160
		} else if reqWidth > 800 {
			reqWidth = 800
		}
	}

	entry, ok := s.loadPosterEntry(r.Context(), rawOutput, kind, tmdbID, reqWidth)
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	w.Header().Set("ETag", entry.etag)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == entry.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", entry.contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(entry.data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(entry.data)
}

func posterCacheKey(root, rawOutput, kind string, tmdbID int64, width int) string {
	return root + "|" + rawOutput + "|" + kind + "|" + strconv.FormatInt(tmdbID, 10) + "|" + strconv.Itoa(width)
}

func (s *Server) loadPosterEntry(ctx context.Context, rawOutput, kind string, tmdbID int64, reqWidth int) (cachedPoster, bool) {
	root := s.strmRoot(ctx)
	key := posterCacheKey(root, rawOutput, kind, tmdbID, reqWidth)
	posterCacheMu.RLock()
	if hit, ok := posterCache[key]; ok && time.Since(hit.cachedAt) < posterCacheTTL {
		posterCacheMu.RUnlock()
		return hit, true
	}
	posterCacheMu.RUnlock()

	var raw []byte
	// 1. Local disk lookup inside STRMRoot (handles both absolute and relative paths).
	if rawOutput != "" && root != "" {
		rel := rawOutput
		cleanRoot := filepath.Clean(root)
		if strings.HasPrefix(rel, cleanRoot+string(filepath.Separator)) {
			rel = strings.TrimPrefix(rel, cleanRoot+string(filepath.Separator))
		} else {
			rel = strings.TrimLeft(rel, "/")
		}
		if abs, clean, err := secureLocalPath(cleanRoot, rel); err == nil && clean != "." {
			if data, ok := findLocalPoster(cleanRoot, abs); ok {
				raw = data
			}
		}
	}

	// 2. Fallback to TMDB cached details -> PosterPath -> TMDB image proxy.
	if len(raw) == 0 && s.TMDB != nil && (kind == "movie" || kind == "tv") && tmdbID > 0 {
		details, err := s.TMDB.Details(ctx, kind, tmdbID)
		if err == nil && details != nil && strings.HasPrefix(details.PosterPath, "/") {
			data, imgErr := s.TMDB.Image(ctx, details.PosterPath)
			if imgErr == nil && len(data) > 0 {
				raw = data
			}
		}
	}

	if len(raw) == 0 {
		return cachedPoster{}, false
	}

	out := raw
	if reqWidth > 0 {
		if thumb, ok := resizePosterJPEG(raw, reqWidth); ok {
			out = thumb
		}
	}
	ct := http.DetectContentType(out)
	if !strings.HasPrefix(ct, "image/") {
		return cachedPoster{}, false
	}
	sum := sha256.Sum256(out)
	entry := cachedPoster{
		data:        out,
		contentType: ct,
		etag:        `"` + hex.EncodeToString(sum[:12]) + `"`,
		cachedAt:    time.Now(),
	}

	posterCacheMu.Lock()
	if len(posterCache) >= posterCacheMaxEntries {
		// Evict expired first, otherwise evict the oldest entry.
		now := time.Now()
		var oldestKey string
		var oldestAt time.Time
		for k, v := range posterCache {
			if now.Sub(v.cachedAt) >= posterCacheTTL {
				delete(posterCache, k)
				continue
			}
			if oldestKey == "" || v.cachedAt.Before(oldestAt) {
				oldestKey = k
				oldestAt = v.cachedAt
			}
		}
		if len(posterCache) >= posterCacheMaxEntries && oldestKey != "" {
			delete(posterCache, oldestKey)
		}
	}
	posterCache[key] = entry
	posterCacheMu.Unlock()
	return entry, true
}

// warmPostersAsync pre-warms dashboard poster thumbnails into RAM so the browser
// receives cached ~25KB thumbnails immediately when the dashboard renders.
func (s *Server) warmPostersAsync(works []store.DashboardWork, width int) {
	if len(works) == 0 {
		return
	}
	snapshot := make([]store.DashboardWork, len(works))
	copy(snapshot, works)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		root := s.strmRoot(ctx)
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for _, w := range snapshot {
			key := posterCacheKey(root, w.OutputPath, w.Kind, w.TMDBID, width)
			posterCacheMu.RLock()
			hit, ok := posterCache[key]
			posterCacheMu.RUnlock()
			if ok && time.Since(hit.cachedAt) < posterCacheTTL {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(work store.DashboardWork) {
				defer wg.Done()
				defer func() { <-sem }()
				_, _ = s.loadPosterEntry(ctx, work.OutputPath, work.Kind, work.TMDBID, width)
			}(w)
		}
		wg.Wait()
	}()
}

// resizePosterJPEG downscales JPEG/PNG posters using high-quality area averaging
// and re-encodes as compact JPEG for snappy dashboard rendering.
func resizePosterJPEG(raw []byte, maxWidth int) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || sw <= maxWidth {
		return nil, false
	}
	dw := maxWidth
	dh := int(float64(sh) * float64(dw) / float64(sw))
	if dh < 1 {
		dh = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	scaleX := float64(sw) / float64(dw)
	scaleY := float64(sh) / float64(dh)

	for dy := 0; dy < dh; dy++ {
		sy0 := b.Min.Y + int(float64(dy)*scaleY)
		sy1 := b.Min.Y + int(float64(dy+1)*scaleY)
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		if sy1 > b.Max.Y {
			sy1 = b.Max.Y
		}
		for dx := 0; dx < dw; dx++ {
			sx0 := b.Min.X + int(float64(dx)*scaleX)
			sx1 := b.Min.X + int(float64(dx+1)*scaleX)
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			if sx1 > b.Max.X {
				sx1 = b.Max.X
			}
			var rSum, gSum, bSum, count uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					r, g, bl, _ := src.At(sx, sy).RGBA()
					rSum += uint64(r)
					gSum += uint64(g)
					bSum += uint64(bl)
					count++
				}
			}
			if count == 0 {
				continue
			}
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8((rSum / count) >> 8),
				G: uint8((gSum / count) >> 8),
				B: uint8((bSum / count) >> 8),
				A: 255,
			})
		}
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 84}); err != nil {
		return nil, false
	}
	if buf.Len() >= len(raw) {
		return nil, false
	}
	return buf.Bytes(), true
}

func findLocalPoster(root, fileAbs string) ([]byte, bool) {
	dir := filepath.Dir(fileAbs)
	base := strings.TrimSuffix(filepath.Base(fileAbs), filepath.Ext(fileAbs))
	candidates := []string{
		filepath.Join(dir, base+"-poster.jpg"),
		filepath.Join(dir, base+"-poster.png"),
		filepath.Join(dir, "poster.jpg"),
		filepath.Join(dir, "poster.png"),
		filepath.Join(dir, "poster.webp"),
		filepath.Join(dir, "folder.jpg"),
	}
	// TV episodes live in .../Show Name/Season 01/ep.strm; check show folder too.
	parent := filepath.Dir(dir)
	if rel, err := filepath.Rel(root, parent); err == nil && rel != "." && filepath.IsLocal(rel) {
		candidates = append(candidates,
			filepath.Join(parent, "poster.jpg"),
			filepath.Join(parent, "poster.png"),
			filepath.Join(parent, "poster.webp"),
			filepath.Join(parent, "folder.jpg"),
			filepath.Join(parent, "fanart.jpg"),
		)
	}
	for _, p := range candidates {
		rel, err := filepath.Rel(root, p)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 12<<20 {
			continue
		}
		data, err := os.ReadFile(p)
		if err == nil && len(data) > 0 {
			return data, true
		}
	}
	return nil, false
}
