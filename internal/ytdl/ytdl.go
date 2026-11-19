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
	"os/exec"
	"strings"
	"sync"
	"time"
)

// maxPlaylistTracks caps how many entries one playlist URL may add to a queue.
const maxPlaylistTracks = 50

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
	out, err := c.run(ctx,
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15",
		"--flat-playlist",
		"-j", "--", target,
	)
	if err != nil {
		return nil, err
	}
	infos, err := decodeLines(out, limit)
	if err != nil {
		return nil, err
	}
	c.storeSearch(key, infos)
	return infos, nil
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
	if isURL(target) {
		return c.resolveURL(ctx, target)
	}
	return c.Search(ctx, target, limit)
}

func (c *Client) resolveURL(ctx context.Context, target string) ([]Info, error) {
	out, err := c.run(ctx,
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "15",
		"--dump-single-json", "--flat-playlist", "--", target,
	)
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

// fastExtractorArgs skips the webpage/config bootstrap and uses the Android
// client, which resolves a direct audio url faster than the default web client.
const fastExtractorArgs = "youtube:player_client=android;player_skip=webpage,configs"

func (c *Client) resolveStreamURL(ctx context.Context, webpageURL string) (string, error) {
	url, fastErr := c.streamURLWith(ctx, webpageURL, "--extractor-args", fastExtractorArgs)
	if fastErr == nil && url != "" {
		return url, nil
	}
	url, err := c.streamURLWith(ctx, webpageURL)
	if err != nil {
		if fastErr != nil {
			return "", fastErr
		}
		return "", err
	}
	return url, nil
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
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("yt-dlp: timed out after %s", c.timeout)
		}
		msg := lastLines(stderr.String(), 3)
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("yt-dlp: %s", msg)
	}
	return stdout.Bytes(), nil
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
