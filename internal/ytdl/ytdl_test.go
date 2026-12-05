// Yash Go Music Bot
// File: internal/ytdl/ytdl_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package ytdl

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type ytdlRoundTripFunc func(*http.Request) (*http.Response, error)

func (f ytdlRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLimitedOutputBoundsOutputAndReportsTruncation(t *testing.T) {
	output := &limitedOutput{limit: 4}
	written, err := output.Write([]byte("abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	if written != 6 {
		t.Fatalf("Write returned %d bytes, want full write count 6", written)
	}
	if !output.exceeded {
		t.Fatal("limited output did not report truncation")
	}
	if !bytes.Equal(output.Bytes(), []byte("abcd")) {
		t.Fatalf("limited output = %q, want %q", output.Bytes(), "abcd")
	}

	tail := &limitedOutput{limit: 4, tail: true}
	if _, err := tail.Write([]byte("abcdef")); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(tail.Bytes(), []byte("cdef")) {
		t.Fatalf("stderr tail = %q, want %q", tail.Bytes(), "cdef")
	}
}

func TestSetCookiesFileAddsArgumentWithoutSplittingPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookies file.txt")
	if err := os.WriteFile(path, []byte("# Netscape HTTP Cookie File\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	client := New("yt-dlp", 1, nil)
	if err := client.SetCookiesFile(path); err != nil {
		t.Fatal(err)
	}
	got := client.withCookies("--dump-single-json", "--", "https://example.com/video")
	want := []string{"--cookies", path, "--dump-single-json", "--", "https://example.com/video"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("yt-dlp args = %#v, want %#v", got, want)
	}
}

func TestSetCookiesFileRejectsDirectory(t *testing.T) {
	client := New("yt-dlp", 1, nil)
	if err := client.SetCookiesFile(t.TempDir()); err == nil {
		t.Fatal("SetCookiesFile accepted a directory")
	}
}

func TestSearchArgsUseInnertubeAndFlatResults(t *testing.T) {
	got := searchArgs("ytsearch5:lofi", true)
	want := []string{
		"--no-warnings", "--ignore-config", "--no-progress",
		"--socket-timeout", "10",
		"--retries", "0",
		"--extractor-retries", "0",
		"--extractor-args", innertubeExtractorArgs,
		"--flat-playlist", "-j", "--", "ytsearch5:lofi",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("search args = %#v, want %#v", got, want)
	}
}

func TestDownloadArgsLimitOnlyBackgroundPrefetch(t *testing.T) {
	regular := downloadArgs("https://example.com/track", "track.audio", false)
	if len(regular) > 1 && regular[0] == "--limit-rate" {
		t.Fatal("foreground download unexpectedly has a bandwidth limit")
	}
	prefetch := downloadArgs("https://example.com/track", "track.audio", true)
	if len(prefetch) < 2 || prefetch[0] != "--limit-rate" || prefetch[1] != "256K" {
		t.Fatalf("prefetch bandwidth arguments = %#v, want --limit-rate 256K", prefetch)
	}
}

func TestParseStreamInfo(t *testing.T) {
	info, streamURL, err := parseStreamInfo([]byte(`{
		"title":"Track",
		"webpage_url":"https://www.youtube.com/watch?v=abc",
		"url":"https://audio.example/stream"
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "Track" {
		t.Fatalf("Title = %q, want Track", info.Title)
	}
	if streamURL != "https://audio.example/stream" {
		t.Fatalf("stream URL = %q", streamURL)
	}
}

func TestParseStreamInfoUsesFirstSearchResult(t *testing.T) {
	info, streamURL, err := parseStreamInfo([]byte(`{
		"entries":[
			{"title":"First","webpage_url":"https://example.com/first","url":"https://audio.example/first"},
			{"title":"Second","webpage_url":"https://example.com/second","url":"https://audio.example/second"}
		]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if info.Title != "First" || streamURL != "https://audio.example/first" {
		t.Fatalf("resolved info = %#v, stream URL = %q", info, streamURL)
	}
}

func TestRunExtractorAttemptsFallsBackThroughAndroidInnertube(t *testing.T) {
	var got [][]string
	result, err := runExtractorAttempts(context.Background(), "https://www.youtube.com/watch?v=abc", func(args ...string) (resolvedStream, error) {
		got = append(got, append([]string(nil), args...))
		if len(got) < 3 {
			return resolvedStream{}, errors.New("extractor attempt failed")
		}
		return resolvedStream{url: "https://audio.example/stream"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	want := [][]string{
		{"--extractor-args", fastExtractorArgs},
		{"--extractor-args", innertubeExtractorArgs},
		nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("extractor attempts = %#v, want %#v", got, want)
	}
	if result.url != "https://audio.example/stream" {
		t.Fatalf("stream URL = %q", result.url)
	}
}

func TestRunExtractorAttemptsStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := runExtractorAttempts(ctx, "https://www.youtube.com/watch?v=abc", func(...string) (resolvedStream, error) {
		calls++
		cancel()
		return resolvedStream{}, errors.New("request cancelled")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("resolution error = %v, want context cancellation", err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", calls)
	}
}

func TestRunExtractorAttemptsSkipsInnertubeForNonYouTube(t *testing.T) {
	calls := 0
	_, err := runExtractorAttempts(context.Background(), "https://soundcloud.com/artist/track", func(args ...string) (resolvedStream, error) {
		calls++
		if len(args) != 0 {
			t.Fatalf("extractor arguments = %#v, want yt-dlp defaults", args)
		}
		return resolvedStream{url: "https://audio.example/stream"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", calls)
	}
}

func TestIsPlaylistURL(t *testing.T) {
	if !isPlaylistURL("https://www.youtube.com/watch?v=abc&list=playlist") {
		t.Fatal("YouTube playlist URL was not detected")
	}
	if !isPlaylistURL("https://soundcloud.com/artist/sets/collection") {
		t.Fatal("SoundCloud set URL was not detected")
	}
	if isPlaylistURL("https://www.youtube.com/watch?v=abc") {
		t.Fatal("single video URL was detected as a playlist")
	}
}

func TestIsSpotifyTrackURL(t *testing.T) {
	if !isSpotifyTrackURL("https://open.spotify.com/intl-en/track/abc123?si=share") {
		t.Fatal("Spotify track URL was not detected")
	}
	if isSpotifyTrackURL("https://open.spotify.com/playlist/abc123") {
		t.Fatal("Spotify playlist URL was detected as a track")
	}
	if isSpotifyTrackURL("https://example.com/track/abc123") {
		t.Fatal("non-Spotify URL was detected as a track")
	}
}

func TestSpotifyTrackQueryUsesOEmbedTitle(t *testing.T) {
	trackURL := "https://open.spotify.com/track/abc123?si=share"
	client := &http.Client{Transport: ytdlRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "open.spotify.com" || req.URL.Path != "/oembed" {
			t.Errorf("oEmbed request URL = %q, want Spotify oEmbed endpoint", req.URL)
		}
		if got := req.URL.Query().Get("url"); got != trackURL {
			t.Errorf("oEmbed track URL = %q, want %q", got, trackURL)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Body:       io.NopCloser(strings.NewReader(`{"title":"  Nit Khair Manga  "}`)),
			Header:     make(http.Header),
		}, nil
	})}

	query, err := spotifyTrackQueryWithClient(context.Background(), trackURL, client)
	if err != nil {
		t.Fatal(err)
	}
	if query != "Nit Khair Manga" {
		t.Fatalf("Spotify search query = %q, want %q", query, "Nit Khair Manga")
	}
}

func TestRawInfoMapsArtistMetadata(t *testing.T) {
	tests := []struct {
		name string
		raw  rawInfo
		want string
	}{
		{name: "artist", raw: rawInfo{Artist: "Arijit Singh", Creator: "Creator"}, want: "Arijit Singh"},
		{name: "creator fallback", raw: rawInfo{Creator: "Shreya Ghoshal"}, want: "Shreya Ghoshal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.raw.toInfo().Artist; got != tt.want {
				t.Fatalf("Artist = %q, want %q", got, tt.want)
			}
		})
	}
}
