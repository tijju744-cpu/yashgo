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

	"github.com/gotd/td/tg"
	"gomusicbot/internal/music"
)

func TestInternalChatIDUsesPositivePeerID(t *testing.T) {
	tests := []struct {
		name string
		peer tg.InputPeerClass
		want int64
	}{
		{name: "channel", peer: &tg.InputPeerChannel{ChannelID: 42}, want: 42},
		{name: "basic group", peer: &tg.InputPeerChat{ChatID: 43}, want: 43},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := internalChatIDOfInputPeer(tt.peer); got != tt.want {
				t.Fatalf("internalChatIDOfInputPeer() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRenderNowPlayingCardWithoutThumbnail(t *testing.T) {
	data, err := renderNowPlayingCard(nil)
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
	if config.Width != 1080 || config.Height != 620 {
		t.Fatalf("image dimensions = %dx%d, want 1080x620", config.Width, config.Height)
	}
}

func TestNowPlayingInlineButtonsHaveActionLabels(t *testing.T) {
	keyboard, ok := nowPlayingMarkupJSON(false)["inline_keyboard"].([][]map[string]string)
	if !ok || len(keyboard) != 3 || len(keyboard[0]) != 3 || len(keyboard[1]) != 2 || len(keyboard[2]) != 1 {
		t.Fatalf("now-playing keyboard = %#v", nowPlayingMarkupJSON(false)["inline_keyboard"])
	}
	want := [][]map[string]string{
		{
			{"text": "⏯", "callback_data": "np:toggle"},
			{"text": "⏭", "callback_data": "np:skip"},
			{"text": "⏹", "callback_data": "np:stop"},
		},
		{
			{"text": autoplayButtonText(false), "callback_data": "np:autoplay", "style": "danger"},
			{"text": "⌂ 𝐇ᴏᴍᴇ", "url": homeURL, "style": "primary"},
		},
		{
			{"text": "🗑 𝐂ʟᴏꜱᴇ", "callback_data": "np:close", "style": "danger"},
		},
	}
	for row := range want {
		for i, button := range keyboard[row] {
			for key, value := range want[row][i] {
				if button[key] != value {
					t.Errorf("now-playing button [%d][%d] = %#v, want %s=%q", row, i, button, key, value)
				}
			}
		}
	}
}

func TestNowPlayingAutoplayButtonShowsEnabledState(t *testing.T) {
	keyboard := nowPlayingMarkupJSON(true)["inline_keyboard"].([][]map[string]string)
	button := keyboard[1][0]
	if button["text"] != autoplayButtonText(true) ||
		button["callback_data"] != "np:autoplay" ||
		button["style"] != "success" {
		t.Fatalf("enabled autoplay button = %#v", button)
	}
}

func TestRenderNowPlayingCardDrawsBannerAndAccent(t *testing.T) {
	cover := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			cover.SetRGBA(x, y, color.RGBA{R: 230, G: 48, B: 18, A: 255})
		}
	}
	data, err := renderNowPlayingCard(cover)
	if err != nil {
		t.Fatal(err)
	}
	rendered, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		point image.Point
		want  color.RGBA
		name  string
	}{
		{point: image.Pt(200, 100), want: color.RGBA{R: 230, G: 48, B: 18, A: 255}, name: "banner"},
		{point: image.Pt(100, 15), want: color.RGBA{R: 32, G: 48, B: 62, A: 255}, name: "frame"},
		{point: image.Pt(22, 300), want: color.RGBA{R: 211, G: 88, B: 111, A: 255}, name: "accent bar"},
	}
	near := func(got, want uint8) bool {
		difference := int(got) - int(want)
		if difference < 0 {
			difference = -difference
		}
		return difference <= 12
	}
	for _, check := range checks {
		r, g, b, _ := rendered.At(check.point.X, check.point.Y).RGBA()
		if !near(uint8(r>>8), check.want.R) ||
			!near(uint8(g>>8), check.want.G) ||
			!near(uint8(b>>8), check.want.B) {
			t.Errorf("%s pixel at %v = (%d, %d, %d), want near (%d, %d, %d)",
				check.name, check.point, r>>8, g>>8, b>>8, check.want.R, check.want.G, check.want.B)
		}
	}
}

func TestNowPlayingMessageIncludesLinkedTrackAndRequester(t *testing.T) {
	text := nowPlayingMessage(music.Track{
		Title:         "Test song",
		Duration:      3*time.Minute + 9*time.Second,
		RequesterName: "Saura",
		RequesterID:   42,
		URL:           "https://example.com/song?id=1&source=chat",
	})
	for _, want := range []string{
		"<blockquote>𝐘ᴏᴜʀ 𝐌ᴜꜱɪᴄ. 𝐘ᴏᴜʀ 𝐕ɪʙᴇ. 𝐘ᴏᴜʀ 𝐅ʀɪᴇɴᴅꜱ.</blockquote>",
		"<blockquote>▣ <u>𝐓ɪᴛʟᴇ</u>:",
		`<a href="https://example.com/song?id=1&amp;source=chat">Test song</a>`,
		"▣ <u>𝐃ᴜʀᴀᴛɪᴏɴ</u>: 3m 9s",
		"▣ <u>𝐑ᴇǫᴜᴇꜱᴛᴇᴅ</u>:",
		`<a href="tg://user?id=42">Saura</a>`,
		`<blockquote>❖ 𝐏ᴏᴡᴇʀᴇᴅ» <a href="` + yashTelegramURL + `">𝐘ᴀꜱʜ</a></blockquote>`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("now-playing message %q does not contain %q", text, want)
		}
	}
}

func TestNowPlayingMessageDoesNotLinkUnsupportedTrackURL(t *testing.T) {
	text := nowPlayingMessage(music.Track{
		Title: "Profile audio",
		URL:   "tgprofileaudio://12/34",
	})
	if strings.Contains(text, `href="tgprofileaudio://`) {
		t.Fatalf("unsupported track URL was linked: %q", text)
	}
}
