package jellyfin

import (
	"context"
	"log/slog"
	"time"
)

// throttleBackendProbe paces Jellyfin's bulk ffprobe scans so hundreds of
// newly-added STRM files do not hammer 115 link signing simultaneously.
// Real player requests never pass through this gate.
func (g *Gateway) throttleBackendProbe(ctx context.Context, intervalMs int) error {
	if intervalMs <= 0 {
		return nil
	}
	if intervalMs > 10000 {
		intervalMs = 10000
	}
	g.probeMu.Lock()
	defer g.probeMu.Unlock()
	wait := time.Until(g.lastProbeAt.Add(time.Duration(intervalMs) * time.Millisecond))
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
	g.lastProbeAt = time.Now()
	return nil
}

// maybePrefetchNext warms the 115 CDN direct link for the next episode
// (SxxE{n+1}) of the currently playing TV show using the exact same client UA,
// so binge-watching episode transitions get an instant cache-hit 302 redirect.
func (g *Gateway) maybePrefetchNext(mediaID, ua string) {
	if g.Store == nil || mediaID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	media, err := g.Store.GetMedia(ctx, mediaID)
	if err != nil || media == nil || media.RemoteID == "" {
		return
	}
	link, err := g.Store.MediaLink(ctx, media.RemoteID)
	if err != nil || link == nil || link.Kind != "tv" || link.TMDBID <= 0 || link.Season <= 0 || link.Episode <= 0 {
		return
	}
	nextEp := link.Episode + 1
	if link.EpisodeEnd > link.Episode {
		nextEp = link.EpisodeEnd + 1
	}
	links, err := g.Store.ListLinks(ctx)
	if err != nil {
		return
	}
	var nextRemoteID string
	for _, candidate := range links {
		if candidate.Deleted != "" || candidate.Unavailable || candidate.Suppressed != "" {
			continue
		}
		if candidate.Kind == "tv" && candidate.TMDBID == link.TMDBID && candidate.Season == link.Season && candidate.Episode == nextEp {
			nextRemoteID = candidate.RemoteID
			break
		}
	}
	if nextRemoteID == "" {
		return
	}
	nextMedia, err := g.Store.GetMediaByRemoteID(ctx, nextRemoteID)
	if err != nil || nextMedia == nil || nextMedia.PickCode == "" || nextMedia.Missing > 0 {
		return
	}

	// Skip if already warm in cache or prefetched within the last 10 minutes.
	cacheKey := nextMedia.PickCode + "|" + ua
	now := time.Now()
	g.mu.Lock()
	if cached, ok := g.cache[cacheKey]; ok && now.Before(cached.Expires) {
		g.mu.Unlock()
		return
	}
	if g.prefetchSeen == nil {
		g.prefetchSeen = map[string]time.Time{}
	}
	if last, ok := g.prefetchSeen[cacheKey]; ok && now.Sub(last) < 10*time.Minute {
		g.mu.Unlock()
		return
	}
	if len(g.prefetchSeen) > 512 {
		for k, t := range g.prefetchSeen {
			if now.Sub(t) > 15*time.Minute {
				delete(g.prefetchSeen, k)
			}
		}
	}
	g.prefetchSeen[cacheKey] = now
	g.mu.Unlock()

	if _, err := g.resolveLink(ctx, nextMedia.PickCode, ua, false); err != nil {
		slog.Debug("next episode prefetch skipped", "next_media", nextMedia.ID, "error", err)
		return
	}
	slog.Info("prefetched next episode 302 link", "current", mediaID, "next", nextMedia.ID, "season", link.Season, "episode", nextEp)
}
