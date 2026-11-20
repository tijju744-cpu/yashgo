// Yash Go Music Bot
// File: internal/telegram/handlers_autoplay.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"strings"
	"time"

	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
)

func (b *Bot) cmdAutoplay(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}

	switch strings.ToLower(strings.TrimSpace(args)) {
	case "":
		state := "off"
		if b.store.Get(c.chatID).AutoPlay {
			state = "on"
		}
		b.say(c, "🔁 Related autoplay: "+state+"\nUsage: "+b.cfg.Prefix+"autoplay on|off")
	case "on", "enable", "enabled":
		callID := int64(0)
		pending := true
		if chat, err := b.chatInfo(c.ctx, c.entities, c.msg.PeerID); err == nil && chat.Call != nil {
			callID = chat.Call.ID
			pending = false
		}
		if err := b.store.Update(c.chatID, func(ch *store.Chat) {
			ch.AutoPlay = true
			ch.AutoPlayPending = pending
			if !pending {
				ch.VoiceCallID = callID
			}
		}); err != nil {
			b.log.Warn("could not enable related autoplay", "chat", c.chatID, "err", err)
			b.say(c, "❌ Could not save autoplay setting.")
			return
		}
		if player := b.manager.Get(c.chatID); player != nil && !player.Closed() {
			_, playing := player.Current()
			if !playing && player.QueueLength() == 0 {
				if _, ok := b.lastTrackFor(c.chatID); ok {
					player.Wake()
					b.say(c, "🔁 Related autoplay is on. The queue is empty, so I'm searching for a song in the same language as the last track.")
				} else {
					b.say(c, "🔁 Related autoplay is on. Play a song first; I'll search for related songs in the same language when the queue ends.")
				}
				return
			}
		}
		b.say(c, "🔁 Related autoplay is on. A related song in the same language will be added when the queue ends.")
	case "off", "disable", "disabled":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) {
			ch.AutoPlay = false
			ch.AutoPlayPending = false
		}); err != nil {
			b.log.Warn("could not disable related autoplay", "chat", c.chatID, "err", err)
			b.say(c, "❌ Could not save autoplay setting.")
			return
		}
		b.say(c, "🔁 Related autoplay is off. The current song will finish normally.")
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"autoplay on|off")
	}
}

