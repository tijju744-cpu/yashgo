// Yash Go Music Bot
// File: internal/telegram/handler_helpers.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	"gomusicbot/internal/music"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

// requireAdmin gates admin-only commands to group admins.
func (b *Bot) requireAdmin(c *cmdCtx) bool {
	if b.isAdmin(c) {
		return true
	}
	b.say(c, "🚫 This command is for chat admins only.")
	return false
}

func (b *Bot) isGroupAdmin(c *cmdCtx) (bool, error) {
	if c == nil || c.msg == nil {
		return false, nil
	}
	switch c.msg.PeerID.(type) {
	case *tg.PeerChat, *tg.PeerChannel:
	default:
		return false, nil
	}
	ids, err := b.adminIDs(c.ctx, c.chatID, c.peer, false)
	if err != nil {
		return false, err
	}
	return ids[c.userID], nil
}

func (b *Bot) requireGroupAdmin(c *cmdCtx) bool {
	ok, err := b.isGroupAdmin(c)
	if err != nil {
		b.log.Warn("could not verify group admin", "chat", c.chatID, "user", c.userID, "err", err)
		b.say(c, "❌ Could not verify group admin status. Please try again.")
		return false
	}
	if !ok {
		b.say(c, "🚫 This command is for group admins only.")
		return false
	}
	return true
}

// adminPlayAllowed enforces the per-chat "/admin play on" switch.
func (b *Bot) adminPlayAllowed(c *cmdCtx) bool {
	if !b.store.Get(c.chatID).PlayAdminOnly {
		return true
	}
	ok, err := b.isGroupAdmin(c)
	if err != nil {
		b.log.Warn("could not verify group admin for playback", "chat", c.chatID, "user", c.userID, "err", err)
		b.say(c, "❌ Could not verify group admin status. Please try again.")
		return false
	}
	if !ok {
		b.say(c, "🚫 Admin-only mode is on — only group admins can start playback.")
		return false
	}
	return true
}

// requirePlayer returns the chat player or explains that nothing is playing.
func (b *Bot) requirePlayer(c *cmdCtx) *music.Player {
	p := b.manager.Get(c.chatID)
	if p == nil || p.Closed() {
		b.say(c, "❌ Nothing is playing in this chat. Send "+b.cfg.Prefix+"play <song> first.")
		return nil
	}
	return p
}

func trackDuration(t music.Track) string {
	if t.Live || t.Duration <= 0 {
		return "live"
	}
	return music.FormatDuration(t.Duration)
}

func progressBar(pos, total time.Duration) string {
	if total <= 0 {
		return "🔴 LIVE"
	}
	const width = 12
	ratio := float64(pos) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * width)
	return strings.Repeat("▰", filled) + "🔘" + strings.Repeat("▱", width-filled)
}

func parseTimestamp(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("empty timestamp")
	}
	if !strings.Contains(raw, ":") {
		secs, err := strconv.Atoi(raw)
		if err != nil {
			return 0, err
		}
		if secs < 0 {
			return 0, fmt.Errorf("negative timestamp")
		}
		return time.Duration(secs) * time.Second, nil
	}
	var total time.Duration
	for _, part := range strings.Split(raw, ":") {
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || v < 0 {
			return 0, fmt.Errorf("invalid timestamp")
		}
		total = total*60 + time.Duration(v)*time.Second
	}
	return total, nil
}
