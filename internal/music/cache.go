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
	done   chan struct{}
	path   string
	err    error
	cancel context.CancelFunc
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
	path := filepath.Join(c.dir, key+".audio")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() < 1024 {
		return "", false
	}
	if time.Since(info.ModTime()) > c.ttl {
		c.mu.Lock()
		active := c.active[key] > 0
		c.mu.Unlock()
		if !active {
			_ = os.Remove(path)
		}
		return "", false
	}
	return path, true
}

func (c *DownloadCache) Acquire(track Track) (string, bool) {
	path, ok := c.Path(track)
	if !ok {
		return "", false
	}
	key := CacheKey(track)
	c.mu.Lock()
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
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-call.done:
			if call.err != nil {
				return "", call.err
			}
			return call.path, nil
		}
	}
	call := &downloadCall{done: make(chan struct{})}
	callCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	call.cancel = cancel
	c.pending[key] = call
	c.mu.Unlock()

	go c.downloadOwner(callCtx, track, key, call)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-call.done:
		if call.err != nil {
			return "", call.err
		}
		return call.path, nil
	}
}

// Cancel aborts a pending download for one track.
func (c *DownloadCache) Cancel(track Track) {
	key := CacheKey(track)
	c.mu.Lock()
	call := c.pending[key]
	c.mu.Unlock()
	if call != nil && call.cancel != nil {
		call.cancel()
	}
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

	err = c.downloader.Download(ctx, track.URL, tempPath)
	if err == nil {
		info, statErr := os.Stat(tempPath)
		if statErr != nil || info.IsDir() || info.Size() < 1024 {
			err = errors.New("downloaded file failed cache validation")
		}
	}
	if err == nil {
		if _, ok := c.Path(track); ok {
			_ = os.Remove(tempPath)
			call.path, _ = c.Path(track)
		} else {
			err = os.Rename(tempPath, path)
			if err == nil {
				call.path = path
				c.enforceLimit()
			}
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
	callCopy := *call
	_ = callCopy
	if c.pending[key] == call {
		delete(c.pending, key)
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

func (c *DownloadCache) enforceLimit() {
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
		c.mu.Lock()
		active := c.active[key] > 0
		c.mu.Unlock()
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
		if item.active {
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
