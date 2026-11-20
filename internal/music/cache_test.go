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
