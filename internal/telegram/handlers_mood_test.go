// Yash Go Music Bot
// File: internal/telegram/handlers_mood_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	"testing"
	"time"

	"gomusicbot/internal/config"
	"gomusicbot/internal/ytdl"
)

func TestSelectMoodTracksBuildsThirtyFiveMinutePlaylist(t *testing.T) {
	known := map[string]struct{}{"youtube:video0": {}}
	infos := make([]ytdl.Info, 12)
	for i := range infos {
		infos[i] = ytdl.Info{
			ID:         fmt.Sprintf("video%d", i),
			Title:      fmt.Sprintf("Song %d", i),
			WebpageURL: fmt.Sprintf("https://www.youtube.com/watch?v=video%d", i),
			Duration:   5 * time.Minute,
		}
	}

	tracks, total := selectMoodTracks(infos, known, 123, "Tester")
	if total < moodMinDuration || total > moodMaxDuration {
		t.Fatalf("playlist duration = %s, want between 30 and 40 minutes", total)
	}
	if total != moodTargetDuration {
		t.Fatalf("playlist duration = %s, want target %s", total, moodTargetDuration)
	}
	if len(tracks) != 7 {
		t.Fatalf("selected %d tracks, want 7", len(tracks))
	}
	if videoKey(tracks[0].URL) == "youtube:video0" {
		t.Fatal("selected a track already present in the queue")
	}
}

func TestMoodMarkupHasMoodButtonsAndSupportLink(t *testing.T) {
	bot := &Bot{cfg: &config.Config{SupportURL: "https://t.me/supportgroup"}}
	rows, ok := bot.moodMarkupJSON()["inline_keyboard"].([][]map[string]any)
	if !ok {
		t.Fatal("mood markup does not contain an inline keyboard")
	}
	moodButtons := 0
	supportFound := false
	for _, row := range rows {
		for _, button := range row {
			if callback, ok := button["callback_data"].(string); ok && len(callback) > len("mood:") {
				moodButtons++
			}
			if button["url"] == "https://t.me/supportgroup" {
				supportFound = true
			}
		}
	}
	if moodButtons != 7 {
		t.Fatalf("mood button count = %d, want 7", moodButtons)
	}
	if !supportFound {
		t.Fatal("mood keyboard does not contain the configured support link")
	}
}
