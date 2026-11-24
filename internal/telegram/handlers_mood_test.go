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
	"gomusicbot/internal/music"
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

func TestMoodPlaylistCanQueueLessThanThirtyMinutes(t *testing.T) {
	tracks := []music.Track{{Title: "Song", Duration: 12 * time.Minute}}
	if err := validateMoodTracks("study", tracks); err != nil {
		t.Fatalf("short available playlist should be queueable: %v", err)
	}
	if err := validateMoodTracks("study", nil); err == nil {
		t.Fatal("empty playlist should still report that no playable songs were found")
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
				if button["text"] != supportButtonText {
					t.Errorf("support button text = %v, want %q", button["text"], supportButtonText)
				}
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

func TestAutoplayHistoryAvoidsRecentRepeatsAndStaysBounded(t *testing.T) {
	bot := &Bot{}
	const chatID = int64(42)

	for i := 0; i < autoplayHistoryLimit+1; i++ {
		videoID := fmt.Sprintf("%011d", i)
		bot.rememberPlayedTrack(chatID, music.Track{
			Title: videoID,
			URL:   "https://www.youtube.com/watch?v=" + videoID,
		})
	}

	if bot.recentlyPlayedTrack(chatID, "https://youtu.be/00000000000", "00000000000") {
		t.Fatal("track outside the recent history window should no longer be excluded")
	}
	if !bot.recentlyPlayedTrack(chatID, "https://youtu.be/00000000050", "00000000050") {
		t.Fatal("most recently played track should be excluded from autoplay")
	}
	if got := len(bot.recentTracks[chatID]); got != autoplayHistoryLimit {
		t.Fatalf("recent history length = %d, want %d", got, autoplayHistoryLimit)
	}
}

func TestAutoplayHistoryRecognizesAlternateVideoForSameSong(t *testing.T) {
	bot := &Bot{}
	const chatID = int64(42)
	bot.rememberPlayedTrack(chatID, music.Track{
		Title: "Dil Mein Ho Tum (Official Music Video) | WHY CHEAT INDIA",
		URL:   "https://www.youtube.com/watch?v=first-video",
	})

	if !bot.recentlyPlayedTrack(chatID, "https://youtu.be/second-video", "Lyrical: Dil Mein Ho Tum | Emraan Hashmi") {
		t.Fatal("same song with a different video URL should be excluded from autoplay")
	}
	bot.rememberPlayedTrack(chatID, music.Track{
		Title: "Lyrical: Jiya Song with Lyrics | Gunday | Ranveer Singh",
		URL:   "https://www.youtube.com/watch?v=jiya-first",
	})
	if !bot.recentlyPlayedTrack(chatID, "https://youtu.be/jiya-second", "Jiya Full Lyrical Song | Gunday | Arijit Singh") {
		t.Fatal("Jiya title variants from the same movie should be excluded from autoplay")
	}
	bot.rememberPlayedTrack(chatID, music.Track{
		Title: "Tera Hone Laga Hoon (Full Video)",
		URL:   "https://www.youtube.com/watch?v=another-video",
	})
	if !bot.recentlyPlayedTrack(chatID, "https://youtu.be/third-video", "Tera Hone Laga Hoon Atif Aslam") {
		t.Fatal("same song with extra title metadata should be excluded from autoplay")
	}
	bot.rememberPlayedTrack(chatID, music.Track{
		Title: "Kahani Suno Dil Se | Kaifi Khalil",
		URL:   "https://www.youtube.com/watch?v=kahani-first",
	})
	if !bot.recentlyPlayedTrack(chatID, "https://youtu.be/kahani-second", "Kaifi Khalil - Kahani Suno Dil Se (Official Video)") {
		t.Fatal("same song phrase should match when title and artist metadata order changes")
	}
	if bot.recentlyPlayedTrack(chatID, "https://youtu.be/other-video", "Aankhon Mein Teri") {
		t.Fatal("a different song should remain eligible for autoplay")
	}
}

func TestAutoplayAvoidsRecentlyPlayedArtistThenAllowsAfterCooldown(t *testing.T) {
	bot := &Bot{}
	const chatID = int64(42)
	if got := autoplayArtistKey("Arijit Singh - Topic", ""); got != "arijit singh" {
		t.Fatalf("normalized artist key = %q, want %q", got, "arijit singh")
	}
	bot.rememberPlayedTrack(chatID, music.Track{
		Title:    "First track",
		URL:      "https://www.youtube.com/watch?v=first-artist",
		Uploader: "Sony Music India",
		Artist:   "Arijit Singh",
	})

	if !bot.recentlyPlayedArtist(chatID, autoplayArtistKey("Arijit Singh", "Another Channel")) {
		t.Fatal("recent artist should be avoided even when the channel differs")
	}
	if bot.recentlyPlayedArtist(chatID, autoplayArtistKey("Shreya Ghoshal", "Another Channel")) {
		t.Fatal("a different artist should remain eligible")
	}

	for i := 0; i < autoplayArtistLookback; i++ {
		bot.rememberPlayedTrack(chatID, music.Track{
			Title:    fmt.Sprintf("Other track %d", i),
			URL:      fmt.Sprintf("https://www.youtube.com/watch?v=other-%d", i),
			Artist:   fmt.Sprintf("Other artist %d", i),
			Uploader: fmt.Sprintf("Channel %d", i),
		})
	}
	if bot.recentlyPlayedArtist(chatID, autoplayArtistKey("Arijit Singh", "")) {
		t.Fatal("artist outside the cooldown window should be eligible again")
	}
}

func TestAutoplayQueryTitleDropsHindiVideoMetadata(t *testing.T) {
	got := autoplayTitleKey("खोया है - फुल वीडियो | बाहुबली - द बिग्निंग | प्रभास और तमन्ना भाटिया")
	if got != "खोया है" {
		t.Fatalf("autoplay title key = %q, want %q", got, "खोया है")
	}
}

func TestRelatedAutoplayKeepsBhojpuriLanguage(t *testing.T) {
	previous := music.Track{
		Title:    "Chhalakata Hamar Jawaniya | Bhojpuri Song",
		Uploader: "Bhojpuri Music",
	}
	query, language := relatedAutoplayQuery(previous)
	if language != "Bhojpuri" || query != "Bhojpuri songs similar to chhalakata hamar jawaniya" {
		t.Fatalf("related autoplay query = %q, language = %q", query, language)
	}

	if !matchesAutoplayLanguage(language, ytdl.Info{
		Title:    "New Regional Hit",
		Uploader: "Wave Music Bhojpuri",
	}) {
		t.Fatal("Bhojpuri result should be allowed when its uploader identifies the language")
	}
	for _, result := range []ytdl.Info{
		{Title: "Hindi Song", Uploader: "T-Series"},
		{Title: "Regional Song", Uploader: "Unknown Music"},
	} {
		if matchesAutoplayLanguage(language, result) {
			t.Errorf("non-Bhojpuri or unidentified result should be rejected: %+v", result)
		}
	}
}

func TestRelatedAutoplayDetectsBhojpuriInDevanagari(t *testing.T) {
	if got := autoplayLanguage(music.Track{Title: "भोजपुरी गाना नया"}); got != "Bhojpuri" {
		t.Fatalf("autoplay language = %q, want Bhojpuri", got)
	}
}

func TestAutoplaySkipsDJRemixAndCompilationResults(t *testing.T) {
	for _, title := range []string{
		"Galat Baat Hai #Dj Remix Song || Dj Gana || Trending Dj",
		"90s Hindi Songs Nonstop Jukebox",
		"BTS Reaction To Bollywood Songs || Toota Jo Kabhi Tara",
	} {
		if !isAutoplayNoiseResult(title) {
			t.Errorf("title %q should be rejected as a non-song autoplay result", title)
		}
	}
	if isAutoplayNoiseResult("Khoya Hai Full Video Song | Baahubali") {
		t.Fatal("a normal song should not be rejected")
	}
}
