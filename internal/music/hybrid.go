package music

import (
	"context"
	"time"
)

// StreamResolver resolves signed direct audio URLs for FFmpeg.
type StreamResolver interface {
	StreamURL(ctx context.Context, webpageURL string) (string, error)
}

// PlaybackSource is the implementation selected for a track.
type PlaybackSource string

const (
	PlaybackDirect   PlaybackSource = "direct"
	PlaybackCached   PlaybackSource = "cached"
	PlaybackDownload PlaybackSource = "download"
)

// AdaptivePlaybackSelector chooses the cache-first, direct-first strategy.
type AdaptivePlaybackSelector struct {
	cache *DownloadCache
}

func NewAdaptivePlaybackSelector(cache *DownloadCache) *AdaptivePlaybackSelector {
	return &AdaptivePlaybackSelector{cache: cache}
}

func (s *AdaptivePlaybackSelector) Select(track Track) (PlaybackSource, string, bool) {
	if s == nil || s.cache == nil {
		return PlaybackDirect, "", false
	}
	if track.Live {
		return PlaybackDirect, "", true
	}
	if path, ok := s.cache.Path(track); ok {
		return PlaybackCached, path, true
	}
	return PlaybackDirect, "", false
}

// BackgroundPrefetcher downloads upcoming finite tracks without waiting for
// the current playback loop.
type BackgroundPrefetcher struct {
	cache *DownloadCache
}

func NewBackgroundPrefetcher(cache *DownloadCache) *BackgroundPrefetcher {
	return &BackgroundPrefetcher{cache: cache}
}

func (p *BackgroundPrefetcher) Prefetch(ctx context.Context, track Track) {
	if p == nil || p.cache == nil || track.Live {
		return
	}
	_, _ = p.cache.Download(ctx, track)
}

// UnifiedPlaybackEngine is the shared entry point for direct, cached and
// recovered playback through the existing FFmpeg/RTP player loop.
type UnifiedPlaybackEngine struct {
	selector *AdaptivePlaybackSelector
	prefetch *BackgroundPrefetcher
}

func NewUnifiedPlaybackEngine(cache *DownloadCache) *UnifiedPlaybackEngine {
	return &UnifiedPlaybackEngine{
		selector: NewAdaptivePlaybackSelector(cache),
		prefetch: NewBackgroundPrefetcher(cache),
	}
}

func (e *UnifiedPlaybackEngine) StartupLatencyLimit() time.Duration {
	return time.Second
}
