// Yash Go Music Bot
// File: internal/telegram/handlers_queue.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"fmt"
	"gomusicbot/internal/music"
	"strconv"
	"strings"
	"time"
)

type queueCardKey struct {
	chatID    int64
	messageID int
}

type queueCardState struct {
	tracks []music.Track
}

func (b *Bot) rememberQueueCard(chatID int64, messageID int, tracks []music.Track) {
	if messageID == 0 || len(tracks) == 0 {
		return
	}
	b.queueCardMu.Lock()
	if b.queueCards == nil {
		b.queueCards = make(map[queueCardKey]queueCardState)
	}
	b.queueCards[queueCardKey{chatID: chatID, messageID: messageID}] = queueCardState{
		tracks: append([]music.Track(nil), tracks...),
	}
	b.queueCardMu.Unlock()
}

func (b *Bot) queuedCard(chatID int64, messageID int) (queueCardState, bool) {
	b.queueCardMu.Lock()
	defer b.queueCardMu.Unlock()
	state, ok := b.queueCards[queueCardKey{chatID: chatID, messageID: messageID}]
	state.tracks = append([]music.Track(nil), state.tracks...)
	return state, ok
}

func (b *Bot) forgetQueueCard(chatID int64, messageID int) {
	b.queueCardMu.Lock()
	delete(b.queueCards, queueCardKey{chatID: chatID, messageID: messageID})
	b.queueCardMu.Unlock()
}

func (b *Bot) takeQueueCardForTrack(chatID int64, trackURL string) (int, bool) {
	b.queueCardMu.Lock()
	defer b.queueCardMu.Unlock()
	for key, state := range b.queueCards {
		if key.chatID != chatID {
			continue
		}
		for _, track := range state.tracks {
			if track.URL == trackURL {
				delete(b.queueCards, key)
				return key.messageID, true
			}
		}
	}
	return 0, false
}

func (b *Bot) sendQueueCard(c *cmdCtx, text string) {
	markup := map[string]any{
		"inline_keyboard": [][]map[string]any{
			{
				{"text": queuePlayButtonText, "callback_data": "queue:play"},
				{"text": closeButtonText, "callback_data": "close"},
			},
		},
	}
	if b.apiSender != nil {
		chatID := chatIDOfInputPeer(c.peer)
		if err := b.apiSender.sendText(context.WithoutCancel(c.ctx), chatID, text, c.replyTo, "", markup); err == nil {
			return
		}
	}
	b.say(c, text)
}

func (b *Bot) cmdQueue(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	items := p.QueueSnapshot()
	if len(items) == 0 {
		if current, ok := p.Current(); ok {
			b.say(c, "📜 Queue is empty.\n▶️ Now playing: "+current.Title)
			return
		}
		b.say(c, "📜 Queue is empty.")
		return
	}

	const perPage = 10
	page := 1
	if args != "" {
		if v, err := strconv.Atoi(args); err == nil && v > 0 {
			page = v
		}
	}
	pages := (len(items) + perPage - 1) / perPage
	if page > pages {
		page = pages
	}
	start := (page - 1) * perPage
	end := start + perPage
	if end > len(items) {
		end = len(items)
	}

	var total time.Duration
	for _, item := range items {
		total += item.Duration
	}

	lines := []string{"🎵 𝗤𝗨𝗘𝗨𝗘 𝗙𝗢𝗥 𝗧𝗛𝗜𝗦 𝗖𝗛𝗔𝗧"}
	lines = append(lines, fmt.Sprintf("📜 Total: %d tracks  •  ⏱ %s", len(items), music.FormatDuration(total)))
	if current, ok := p.Current(); ok {
		pos := p.Position()
		state := "▶️"
		if p.Paused() {
			state = "⏸"
		}
		lines = append(lines, "", state+" 𝗡𝗼𝗪 𝗣𝗹𝗮𝘆𝗶𝗻𝗴")
		lines = append(lines, "• "+truncateText(oneLine(current.Title), 90))
		lines = append(lines, fmt.Sprintf("• %s / %s", music.FormatDuration(pos), trackDuration(current)))
		lines = append(lines, progressBar(pos, current.Duration))
	}
	lines = append(lines, "")
	for i := start; i < end; i++ {
		item := items[i]
		lines = append(lines, formatTrackLine(i+1, item.Title, trackDuration(item)))
	}
	if pages > 1 {
		lines = append(lines, "", fmt.Sprintf("Page %d/%d — next: %squeue %d", page, pages, b.cfg.Prefix, page+1))
	}
	b.sendQueueCard(c, strings.Join(lines, "\n"))
}

func (b *Bot) cmdRemove(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	pos, err := strconv.Atoi(args)
	if err != nil || pos < 1 {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"remove <position in queue>")
		return
	}
	track, err := p.RemoveAt(pos - 1)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, "🗑 Removed: "+track.Title)
}

func (b *Bot) cmdMove(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	fields := strings.Fields(args)
	if len(fields) != 2 {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"move <from> <to>")
		return
	}
	from, err1 := strconv.Atoi(fields[0])
	to, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil || from < 1 || to < 1 {
		b.say(c, "❌ Positions start at 1.")
		return
	}
	if err := p.Move(from-1, to-1); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, fmt.Sprintf("↕️ Track %d moved to position %d.", from, to))
}

func (b *Bot) cmdClear(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	n := p.Clear()
	b.say(c, fmt.Sprintf("🧹 Queue cleared (%d tracks).", n))
}
