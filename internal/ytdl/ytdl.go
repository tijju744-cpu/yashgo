// Yash Go Music Bot
// File: internal/ytdl/ytdl.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Package ytdl wraps yt-dlp: searching, resolving playlists and obtaining
// direct audio stream urls.
package ytdl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// maxPlaylistTracks caps how many entries one playlist URL may add to a queue.
const maxPlaylistTracks = 50
const maxYTDLPOutputBytes = 32 << 20

// Info is a resolved track.
type Info struct {
	ID         string
	Title      string
	WebpageURL string
	Duration   time.Duration
	Uploader   string
	Artist     string
	Thumbnail  string
	Live       bool
}

// streamURLCacheTTL keeps resolved direct urls warm; YouTube links stay valid
// for hours, and a cached url makes a queued track start instantly.
const streamURLCacheTTL = 90 * time.Minute

type cachedStream struct {
	url     string
	expires time.Time
}

// searchCacheTTL makes a repeated search instant.
const searchCacheTTL = 5 * time.Minute
const searchAttemptTimeout = 15 * time.Second

type cachedSearch struct {
	infos   []Info
	expires time.Time
}

// Client shells out to yt-dlp.
type Client struct {
	path        string
	searchLimit int
	timeout     time.Duration
	log         *slog.Logger
	cookiesFile string

	mu       sync.Mutex
	cache    map[string]cachedStream
	pending  map[string]chan struct{}
	searches map[string]cachedSearch
}

// New builds a client. path may be a bare binary name found on PATH.
func New(path string, searchLimit int, log *slog.Logger) *Client {
	if strings.TrimSpace(path) == "" {
		path = "yt-dlp"
	}
	if searchLimit <= 0 {
		searchLimit = 5
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{
		path:        path,
		searchLimit: searchLimit,
		timeout:     60 * time.Second,
		log:         log,
		cache:       map[string]cachedStream{},
		pending:     map[string]chan struct{}{},
		searches:    map[string]cachedSearch{},
	}
}

// SetCookiesFile configures an optional local yt-dlp cookies file.
func (c *Client) SetCookiesFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		c.cookiesFile = ""
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("yt-dlp cookies file: %w", err)
	}
	if info.IsDir() {
		return errors.New("yt-dlp cookies file path is a directory")
	}
	c.cookiesFile = path
	return nil
}

func (c *Client) withCookies(args ...string) []string {
	if c.cookiesFile == "" {
		return args
	}
	return append([]string{"--cookies", c.cookiesFile}, args...)
}

// Version returns the installed yt-dlp version.
func (c *Client) Version(ctx context.Context) (string, error) {
	out, err := c.run(ctx, "--version")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// Search returns up to limit results for a free text query.
func (c *Client) Search(ctx context.Context, query string, limit int) ([]Info, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("empty search query")
	}
	if limit <= 0 || limit > 25 {
		limit = c.searchLimit
	}
	key := strings.ToLower(fmt.Sprintf("%d:%s", limit, query))
	if infos, ok := c.cachedSearch(key); ok {
		return infos, nil
	}

	target := fmt.Sprintf("ytsearch%d:%s", limit, query)
	// Flat extraction returns title/duration/uploader from the search page
	// itself; a full extraction per result is several times slower.
	infos, searchErr := c.searchOnce(ctx, target, limit, true)
	if searchErr != nil || len(infos) == 0 {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("yt-dlp: search: %w", ctx.Err())
		}
		if searchErr != nil {
			c.log.Debug("Innertube search failed; trying the default YouTube extractor", "err", searchErr)
		}
		fallbackInfos, fallbackErr := c.searchOnce(ctx, target, limit, false)
		if fallbackErr != nil {
			if searchErr != nil {
				return nil, fmt.Errorf("yt-dlp: Innertube search failed (%v); default search failed: %w", searchErr, fallbackErr)
			}
			return nil, fallbackErr
		}
		infos = fallbackInfos
	}
	c.storeSearch(key, infos)
	return infos, nil
}

