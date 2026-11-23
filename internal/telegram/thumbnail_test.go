// Yash Go Music Bot
// File: internal/telegram/thumbnail_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"image"
	"net/url"
	"testing"
	"time"
)

func TestLoadBestThumbnailReturnsBeforeSlowCandidates(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 480, 360))
	slowCanceled := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()

	got, err := loadBestThumbnailFromURLs(ctx, []string{"fast", "slow"}, func(ctx context.Context, rawURL string) (image.Image, error) {
		if rawURL == "fast" {
			return cover, nil
		}
		<-ctx.Done()
		close(slowCanceled)
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != cover {
		t.Fatal("fast thumbnail was not returned")
	}
	if elapsed := time.Since(started); elapsed >= 1500*time.Millisecond {
		t.Fatalf("thumbnail selection waited %s for the slow candidate", elapsed)
	}
	select {
	case <-slowCanceled:
	case <-time.After(time.Second):
		t.Fatal("slow thumbnail request was not canceled after a usable cover was found")
	}
}

func TestPreferHigherResolutionThumbnail(t *testing.T) {
	small := image.NewRGBA(image.Rect(0, 0, 120, 90))
	large := image.NewRGBA(image.Rect(0, 0, 480, 360))

	if got := preferHigherResolutionThumbnail(small, large); got != large {
		t.Fatal("higher-resolution thumbnail was not preferred")
	}
	if got := preferHigherResolutionThumbnail(large, small); got != large {
		t.Fatal("lower-resolution thumbnail replaced the best thumbnail")
	}
}

func TestTrustedThumbnailURL(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://i.ytimg.com/vi/video/default.jpg", want: true},
		{raw: "https://f4.bcbits.com/img/a.jpg", want: true},
		{raw: "http://i.ytimg.com/vi/video/default.jpg", want: false},
		{raw: "https://i.ytimg.com.evil.example/image.jpg", want: false},
		{raw: "https://i.ytimg.com:8080/image.jpg", want: false},
		{raw: "https://user@i.ytimg.com/image.jpg", want: false},
		{raw: "https://127.0.0.1/image.jpg", want: false},
	}
	for _, test := range tests {
		parsed, err := url.Parse(test.raw)
		if err != nil {
			t.Fatalf("parse test URL %q: %v", test.raw, err)
		}
		if got := trustedThumbnailURL(parsed); got != test.want {
			t.Errorf("trustedThumbnailURL(%q) = %t, want %t", test.raw, got, test.want)
		}
	}
}

func TestYouTubeThumbnailURL(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "https://youtu.be/AbCdEf12345?t=10", want: "https://i.ytimg.com/vi/AbCdEf12345/maxresdefault.jpg"},
		{raw: "https://www.youtube.com/watch?v=AbCdEf12345", want: "https://i.ytimg.com/vi/AbCdEf12345/maxresdefault.jpg"},
		{raw: "https://youtube.com/shorts/AbCdEf12345", want: "https://i.ytimg.com/vi/AbCdEf12345/maxresdefault.jpg"},
		{raw: "https://example.com/watch?v=AbCdEf12345", want: ""},
		{raw: "https://youtube.com/watch?v=invalid", want: ""},
	}
	for _, test := range tests {
		if got := youtubeThumbnailURL(test.raw); got != test.want {
			t.Errorf("youtubeThumbnailURL(%q) = %q, want %q", test.raw, got, test.want)
		}
	}
}

func TestYouTubeThumbnailURLsPreferHD(t *testing.T) {
	got := youtubeThumbnailURLs("https://youtu.be/AbCdEf12345")
	want := []string{
		"https://i.ytimg.com/vi/AbCdEf12345/maxresdefault.jpg",
		"https://i.ytimg.com/vi/AbCdEf12345/hqdefault.jpg",
	}
	if len(got) != len(want) {
		t.Fatalf("thumbnail candidates = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("thumbnail candidate %d = %q, want %q", i, got[i], want[i])
		}
	}
}
