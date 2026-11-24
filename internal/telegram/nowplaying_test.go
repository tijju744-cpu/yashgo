// Yash Go Music Bot
// File: internal/telegram/nowplaying_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bytes"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"gomusicbot/internal/music"
)

func TestRenderNowPlayingCardWithoutThumbnail(t *testing.T) {
	data, err := renderNowPlayingCard(music.Track{
		Title:    "Test song",
		Duration: 3*time.Minute + 9*time.Second,
	}, nil)
	if err != nil {
		t.Fatalf("renderNowPlayingCard returned an error: %v", err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("could not decode rendered card: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("image format = %q, want jpeg", format)
	}
	if config.Width != nowPlayingWidth || config.Height != nowPlayingHeight {
		t.Fatalf("image dimensions = %dx%d, want %dx%d", config.Width, config.Height, nowPlayingWidth, nowPlayingHeight)
	}
}

func TestNowPlayingInlineButtonsHaveActionLabels(t *testing.T) {
	keyboard, ok := nowPlayingMarkupJSON()["inline_keyboard"].([][]map[string]string)
	if !ok || len(keyboard) != 1 || len(keyboard[0]) != 3 {
		t.Fatalf("now-playing keyboard = %#v", nowPlayingMarkupJSON()["inline_keyboard"])
	}
	want := []struct {
		text     string
		callback string
	}{
		{"⏯ 𝐏𝐀𝐔𝐒𝐄 / 𝐑𝐄𝐒𝐔𝐌𝐄", "np:toggle"},
		{"➕ 𝐐𝐔𝐄𝐔𝐄", "np:queue"},
		{"⏭ 𝐒𝐊𝐈𝐏", "np:skip"},
	}
	for i, button := range keyboard[0] {
		if button["text"] != want[i].text || button["callback_data"] != want[i].callback {
			t.Errorf("now-playing button %d = %#v, want text %q and callback %q", i, button, want[i].text, want[i].callback)
		}
	}
}

func TestRenderNowPlayingUsesRelatedArtworkOnSideCards(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	relatedCover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			cover.SetRGBA(x, y, color.RGBA{R: 230, G: 48, B: 18, A: 255})
			relatedCover.SetRGBA(x, y, color.RGBA{R: 18, G: 48, B: 230, A: 255})
		}
	}
	related := []relatedThumbnail{
		{track: music.Track{Title: "Far left"}, cover: relatedCover},
		{track: music.Track{Title: "Near left"}, cover: relatedCover},
		{track: music.Track{Title: "Near right"}, cover: relatedCover},
		{track: music.Track{Title: "Far right"}, cover: relatedCover},
	}
	data, err := renderNowPlayingCard(music.Track{Title: "Current track"}, cover, related...)
	if err != nil {
		t.Fatal(err)
	}
	rendered, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []image.Point{
		{X: 190, Y: 300},
		{X: 300, Y: 175},
		{X: 900, Y: 175},
		{X: 1000, Y: 300},
	} {
		sideR, _, sideB, _ := rendered.At(point.X, point.Y).RGBA()
		if sideB <= sideR {
			t.Errorf("side-card pixel at %v does not use related blue artwork: red=%d blue=%d", point, sideR, sideB)
		}
	}
	centerR, _, centerB, _ := rendered.At(600, 250).RGBA()
	if centerR <= centerB {
		t.Fatalf("center artwork does not retain the current red cover: red=%d blue=%d", centerR, centerB)
	}
}

func TestRenderNowPlayingDoesNotRepeatCurrentCoverInSideCards(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			cover.SetRGBA(x, y, color.RGBA{R: 230, G: 48, B: 18, A: 255})
		}
	}
	data, err := renderNowPlayingCard(music.Track{Title: "Current track"}, cover)
	if err != nil {
		t.Fatal(err)
	}
	rendered, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range []image.Point{{X: 190, Y: 300}, {X: 300, Y: 175}, {X: 900, Y: 175}, {X: 1000, Y: 300}} {
		r, _, b, _ := rendered.At(point.X, point.Y).RGBA()
		if r <= b {
			t.Errorf("side-card pixel at %v unexpectedly repeats current artwork", point)
		}
	}
}

func TestCompleteRelatedThumbnailCardsFillsEverySideCard(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	cards := completeRelatedThumbnailCards([]relatedThumbnail{{
		track: music.Track{Title: "Related song"},
		cover: cover,
	}})
	if len(cards) != 1 {
		t.Fatalf("related card count = %d, want 1", len(cards))
	}
	for i, card := range cards {
		if card.cover != cover {
			t.Errorf("card %d does not have the related song artwork", i)
		}
	}
}

func TestAppendDistinctRelatedTrackSkipsCurrentAndDuplicates(t *testing.T) {
	current := music.Track{Title: "Current track", Uploader: "Artist", URL: "https://www.youtube.com/watch?v=abcdefghijk"}
	related := music.Track{Title: "Related track", Uploader: "Artist", URL: "https://www.youtube.com/watch?v=zyxwvutsrqp"}
	tracks := []music.Track{related}

	tracks = appendDistinctRelatedTrack(tracks, current, current)
	tracks = appendDistinctRelatedTrack(tracks, current, music.Track{
		Title:    "Duplicate related track",
		Uploader: "Other label",
		URL:      "https://youtu.be/zyxwvutsrqp",
	})
	if len(tracks) != 1 {
		t.Fatalf("distinct related tracks count = %d, want 1", len(tracks))
	}
}

func TestNowPlayingCaptionIncludesTrackAndRequester(t *testing.T) {
	caption := nowPlayingCaption(music.Track{
		Title:         "Test song",
		Duration:      3*time.Minute + 9*time.Second,
		RequesterName: "Saura",
	})
	for _, want := range []string{"Now Streaming", "Title: Test song", "Duration: 03:09", "Requested by: Saura"} {
		if !strings.Contains(caption, want) {
			t.Errorf("caption %q does not contain %q", caption, want)
		}
	}
}
