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
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.AutoPlay = true }); err != nil {
			b.log.Warn("could not enable related autoplay", "chat", c.chatID, "err", err)
			b.say(c, "❌ Could not save autoplay setting.")
			return
		}
		if player := b.manager.Get(c.chatID); player != nil && !player.Closed() {
			_, playing := player.Current()
			if !playing && player.QueueLength() == 0 {
				if _, ok := b.lastTrackFor(c.chatID); ok {
					player.Wake()
					b.say(c, "🔁 Related autoplay is on. The queue is empty, so I'm searching for a Hindi song related to the last track.")
				} else {
					b.say(c, "🔁 Related autoplay is on. Play a song first; I'll search for related Hindi songs when the queue ends.")
				}
				return
			}
		}
		b.say(c, "🔁 Related autoplay is on. A related Hindi song will be added when the queue ends.")
	case "off", "disable", "disabled":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.AutoPlay = false }); err != nil {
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
	query := "Hindi songs similar to " + previous.Title
	if uploader := strings.TrimSpace(previous.Uploader); uploader != "" {
		query += " by " + uploader
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	infos, err := b.yt.Search(ctx, query, 15)
	if err != nil {
		b.log.Warn("related autoplay search failed", "chat", p.ChatID(), "title", previous.Title, "err", err)
		return false
	}

	for _, info := range infos {
		if info.Live || info.Duration <= 0 || isSameVideo(info.WebpageURL, previous.URL) {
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
			Thumbnail:     info.Thumbnail,
			RequesterName: "related autoplay",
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

	return false
}