func (b *Bot) streamRelatedTrack(p *music.Player, previous music.Track) bool {
	if !b.store.Get(p.ChatID()).AutoPlay {
		return false
	}

	query, language := relatedAutoplayQuery(previous)
	title := autoplayTitleKey(previous.Title)
	if title == "" {
		title = previous.Title
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var infos []ytdl.Info
	var err error
	if strings.Contains(strings.ToLower(previous.URL), "youtube") ||
		strings.Contains(strings.ToLower(previous.URL), "youtu.be") {
		infos, err = b.yt.Recommendations(ctx, previous.URL, 25)
	}
	if err != nil || len(infos) == 0 {
		infos, err = b.yt.Search(ctx, query, 25)
	}
	if err != nil {
		b.log.Warn("related autoplay search failed", "chat", p.ChatID(), "title", previous.Title, "err", err)
		return false
	}

	for pass := 0; pass < 2; pass++ {
		for _, info := range infos {
			if info.Live || info.Duration <= 0 {
				continue
			}
			if !matchesAutoplayLanguage(language, info) {
				b.log.Info("related autoplay skipped different-language result", "chat", p.ChatID(), "language", language, "title", info.Title, "uploader", info.Uploader)
				continue
			}
			if isAutoplayNoiseResult(info.Title) {
				b.log.Info("related autoplay skipped remix or compilation", "chat", p.ChatID(), "title", info.Title)
				continue
			}
			if isSameVideo(info.WebpageURL, previous.URL) ||
				b.recentlyPlayedTrack(p.ChatID(), info.WebpageURL, info.Title) {
				b.log.Info("related autoplay skipped repeated song", "chat", p.ChatID(), "title", info.Title)
				continue
			}
			artistKey := autoplayArtistKey(info.Artist, info.Uploader)
			recentArtist := b.recentlyPlayedArtist(p.ChatID(), artistKey)
			if (pass == 0 && recentArtist) || (pass == 1 && !recentArtist) {
				if recentArtist {
					b.log.Info("related autoplay skipped recent artist", "chat", p.ChatID(), "artist", artistKey, "title", info.Title)
				}
				continue
			}
			if !b.store.Get(p.ChatID()).AutoPlay {
				return false
			}

			track := music.Track{
				Title:         info.Title,
				URL:           info.WebpageURL,
				Duration:      info.Duration,
				Uploader:      info.Uploader,
				Artist:        info.Artist,
				Thumbnail:     info.Thumbnail,
				RequesterName: "related autoplay",
			}
			if recentArtist {
				b.log.Info("related autoplay using recent artist fallback", "chat", p.ChatID(), "artist", artistKey, "title", track.Title)
			}
			added, err := b.enqueueAutomaticIfIdle(p, []music.Track{track})
			if err != nil {
				b.log.Warn("could not enqueue related autoplay track", "chat", p.ChatID(), "err", err)
				return false
			}

			if added > 0 {
				b.log.Info("related autoplay queued", "chat", p.ChatID(), "title", track.Title)
				b.audit(p.ChatID(), "🔁 related autoplay: "+track.Title)
				return true
			}
			if p.QueueLength() > 0 {
				return false
			}
		}
	}

	return false
}

func relatedAutoplayQuery(track music.Track) (string, string) {
	title := autoplayTitleKey(track.Title)
	if title == "" {
		title = track.Title
	}
	language := autoplayLanguage(track)
	if language != "" {
		return language + " songs similar to " + title, language
	}
	return "songs similar to " + title, ""
}

func autoplayLanguage(track music.Track) string {
	metadata := strings.ToLower(strings.Join([]string{track.Title, track.Artist, track.Uploader}, " "))
	for _, language := range []struct {
		name    string
		markers []string
	}{
		{name: "Bhojpuri", markers: []string{"bhojpuri", "bhojpuriya", "भोजपुरी"}},
		{name: "Hindi", markers: []string{"hindi", "bollywood", "हिंदी", "हिन्दी"}},
		{name: "Punjabi", markers: []string{"punjabi", "ਪੰਜਾਬੀ"}},
		{name: "Tamil", markers: []string{"tamil", "தமிழ்"}},
		{name: "Telugu", markers: []string{"telugu", "తెలుగు"}},
		{name: "Bengali", markers: []string{"bengali", "bangla", "বাংলা"}},
		{name: "Marathi", markers: []string{"marathi", "मराठी"}},
		{name: "Gujarati", markers: []string{"gujarati", "ગુજરાતી"}},
		{name: "Kannada", markers: []string{"kannada", "ಕನ್ನಡ"}},
		{name: "Malayalam", markers: []string{"malayalam", "മലയാളം"}},
		{name: "Urdu", markers: []string{"urdu", "اردو"}},
	} {
		for _, marker := range language.markers {
			if strings.Contains(metadata, marker) {
				return language.name
			}
		}
	}
	return ""
}

func matchesAutoplayLanguage(language string, info ytdl.Info) bool {
	if language == "" {
		return true
	}
	return strings.EqualFold(autoplayLanguage(music.Track{
		Title:    info.Title,
		Artist:   info.Artist,
		Uploader: info.Uploader,
	}), language)
}

func isAutoplayNoiseResult(title string) bool {
	title = strings.ToLower(title)
	for _, marker := range []string{
		"dj remix", "dj song", "trending dj", "nonstop", "non stop",
		"mashup", "full album", "jukebox", "karaoke", "status video",
		"reaction", "reacting to", "reacts to", "review of",
		"डीजे", "रीमिक्स", "माशअप", "नॉनस्टॉप",
	} {
		if strings.Contains(title, marker) {
			return true
		}
	}
	return false
}
