// Yash Go Music Bot
// File: internal/telegram/thumbnail.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gomusicbot/internal/music"
)

const (
	maxThumbnailSize     = 4 << 20
	trackThumbnailWait   = 10 * time.Second
	thumbnailQualityWait = 300 * time.Millisecond
)

func loadTrackThumbnail(ctx context.Context, rawURL string) (image.Image, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse thumbnail URL: %w", err)
	}
	if !trustedThumbnailURL(parsed) {
		return nil, errors.New("thumbnail URL is not from a supported image host")
	}

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := &http.Client{
		Timeout: 8 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 || !trustedThumbnailURL(req.URL) {
				return errors.New("thumbnail redirect is not allowed")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("build thumbnail request: %w", err)
	}
	req.Header.Set("Accept", "image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MusicBot/1.0)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch thumbnail: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("fetch thumbnail: unexpected status %s", resp.Status)
	}
	if resp.ContentLength > maxThumbnailSize {
		return nil, errors.New("thumbnail exceeds the 4 MiB limit")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbnailSize+1))
	if err != nil {
		return nil, fmt.Errorf("read thumbnail: %w", err)
	}
	if len(data) > maxThumbnailSize {
		return nil, errors.New("thumbnail exceeds the 4 MiB limit")
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode thumbnail header: %w", err)
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > 4096 || config.Height > 4096 {
		return nil, errors.New("thumbnail dimensions are outside the supported range")
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode thumbnail: %w", err)
	}
	return decoded, nil
}

func loadBestTrackThumbnail(ctx context.Context, track music.Track) (image.Image, error) {
	ctx, cancel := context.WithTimeout(ctx, trackThumbnailWait)
	defer cancel()

	youtubeURLs := youtubeThumbnailURLs(track.URL)
	candidates := make([]string, 0, len(youtubeURLs)+1)
	if track.Thumbnail != "" {
		candidates = append(candidates, track.Thumbnail)
	}
	if len(youtubeURLs) > 0 {
		candidates = append(candidates, youtubeURLs[0])
	}
	if len(youtubeURLs) > 1 {
		candidates = append(candidates, youtubeURLs[1])
	}
	return loadBestThumbnailFromURLs(ctx, candidates, loadTrackThumbnail)
}

func loadBestThumbnailFromURLs(
	ctx context.Context,
	candidates []string,
	fetch func(context.Context, string) (image.Image, error),
) (image.Image, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	type thumbnailResult struct {
		cover image.Image
		err   error
	}
	results := make(chan thumbnailResult, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, rawURL := range candidates {
		if rawURL == "" || seen[rawURL] {
			continue
		}
		seen[rawURL] = true
		go func(rawURL string) {
			cover, err := fetch(ctx, rawURL)
			results <- thumbnailResult{cover: cover, err: err}
		}(rawURL)
	}
	var best image.Image
	var lastErr error
	var qualityWait <-chan time.Time
	for remaining := len(seen); remaining > 0; remaining-- {
		select {
		case <-ctx.Done():
			if best != nil {
				return best, nil
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, ctx.Err()
		case <-qualityWait:
			return best, nil
		case result := <-results:
			if result.cover != nil {
				best = preferHigherResolutionThumbnail(best, result.cover)
				if qualityWait == nil {
					qualityWait = time.After(thumbnailQualityWait)
				}
			}
			if result.err != nil {
				lastErr = result.err
			}
		}
	}
	if best != nil {
		return best, nil
	}
	return nil, lastErr
}

func preferHigherResolutionThumbnail(current, candidate image.Image) image.Image {
	if candidate == nil {
		return current
	}
	if current == nil {
		return candidate
	}
	currentArea := int64(current.Bounds().Dx()) * int64(current.Bounds().Dy())
	candidateArea := int64(candidate.Bounds().Dx()) * int64(candidate.Bounds().Dy())
	if candidateArea > currentArea {
		return candidate
	}
	return current
}

func trustedThumbnailHost(host string) bool {
	if host == "img.youtube.com" {
		return true
	}
	for _, suffix := range []string{"ytimg.com", "ggpht.com", "sndcdn.com", "bcbits.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func youtubeThumbnailURL(rawURL string) string {
	id := youtubeVideoID(rawURL)
	if id == "" {
		return ""
	}
	return "https://i.ytimg.com/vi/" + id + "/maxresdefault.jpg"
}

func youtubeThumbnailURLs(rawURL string) []string {
	id := youtubeVideoID(rawURL)
	if id == "" {
		return nil
	}
	base := "https://i.ytimg.com/vi/" + id + "/"
	return []string{base + "maxresdefault.jpg", base + "hqdefault.jpg"}
}

func youtubeVideoID(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	var id string
	switch {
	case host == "youtu.be":
		id = strings.Trim(parsed.Path, "/")
	case host == "youtube.com" || strings.HasSuffix(host, ".youtube.com"):
		id = parsed.Query().Get("v")
		if id == "" {
			parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
			if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "live" || parts[0] == "embed") {
				id = parts[1]
			}
		}
	default:
		return ""
	}
	if len(id) != 11 {
		return ""
	}
	for _, char := range id {
		if (char < 'a' || char > 'z') && (char < 'A' || char > 'Z') &&
			(char < '0' || char > '9') && char != '-' && char != '_' {
			return ""
		}
	}
	return id
}

func trustedThumbnailURL(parsed *url.URL) bool {
	if parsed == nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return false
	}
	return trustedThumbnailHost(strings.ToLower(parsed.Hostname()))
}
