package music

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type countingDownloader struct {
	mu    sync.Mutex
	calls int
	wait  chan struct{}
}

type prefetchCountingDownloader struct {
	countingDownloader
	prefetchCalls int
}

type trackCountingDownloader struct {
	trackCalls         int
	prefetchTrackCalls int
}

func (d *trackCountingDownloader) Download(_ context.Context, _ string, outputPath string) error {
	return os.WriteFile(outputPath, make([]byte, 4096), 0o600)
}

func (d *trackCountingDownloader) DownloadTrack(ctx context.Context, _ Track, outputPath string) error {
	d.trackCalls++
	return d.Download(ctx, "", outputPath)
}

func (d *trackCountingDownloader) DownloadTrackPrefetch(ctx context.Context, track Track, outputPath string) error {
	d.prefetchTrackCalls++
	return d.DownloadTrack(ctx, track, outputPath)
}

func (d *prefetchCountingDownloader) DownloadPrefetch(ctx context.Context, _ string, outputPath string) error {
	d.mu.Lock()
	d.prefetchCalls++
	d.mu.Unlock()
	return d.Download(ctx, "", outputPath)
}

func (d *prefetchCountingDownloader) prefetchCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.prefetchCalls
}

func (d *countingDownloader) Download(ctx context.Context, _ string, outputPath string) error {
	d.mu.Lock()
	d.calls++
	d.mu.Unlock()
	if d.wait != nil {
		select {
		case <-d.wait:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return os.WriteFile(outputPath, make([]byte, 4096), 0o600)
}

func (d *countingDownloader) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

func TestDownloadCacheUsesStableKeyAndAtomicFile(t *testing.T) {
	dir := t.TempDir()
	downloader := &countingDownloader{}
	cache, err := NewDownloadCache(dir, 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/test-track", Title: "Test"}

	first, err := cache.Download(context.Background(), track)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cache.Download(context.Background(), track)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("cache paths differ: %q != %q", first, second)
	}
	if downloader.count() != 1 {
		t.Fatalf("download calls = %d, want 1", downloader.count())
	}
	if _, err := os.Stat(filepath.Join(dir, "*.part")); err == nil {
		t.Fatal("unexpected temporary cache match")
	}
}

func TestDownloadCacheUsesPrefetchDownloader(t *testing.T) {
	downloader := &prefetchCountingDownloader{}
	cache, err := NewDownloadCache(t.TempDir(), 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := cache.Prefetch(context.Background(), Track{URL: "https://youtu.be/prefetch"}); err != nil {
		t.Fatal(err)
	}
	if downloader.prefetchCount() != 1 || downloader.count() != 1 {
		t.Fatalf("prefetch calls = %d, download calls = %d; want 1 each", downloader.prefetchCount(), downloader.count())
	}
}

func TestDownloadCachePassesTrackToTrackAwareDownloader(t *testing.T) {
	downloader := &trackCountingDownloader{}
	cache, err := NewDownloadCache(t.TempDir(), 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Download(context.Background(), Track{URL: "tgprofileaudio://42/10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Prefetch(context.Background(), Track{URL: "tgprofileaudio://42/11"}); err != nil {
		t.Fatal(err)
	}
	if downloader.trackCalls != 2 {
		t.Fatalf("track download calls = %d, want 2", downloader.trackCalls)
	}
	if downloader.prefetchTrackCalls != 1 {
		t.Fatalf("track prefetch calls = %d, want 1", downloader.prefetchTrackCalls)
	}
}

func TestDownloadCachePreventsDuplicateDownloads(t *testing.T) {
	dir := t.TempDir()
	wait := make(chan struct{})
	downloader := &countingDownloader{wait: wait}
	cache, err := NewDownloadCache(dir, 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/duplicate", Title: "Duplicate"}

	results := make(chan string, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			path, downloadErr := cache.Download(context.Background(), track)
			results <- path
			errs <- downloadErr
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(wait)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
		_ = <-results
	}
	if downloader.count() != 1 {
		t.Fatalf("download calls = %d, want 1", downloader.count())
	}
}

func TestLiveTrackNeverDownloads(t *testing.T) {
	downloader := &countingDownloader{}
	cache, err := NewDownloadCache(t.TempDir(), 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.Download(context.Background(), Track{URL: "https://example.com/live", Live: true}); err == nil {
		t.Fatal("live track was accepted for complete download")
	}
	if downloader.count() != 0 {
		t.Fatalf("live track caused %d download calls", downloader.count())
	}
}

func TestDownloadCacheWaiterCancellationDoesNotCancelOtherCaller(t *testing.T) {
	wait := make(chan struct{})
	downloader := &countingDownloader{wait: wait}
	cache, err := NewDownloadCache(t.TempDir(), 1024*1024, time.Hour, downloader)
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/shared-download", Title: "Shared"}
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstDone := make(chan error, 1)
	go func() {
		_, err := cache.Download(firstCtx, track)
		firstDone <- err
	}()
	deadline := time.Now().Add(time.Second)
	for downloader.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if downloader.count() != 1 {
		t.Fatal("first download did not start")
	}

	secondDone := make(chan error, 1)
	go func() {
		_, err := cache.Download(context.Background(), track)
		secondDone <- err
	}()
	key := CacheKey(track)
	deadline = time.Now().Add(time.Second)
	for {
		cache.mu.Lock()
		call := cache.pending[key]
		joined := call != nil && call.waiters >= 2
		cache.mu.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("second caller did not join the pending download")
		}
		time.Sleep(time.Millisecond)
	}
	cancelFirst()
	if err := <-firstDone; err == nil {
		t.Fatal("canceled caller returned nil")
	}
	close(wait)
	if err := <-secondDone; err != nil {
		t.Fatalf("remaining caller lost shared download: %v", err)
	}
	if got := downloader.count(); got != 1 {
		t.Fatalf("shared download called %d times, want 1", got)
	}
}

func TestDownloadCacheCanInvalidateBadEntry(t *testing.T) {
	cache, err := NewDownloadCache(t.TempDir(), 1024*1024, time.Hour, &countingDownloader{})
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/bad-audio"}
	if _, err := cache.Download(context.Background(), track); err != nil {
		t.Fatal(err)
	}
	if err := cache.Invalidate(track); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}
	if _, ok := cache.Path(track); ok {
		t.Fatal("invalidated cache entry is still available")
	}
}

func TestAcquireProtectsEntryFromEviction(t *testing.T) {
	dir := t.TempDir()
	cache, err := NewDownloadCache(dir, 1024, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/active"}
	path := filepath.Join(dir, CacheKey(track)+".audio")
	if err := os.WriteFile(path, make([]byte, 2048), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := cache.Acquire(track); !ok {
		t.Fatal("Acquire rejected a valid cache entry")
	}
	defer cache.Release(track)

	cache.enforceLimit("")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("active cache entry was evicted: %v", err)
	}
}

func TestDownloadCacheKeepsNewEntryAvailableWhenItExceedsLimit(t *testing.T) {
	cache, err := NewDownloadCache(t.TempDir(), 1024, time.Hour, &countingDownloader{})
	if err != nil {
		t.Fatal(err)
	}
	track := Track{URL: "https://youtu.be/over-limit"}
	path, err := cache.Download(context.Background(), track)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Download returned an unavailable cache path: %v", err)
	}
}
