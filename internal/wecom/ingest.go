package wecom

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/local/115-direct/internal/notice"
)

type newsArticle struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"url"`
	PicURL      string `json:"picurl"`
}

// Only expose public TMDB images, never a local path or a supplied URL.
var tmdbImagePath = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,128}\.(jpg|jpeg|png)$`)

// Submission and transfer events can precede scraping. Only consult the
// local cache, never block a notification on a new metadata request.
func (h *Handler) mediaArticle(ctx context.Context, msg notice.Message, icon string) *newsArticle {
	a := msg.Artwork
	if a.TMDBID > 0 && a.PosterPath == "" && a.BackdropPath == "" && h.Jobs != nil {
		if d, _ := h.Jobs.TMDB.CachedScheduleDetails(ctx, a.Kind, a.TMDBID, 0); d != nil {
			a.PosterPath, a.BackdropPath = d.PosterPath, d.BackdropPath
			if a.Label == "" {
				a.Label = notice.Name(d.Title, 0)
			}
			msg.Artwork = a
		}
	}
	return buildArticle(msg, icon)
}

func buildArticle(msg notice.Message, icon string) *newsArticle {
	a := msg.Artwork
	if a.TMDBID <= 0 || (a.Kind != "movie" && a.Kind != "tv") {
		return nil
	}
	var image string
	switch {
	case tmdbImagePath.MatchString(a.PosterPath):
		image = "w500" + a.PosterPath
	case tmdbImagePath.MatchString(a.BackdropPath):
		image = "w780" + a.BackdropPath
	default:
		return nil
	}

	title := icon + " " + notice.Line(msg.Title) + " · " + a.Label
	lines := strings.Split(msg.Body, "\n")
	for i, line := range lines {
		if rest, ok := strings.CutPrefix(line, a.Label); ok {
			lines[i] = strings.TrimLeft(rest, " ·")
		}
	}
	description := strings.TrimSpace(strings.Join(lines, "\n"))
	// Keep the full text receipt rather than truncate episode or quality groups.
	if len(title) > 128 || len(description) > 512 {
		return nil
	}
	return &newsArticle{
		Title: title, Description: description,
		URL:    fmt.Sprintf("https://www.themoviedb.org/%s/%d", a.Kind, a.TMDBID),
		PicURL: "https://image.tmdb.org/t/p/" + image,
	}
}