func (c *Client) searchOnce(ctx context.Context, target string, limit int, innertube bool) ([]Info, error) {
	searchCtx, cancel := context.WithTimeout(ctx, searchAttemptTimeout)
	defer cancel()

	args := searchArgs(target, innertube)
	out, err := c.run(searchCtx, c.withCookies(args...)...)
	if err != nil {
		return nil, err
	}
	return decodeLines(out, limit)
}

func searchArgs(target string, innertube bool) []string {
	args := []string{
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "10",
		"--retries", "0",
		"--extractor-retries", "0",
	}
	if innertube {
		args = append(args, "--extractor-args", innertubeExtractorArgs)
	}
	return append(args, "--flat-playlist", "-j", "--", target)
}

func (c *Client) cachedSearch(key string) ([]Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.searches[key]
	if !ok || time.Now().After(entry.expires) {
		if ok {
			delete(c.searches, key)
		}
		return nil, false
	}
	return entry.infos, true
}

func (c *Client) storeSearch(key string, infos []Info) {
	if len(infos) == 0 {
		return
	}
	copied := make([]Info, len(infos))
	copy(copied, infos)
	c.mu.Lock()
	c.searches[key] = cachedSearch{infos: copied, expires: time.Now().Add(searchCacheTTL)}
	c.mu.Unlock()
}

// Resolve handles either a URL (video or playlist) or a search query.
func (c *Client) Resolve(ctx context.Context, target string, limit int) ([]Info, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, errors.New("empty query")
	}
	if isSpotifyTrackURL(target) {
		query, err := spotifyTrackQuery(ctx, target)
		if err != nil {
			return nil, err
		}
		return c.Search(ctx, query, limit)
	}
	if isURL(target) {
		return c.resolveURL(ctx, target)
	}
	return c.Search(ctx, target, limit)
}

// Recommendations uses YouTube's native radio/mix playlist for a fast,
// no-extra-search autoplay seed. It is a metadata-only operation.
func (c *Client) Recommendations(ctx context.Context, webpageURL string, limit int) ([]Info, error) {
	webpageURL = strings.TrimSpace(webpageURL)
	if limit <= 0 {
		limit = 25
	}
	id := ""
	if parsed, err := url.Parse(webpageURL); err == nil {
		if parsed.Hostname() == "youtu.be" {
			id = strings.Trim(parsed.Path, "/")
		} else if strings.Contains(strings.ToLower(parsed.Hostname()), "youtube.com") {
			id = parsed.Query().Get("v")
			if id == "" {
				parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
				if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
					id = parts[1]
				}
			}
		}
	}
	if id == "" && len(webpageURL) == 11 {
		id = webpageURL
	}
	if id == "" {
		return nil, errors.New("yt-dlp: recommendations require a YouTube track")
	}
	mixURL := "https://www.youtube.com/watch?v=" + id + "&list=RD" + id
	infos, err := c.resolveURL(ctx, mixURL)
	if err != nil {
		return nil, err
	}
	if len(infos) > limit {
		infos = infos[:limit]
	}
	return infos, nil
}

// ResolveAndStream resolves a single track and its direct audio URL together,
// avoiding a separate metadata lookup followed by a stream URL lookup.
func (c *Client) ResolveAndStream(ctx context.Context, target string) ([]Info, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, errors.New("empty query")
	}
	if isSpotifyTrackURL(target) {
		query, err := spotifyTrackQuery(ctx, target)
		if err != nil {
			return nil, err
		}
		target = query
	}
	if isURL(target) && isPlaylistURL(target) {
		return c.resolveURL(ctx, target)
	}

	originalTarget := target
	if !isURL(target) {
		key := strings.ToLower("1:" + target)
		if infos, ok := c.cachedSearch(key); ok && len(infos) > 0 {
			return infos[:1], nil
		}
		target = "ytsearch1:" + target
	}

	info, streamURL, err := c.resolveInfoStreamURL(ctx, target)
	if err == nil {
		c.storeURL(info.WebpageURL, streamURL)
		if strings.HasPrefix(target, "ytsearch1:") {
			c.storeSearch(strings.ToLower("1:"+strings.TrimPrefix(target, "ytsearch1:")), []Info{info})
		}
		return []Info{info}, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	c.log.Debug("combined track resolution unavailable; using standard resolution")
	return c.Resolve(ctx, originalTarget, 1)
}

func isSpotifyTrackURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		!strings.EqualFold(parsed.Hostname(), "open.spotify.com") {
		return false
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "track" && parts[i+1] != "" {
			return true
		}
	}
	return false
}

func spotifyTrackQuery(ctx context.Context, trackURL string) (string, error) {
	return spotifyTrackQueryWithClient(ctx, trackURL, &http.Client{Timeout: 5 * time.Second})
}

func spotifyTrackQueryWithClient(ctx context.Context, trackURL string, client *http.Client) (string, error) {
	if !isSpotifyTrackURL(trackURL) {
		return "", errors.New("yt-dlp: unsupported Spotify track URL")
	}
	requestURL := "https://open.spotify.com/oembed?url=" + url.QueryEscape(trackURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return "", fmt.Errorf("Spotify metadata request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("Spotify metadata request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("Spotify metadata request: unexpected status %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("Spotify metadata response: %w", err)
	}
	var result struct {
		Title string `json:"title"`
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", fmt.Errorf("Spotify metadata response: decode title: %w", err)
	}
	query := strings.TrimSpace(result.Title)
	if query == "" {
		return "", errors.New("Spotify metadata response: track title is empty")
	}
	return query, nil
}

func (c *Client) resolveURL(ctx context.Context, target string) ([]Info, error) {
	out, err := c.run(ctx, c.withCookies(
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15",
		"--playlist-end", strconv.Itoa(maxPlaylistTracks),
		"--dump-single-json", "--flat-playlist", "--", target,
	)...)
	if err != nil {
		return nil, err
	}

	var root rawInfo
	if err := json.Unmarshal(out, &root); err != nil {
		return nil, fmt.Errorf("yt-dlp: decode metadata: %w", err)
	}

	if len(root.Entries) == 0 {
		info := root.toInfo()
		if info.WebpageURL == "" {
			return nil, errors.New("yt-dlp: no playable result for that url")
		}
		return []Info{info}, nil
	}

	infos := make([]Info, 0, len(root.Entries))
	for _, entry := range root.Entries {
		info := entry.toInfo()
		if info.WebpageURL == "" || (info.Duration == 0 && !info.Live) {
			continue // unavailable, private or a live stream we can't seek
		}
		infos = append(infos, info)
		if len(infos) >= maxPlaylistTracks {
			break
		}
	}
	if len(infos) == 0 {
		return nil, errors.New("yt-dlp: the playlist has no playable tracks")
	}
	return infos, nil
}

func isPlaylistURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if parsed.Query().Get("list") != "" || parsed.Query().Get("playlist") != "" {
		return true
	}
	path := strings.ToLower(parsed.Path)
	return strings.Contains(path, "/sets/") || strings.Contains(path, "/playlist/")
}

func (c *Client) resolveInfoStreamURL(ctx context.Context, target string) (Info, string, error) {
	result, err := runExtractorAttempts(ctx, target, func(extra ...string) (resolvedStream, error) {
		info, streamURL, err := c.resolveInfoStreamURLWith(ctx, target, extra...)
		return resolvedStream{info: info, url: streamURL}, err
	})
	return result.info, result.url, err
}

func (c *Client) resolveInfoStreamURLWith(ctx context.Context, target string, extra ...string) (Info, string, error) {
	args := []string{
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15", "--retries", "1",
	}
	args = append(args, extra...)
	args = append(args, "--no-playlist", "-f", "bestaudio/best", "--dump-single-json", "--", target)
	args = c.withCookies(args...)
	out, err := c.run(ctx, args...)
	if err != nil {
		return Info{}, "", err
	}
	info, streamURL, err := parseStreamInfo(out)
	if err != nil {
		return Info{}, "", err
	}
	return info, streamURL, nil
}

func parseStreamInfo(out []byte) (Info, string, error) {
	var raw rawInfo
	if err := json.Unmarshal(out, &raw); err != nil {
		return Info{}, "", fmt.Errorf("yt-dlp: decode track info: %w", err)
	}
	for len(raw.Entries) > 0 {
		raw = raw.Entries[0]
	}
	info := raw.toInfo()
	streamURL := strings.TrimSpace(raw.URL)
	if info.WebpageURL == "" {
		return Info{}, "", errors.New("yt-dlp: no playable result for that query")
	}
	if !isURL(streamURL) {
		return Info{}, "", errors.New("yt-dlp: no direct audio url returned")
	}
	return info, streamURL, nil
}

// StreamURL returns a direct, temporary audio url ffmpeg can read. Resolved
// urls are cached so replays and prefetched tracks start without waiting.
func (c *Client) StreamURL(ctx context.Context, webpageURL string) (string, error) {
	for {
		if url, ok := c.cachedURL(webpageURL); ok {
			return url, nil
		}
		done, owner := c.beginPending(webpageURL)
		if !owner {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-done:
				continue
			}
		}
		url, err := c.resolveStreamURL(ctx, webpageURL)
		if err == nil {
			c.storeURL(webpageURL, url)
		}
		c.finishPending(webpageURL, done)
		return url, err
	}
}

