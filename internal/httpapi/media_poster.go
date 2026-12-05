package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// mediaPoster serves a media poster image, preferring already-scraped local
// poster/fanart files inside STRMRoot (zero network latency) and falling back
// to cached TMDB details + TMDB image proxy when a tmdb_id is provided.
func (s *Server) mediaPoster(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawOutput := strings.TrimSpace(q.Get("output_path"))
	kind := strings.TrimSpace(q.Get("kind"))
	tmdbID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("tmdb_id")), 10, 64)

	// 1. Local disk lookup inside STRMRoot (handles both absolute and relative paths).
	if rawOutput != "" {
		root := s.strmRoot(r.Context())
		if root != "" {
			rel := rawOutput
			cleanRoot := filepath.Clean(root)
			if strings.HasPrefix(rel, cleanRoot+string(filepath.Separator)) {
				rel = strings.TrimPrefix(rel, cleanRoot+string(filepath.Separator))
			} else {
				rel = strings.TrimLeft(rel, "/")
			}
			if abs, clean, err := secureLocalPath(cleanRoot, rel); err == nil && clean != "." {
				if data, ok := findLocalPoster(cleanRoot, abs); ok {
					servePosterBytes(w, data, "private, max-age=3600")
					return
				}
			}
		}
	}

	// 2. Fallback to TMDB cached details -> PosterPath -> TMDB image proxy.
	if s.TMDB != nil && (kind == "movie" || kind == "tv") && tmdbID > 0 {
		details, err := s.TMDB.Details(r.Context(), kind, tmdbID)
		if err == nil && details != nil && strings.HasPrefix(details.PosterPath, "/") {
			data, imgErr := s.TMDB.Image(r.Context(), details.PosterPath)
			if imgErr == nil && len(data) > 0 {
				servePosterBytes(w, data, "private, max-age=86400")
				return
			}
		}
	}

	w.WriteHeader(http.StatusNotFound)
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

func servePosterBytes(w http.ResponseWriter, data []byte, cacheControl string) {
	ct := http.DetectContentType(data)
	if !strings.HasPrefix(ct, "image/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", cacheControl)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
