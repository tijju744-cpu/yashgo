package music

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	DefaultCacheDir      = "data/cache/downloads"
	DefaultMaxCacheBytes = int64(5 * 1024 * 1024 * 1024)
	DefaultCacheTTL      = 30 * 24 * time.Hour
	defaultDownloadLimit = 2
)

// AudioDownloader downloads one finite track to an exact destination path.
type AudioDownloader interface {
	Download(ctx context.Context, webpageURL, outputPath string) error
}

type PrefetchAudioDownloader interface {
	DownloadPrefetch(ctx context.Context, webpageURL, outputPath string) error
}

type TrackAudioDownloader interface {
	DownloadTrack(ctx context.Context, track Track, outputPath string) error
}

type PrefetchTrackAudioDownloader interface {
	DownloadTrackPrefetch(ctx context.Context, track Track, outputPath string) error
}

// DownloadCache stores complete audio files atomically and prevents duplicate
// downloads. It never returns temporary or incomplete files.
type DownloadCache struct {
	dir        string
	maxBytes   int64
	ttl        time.Duration
	downloader AudioDownloader
	logf       func(string, ...any)
	semaphore  chan struct{}

	mu      sync.Mutex
	pending map[string]*downloadCall
	active  map[string]int
}

type downloadCall struct {
	done     chan struct{}
	path     string
	err      error
	cancel   context.CancelFunc
	waiters  int
	prefetch bool
}

func NewDownloadCache(dir string, maxBytes int64, ttl time.Duration, downloader AudioDownloader) (*DownloadCache, error) {
	if dir == "" {
		dir = DefaultCacheDir
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxCacheBytes
	}
	if ttl <= 0 {
		ttl = DefaultCacheTTL
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create download cache: %w", err)
	}
	c := &DownloadCache{
		dir:        dir,
		maxBytes:   maxBytes,
		ttl:        ttl,
		downloader: downloader,
		semaphore:  make(chan struct{}, defaultDownloadLimit),
		pending:    map[string]*downloadCall{},
		active:     map[string]int{},
	}
	c.cleanupIncomplete()
	return c, nil
}

func (c *DownloadCache) SetLogger(logf func(string, ...any)) {
	c.logf = logf
}

func (c *DownloadCache) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