// InvalidateStreamURL removes a resolved direct URL so the next playback
// attempt resolves a fresh signed stream.
func (c *Client) InvalidateStreamURL(webpageURL string) {
	c.mu.Lock()
	delete(c.cache, strings.TrimSpace(webpageURL))
	c.mu.Unlock()
}

// Download writes a complete finite-duration audio file to outputPath. The
// caller owns the destination and should use a temporary file plus atomic
// rename so incomplete downloads never become cache entries.
func (c *Client) Download(ctx context.Context, webpageURL, outputPath string) error {
	return c.download(ctx, webpageURL, outputPath, false)
}

// DownloadPrefetch limits background downloads so they are less likely to
// compete with audio currently being streamed.
func (c *Client) DownloadPrefetch(ctx context.Context, webpageURL, outputPath string) error {
	return c.download(ctx, webpageURL, outputPath, true)
}

func (c *Client) download(ctx context.Context, webpageURL, outputPath string, prefetch bool) error {
	webpageURL = strings.TrimSpace(webpageURL)
	outputPath = strings.TrimSpace(outputPath)
	if webpageURL == "" {
		return errors.New("yt-dlp: empty download url")
	}
	if outputPath == "" {
		return errors.New("yt-dlp: empty download path")
	}

	args := downloadArgs(webpageURL, outputPath, prefetch)
	out, err := c.run(ctx, c.withCookies(args...)...)
	if err != nil {
		return err
	}
	reportedPath := strings.TrimSpace(string(out))
	if reportedPath != "" {
		reportedPath = strings.TrimSpace(strings.Split(reportedPath, "\n")[len(strings.Split(reportedPath, "\n"))-1])
		if reportedPath != "" && reportedPath != outputPath {
			reportedInfo, statErr := os.Stat(reportedPath)
			if statErr == nil && !reportedInfo.IsDir() {
				if err := os.Rename(reportedPath, outputPath); err != nil {
					return fmt.Errorf("yt-dlp: finalize downloaded file: %w", err)
				}
			}
		}
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		return fmt.Errorf("yt-dlp: downloaded file missing: %w", err)
	}
	if info.Size() < 1024 {
		return errors.New("yt-dlp: downloaded audio file is incomplete")
	}
	return nil
}

func downloadArgs(webpageURL, outputPath string, prefetch bool) []string {
	args := []string{
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15", "--retries", "2",
		"--no-playlist", "--no-part",
		"-f", "bestaudio[ext=m4a]/bestaudio/best",
		"--continue", "-o", outputPath,
		"--print", "after_move:filepath",
		"--", webpageURL,
	}
	if prefetch {
		args = append([]string{"--limit-rate", "256K"}, args...)
	}
	return args
}

// VideoStreamURL returns a direct video url for a Telegram call presentation.
func (c *Client) VideoStreamURL(ctx context.Context, webpageURL string) (string, error) {
	url, err := c.streamURLWithFormat(ctx, webpageURL, "bestvideo[height<=720]/best[height<=720]/bestvideo/best")
	if err != nil {
		return "", err
	}
	return url, nil
}

