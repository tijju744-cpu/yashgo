// Yash Go Music Bot
// File: internal/ytdl/ytdl_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package ytdl

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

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