func CacheKey(track Track) string {
	raw := trackKey(track)
	if raw == "" {
		raw = track.URL
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (c *DownloadCache) Path(track Track) (string, bool) {
	key := CacheKey(track)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pathLocked(key, filepath.Join(c.dir, key+".audio"))
}

func (c *DownloadCache) pathLocked(key, path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() < 1024 {
		return "", false
	}
	if time.Since(info.ModTime()) > c.ttl {
		if c.active[key] == 0 {
			_ = os.Remove(path)
		}
		return "", false
	}
	return path, true
}

func (c *DownloadCache) Acquire(track Track) (string, bool) {
	key := CacheKey(track)
	c.mu.Lock()
	path, ok := c.pathLocked(key, filepath.Join(c.dir, key+".audio"))
	if !ok {
		c.mu.Unlock()
		return "", false
	}
	c.active[key]++
	c.mu.Unlock()
	return path, true
}

func (c *DownloadCache) Release(track Track) {
	key := CacheKey(track)
	c.mu.Lock()
	if c.active[key] > 1 {
		c.active[key]--
	} else {
		delete(c.active, key)
	}
	c.mu.Unlock()
}

// Download returns a complete cache entry, coalescing concurrent callers for
// the same track.
func (c *DownloadCache) Download(ctx context.Context, track Track) (string, error) {
	return c.download(ctx, track, false)
}

// Prefetch downloads a queued track at a lower bandwidth priority when
// supported by the downloader, without delaying the current playback.
func (c *DownloadCache) Prefetch(ctx context.Context, track Track) (string, error) {
	return c.download(ctx, track, true)
}

func (c *DownloadCache) download(ctx context.Context, track Track, prefetch bool) (string, error) {
	if track.Live {
		return "", errors.New("live streams cannot be downloaded")
	}
	if path, ok := c.Path(track); ok {
		return path, nil
	}
	if c.downloader == nil {
		return "", errors.New("download engine unavailable")
	}

	key := CacheKey(track)
	c.mu.Lock()
	if call := c.pending[key]; call != nil {
		call.waiters++
		c.mu.Unlock()
		return c.waitForDownload(ctx, key, call)
	}
	call := &downloadCall{done: make(chan struct{}), waiters: 1, prefetch: prefetch}
	callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	call.cancel = cancel
	c.pending[key] = call
	c.mu.Unlock()

	go c.downloadOwner(callCtx, track, key, call)
	return c.waitForDownload(ctx, key, call)
}

func (c *DownloadCache) waitForDownload(ctx context.Context, key string, call *downloadCall) (string, error) {
	select {
	case <-ctx.Done():
		c.releaseWaiter(key, call)
		return "", ctx.Err()
	case <-call.done:
		if call.err != nil {
			c.releaseWaiter(key, call)
			return "", call.err
		}
		c.releaseWaiter(key, call)
		return call.path, nil
	}
}

func (c *DownloadCache) releaseWaiter(key string, call *downloadCall) {
	c.mu.Lock()
	if c.pending[key] == call && call.waiters > 0 {
		call.waiters--
	}
	if c.pending[key] == call && call.waiters == 0 && call.cancel != nil {
		call.cancel()
	}
	c.mu.Unlock()
}

// Invalidate removes a cache entry after its contents fail to decode.
func (c *DownloadCache) Invalidate(track Track) error {
	key := CacheKey(track)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active[key] > 0 {
		return errors.New("cannot invalidate an acquired cache entry")
	}
	err := os.Remove(filepath.Join(c.dir, key+".audio"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (c *DownloadCache) downloadOwner(ctx context.Context, track Track, key string, call *downloadCall) {
	select {
	case c.semaphore <- struct{}{}:
	case <-ctx.Done():
		call.err = ctx.Err()
		c.finishCall(key, call)
		return
	}
	defer func() { <-c.semaphore }()

	path := filepath.Join(c.dir, key+".audio")
	temp, err := os.CreateTemp(c.dir, key+".*.part")
	if err != nil {
		call.err = err
		c.finishCall(key, call)
		return
	}
	tempPath := temp.Name()
	_ = temp.Close()
	_ = os.Remove(tempPath)

	if call.prefetch {
		if downloader, ok := c.downloader.(PrefetchTrackAudioDownloader); ok {
			err = downloader.DownloadTrackPrefetch(ctx, track, tempPath)
		} else if downloader, ok := c.downloader.(TrackAudioDownloader); ok {
			err = downloader.DownloadTrack(ctx, track, tempPath)
		} else if downloader, ok := c.downloader.(PrefetchAudioDownloader); ok {
			err = downloader.DownloadPrefetch(ctx, track.URL, tempPath)
		} else {
			err = c.downloader.Download(ctx, track.URL, tempPath)
		}
	} else if downloader, ok := c.downloader.(TrackAudioDownloader); ok {
		err = downloader.DownloadTrack(ctx, track, tempPath)
	} else {
		err = c.downloader.Download(ctx, track.URL, tempPath)
	}
	if err == nil {
		info, statErr := os.Stat(tempPath)
		if statErr != nil || info.IsDir() || info.Size() < 1024 {
			err = errors.New("downloaded file failed cache validation")
		}
	}
	if err == nil {
		c.mu.Lock()
		if _, ok := c.pathLocked(key, path); ok {
			_ = os.Remove(tempPath)
			call.path = path
		} else {
			err = os.Rename(tempPath, path)
			if err == nil {
				call.path = path
			}
		}
		c.mu.Unlock()
		if err == nil {
			c.enforceLimit(key)
		}
	} else {
		_ = os.Remove(tempPath)
		c.log("download cache miss; complete download failed", "track", track.Title, "err", err)
		call.err = err
	}
	c.finishCall(key, call)
}

func (c *DownloadCache) finishCall(key string, call *downloadCall) {
	c.mu.Lock()
	if c.pending[key] == call {
		delete(c.pending, key)
	}
	if call.cancel != nil {
		call.cancel()
	}
	close(call.done)
	c.mu.Unlock()
}

func (c *DownloadCache) cleanupIncomplete() {
	matches, err := filepath.Glob(filepath.Join(c.dir, "*.part"))
	if err != nil {
		return
	}
	for _, path := range matches {
		_ = os.Remove(path)
	}
}

func (c *DownloadCache) enforceLimit(protectedKey string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	type item struct {
		path   string
		mod    time.Time
		size   int64
		active bool
	}
	items := make([]item, 0, len(entries))
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".audio" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		key := entry.Name()[:len(entry.Name())-len(".audio")]
		active := c.active[key] > 0
		items = append(items, item{filepath.Join(c.dir, entry.Name()), info.ModTime(), info.Size(), active})
		total += info.Size()
	}
	if total <= c.maxBytes {
		return
	}
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].mod.Before(items[i].mod) {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	for _, item := range items {
		if total <= c.maxBytes {
			break
		}
		key := filepath.Base(item.path)
		key = key[:len(key)-len(".audio")]
		if item.active || key == protectedKey {
			continue
		}
		if err := os.Remove(item.path); err == nil {
			total -= item.size
		}
	}
}

// Close is a resource cleanup hook for cache-prefetch integration.
func (c *DownloadCache) Close() {
	c.cleanupIncomplete()
}