// Prefetch resolves a track's stream url in the background so playback can
// start immediately when the queue reaches it.
func (c *Client) Prefetch(ctx context.Context, webpageURL string) {
	webpageURL = strings.TrimSpace(webpageURL)
	if webpageURL == "" {
		return
	}
	if _, ok := c.cachedURL(webpageURL); ok {
		return
	}
	done, owner := c.beginPending(webpageURL)
	if !owner {
		return
	}
	defer c.finishPending(webpageURL, done)

	prefetchCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	url, err := c.resolveStreamURL(prefetchCtx, webpageURL)
	if err != nil {
		c.log.Debug("prefetch failed", "url", webpageURL, "err", err)
		return
	}
	c.storeURL(webpageURL, url)
}

func (c *Client) cachedURL(webpageURL string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.cache[webpageURL]
	if !ok || time.Now().After(entry.expires) {
		if ok {
			delete(c.cache, webpageURL)
		}
		return "", false
	}
	return entry.url, true
}

func (c *Client) storeURL(webpageURL, url string) {
	if url == "" {
		return
	}
	c.mu.Lock()
	c.cache[webpageURL] = cachedStream{url: url, expires: time.Now().Add(streamURLCacheTTL)}
	c.mu.Unlock()
}

func (c *Client) beginPending(webpageURL string) (chan struct{}, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if done, busy := c.pending[webpageURL]; busy {
		return done, false
	}
	done := make(chan struct{})
	c.pending[webpageURL] = done
	return done, true
}

func (c *Client) finishPending(webpageURL string, done chan struct{}) {
	c.mu.Lock()
	if c.pending[webpageURL] == done {
		delete(c.pending, webpageURL)
		close(done)
	}
	c.mu.Unlock()
}

// The fast Android Innertube attempt skips webpage/config bootstrap. If it
// fails, retry Android with the bootstrap enabled before yt-dlp's default clients.
const fastExtractorArgs = "youtube:player_client=android;player_skip=webpage,configs"
const innertubeExtractorArgs = "youtube:player_client=android"

func (c *Client) resolveStreamURL(ctx context.Context, webpageURL string) (string, error) {
	result, err := runExtractorAttempts(ctx, webpageURL, func(extra ...string) (resolvedStream, error) {
		streamURL, err := c.streamURLWith(ctx, webpageURL, extra...)
		return resolvedStream{url: streamURL}, err
	})
	return result.url, err
}

type resolvedStream struct {
	info Info
	url  string
}

type extractorAttempt struct {
	name string
	args []string
}

func extractorAttempts(target string) []extractorAttempt {
	if !isYouTubeTarget(target) {
		return []extractorAttempt{{name: "yt-dlp default"}}
	}
	return []extractorAttempt{
		{
			name: "fast Android Innertube",
			args: []string{"--extractor-args", fastExtractorArgs},
		},
		{
			name: "Android Innertube",
			args: []string{"--extractor-args", innertubeExtractorArgs},
		},
		{name: "yt-dlp default"},
	}
}

func isYouTubeTarget(target string) bool {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(strings.ToLower(target), "ytsearch") {
		return true
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "youtu.be" || host == "youtube.com" || strings.HasSuffix(host, ".youtube.com")
}

func runExtractorAttempts(
	ctx context.Context,
	target string,
	resolve func(...string) (resolvedStream, error),
) (resolvedStream, error) {
	failures := make([]error, 0, 3)
	for _, attempt := range extractorAttempts(target) {
		if err := ctx.Err(); err != nil {
			return resolvedStream{}, err
		}
		result, err := resolve(attempt.args...)
		if ctx.Err() != nil {
			return resolvedStream{}, ctx.Err()
		}
		if err == nil && result.url != "" {
			return result, nil
		}
		if err == nil {
			err = errors.New("no stream URL returned")
		}
		failures = append(failures, fmt.Errorf("%s: %w", attempt.name, err))
	}
	return resolvedStream{}, fmt.Errorf("yt-dlp: extraction attempts failed: %w", errors.Join(failures...))
}

func (c *Client) streamURLWith(ctx context.Context, webpageURL string, extra ...string) (string, error) {
	return c.streamURLWithFormat(ctx, webpageURL, "bestaudio/best", extra...)
}

func (c *Client) streamURLWithFormat(ctx context.Context, webpageURL, format string, extra ...string) (string, error) {
	args := []string{
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15", "--retries", "1",
	}
	args = append(args, extra...)
	args = append(args, "--no-playlist", "-f", format, "-g", "--", webpageURL)
	args = c.withCookies(args...)

	out, err := c.run(ctx, args...)
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
			return line, nil
		}
	}
	return "", errors.New("yt-dlp: no stream url returned")
}

func (c *Client) run(ctx context.Context, args ...string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, c.path, args...)
	stdout := &limitedOutput{limit: maxYTDLPOutputBytes}
	stderr := &limitedOutput{limit: 64 << 10, tail: true}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("yt-dlp: %w", ctx.Err())
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("yt-dlp: timed out after %s", c.timeout)
		}
		msg := lastLines(stderr.String(), 3)
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("yt-dlp: %s", msg)
	}
	if stdout.exceeded {
		return nil, fmt.Errorf("yt-dlp: output exceeds %d MiB limit", maxYTDLPOutputBytes>>20)
	}
	return stdout.Bytes(), nil
}

type limitedOutput struct {
	bytes.Buffer
	limit    int
	exceeded bool
	tail     bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	n := len(p)
	if b.tail {
		_, _ = b.Buffer.Write(p)
		if b.Len() > b.limit {
			trimmed := b.Bytes()[b.Len()-b.limit:]
			kept := append([]byte(nil), trimmed...)
			b.Reset()
			_, _ = b.Buffer.Write(kept)
		}
		return n, nil
	}
	remaining := b.limit - b.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.Buffer.Write(p[:remaining])
			b.exceeded = true
		} else {
			_, _ = b.Buffer.Write(p)
		}
	} else if len(p) > 0 {
		b.exceeded = true
	}
	return n, nil
}

func decodeLines(out []byte, limit int) ([]Info, error) {
	dec := json.NewDecoder(bytes.NewReader(out))
	infos := make([]Info, 0, limit)
	for {
		var raw rawInfo
		if err := dec.Decode(&raw); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("yt-dlp: decode result: %w", err)
		}
		info := raw.toInfo()
		if info.WebpageURL == "" {
			continue
		}
		infos = append(infos, info)
		if limit > 0 && len(infos) >= limit {
			break
		}
	}
	if len(infos) == 0 {
		return nil, errors.New("yt-dlp: no results")
	}
	return infos, nil
}

type rawInfo struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	URL        string    `json:"url"`
	WebpageURL string    `json:"webpage_url"`
	Uploader   string    `json:"uploader"`
	Channel    string    `json:"channel"`
	Artist     string    `json:"artist"`
	Creator    string    `json:"creator"`
	Thumbnail  string    `json:"thumbnail"`
	Duration   float64   `json:"duration"`
	IsLive     bool      `json:"is_live"`
	Entries    []rawInfo `json:"entries"`
}

func (r rawInfo) toInfo() Info {
	uploader := r.Uploader
	if uploader == "" {
		uploader = r.Channel
	}
	artist := firstNonEmpty(r.Artist, r.Creator)
	return Info{
		ID:         r.ID,
		Title:      firstNonEmpty(r.Title, "Unknown title"),
		WebpageURL: r.webpage(),
		Duration:   time.Duration(r.Duration * float64(time.Second)),
		Uploader:   uploader,
		Artist:     artist,
		Thumbnail:  r.Thumbnail,
		Live:       r.IsLive,
	}
}

func (r rawInfo) webpage() string {
	if r.WebpageURL != "" {
		return r.WebpageURL
	}
	if isURL(r.URL) {
		return r.URL
	}
	if r.ID != "" && len(r.ID) == 11 {
		return "https://www.youtube.com/watch?v=" + r.ID
	}
	if isURL(r.ID) {
		return r.ID
	}
	return ""
}

func isURL(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, " | "))
}
