// Yash Go Music Bot
// File: internal/telegram/handlers_mood.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
)

const (
	moodTargetDuration = 35 * time.Minute
	moodMinDuration    = 30 * time.Minute
	moodMaxDuration    = 40 * time.Minute
)

type moodOption struct {
	key   string
	label string
	query string
}

var moodOptions = []moodOption{
	{key: "sad", label: "🥀 𝐒𝐀𝐃", query: "Hindi sad heartbreak songs playlist"},
	{key: "happy", label: "☀️ 𝐇𝐀𝐏𝐏𝐘", query: "Hindi happy feel good Bollywood songs playlist"},
	{key: "study", label: "📚 𝐒𝐓𝐔𝐃𝐘", query: "Hindi instrumental study focus music playlist"},
	{key: "party", label: "🎉 𝐏𝐀𝐑𝐓𝐘", query: "Hindi Bollywood party dance songs playlist"},
	{key: "sleep", label: "🌙 𝐒𝐋𝐄𝐄𝐏", query: "Hindi relaxing sleep instrumental music playlist"},
	{key: "workout", label: "💪 𝐖𝐎𝐑𝐊𝐎𝐔𝐓", query: "Hindi Bollywood workout motivation songs playlist"},
	{key: "focus", label: "🎯 𝐅𝐎𝐂𝐔𝐒", query: "Hindi focus concentration instrumental music playlist"},
}

func (b *Bot) cmdMood(c *cmdCtx, args string) {
	if !b.adminPlayAllowed(c) {
		return
	}

	switch strings.ToLower(strings.TrimSpace(args)) {
	case "", "on", "enable", "enabled":
		if !b.hasBot() {
			b.say(c, "❌ Mood buttons need BOT_TOKEN mode so Telegram can deliver button taps.")
			return
		}
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.MoodEnabled = true }); err != nil {
			b.log.Warn("could not enable mood selection", "chat", c.chatID, "err", err)
			b.say(c, "❌ Could not save mood setting.")
			return
		}
		if err := b.sendStyled(c.ctx, c.peer, c.replyTo,
			"🎧 <b>Choose a Hindi mood</b>\nEach selection aims for 30–40 minutes after the current queue; shorter playlists are queued when fewer unique songs are available.",
			b.moodMarkup(), b.moodMarkupJSON()); err != nil {
			b.log.Warn("could not send mood menu", "chat", c.chatID, "err", err)
			b.say(c, "🎧 Mood selection is on. Use /mood on to open the buttons again.")
		}
	case "off", "disable", "disabled":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.MoodEnabled = false }); err != nil {
			b.log.Warn("could not disable mood selection", "chat", c.chatID, "err", err)
			b.say(c, "❌ Could not save mood setting.")
			return
		}
		b.say(c, "🎧 Mood selection is off.")
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"mood on|off")
	}
}

func (b *Bot) moodMarkupJSON() map[string]any {
	support := b.moodSupportURL()
	return map[string]any{
		"inline_keyboard": [][]map[string]any{
			{{"text": moodOptions[0].label, "callback_data": "mood:" + moodOptions[0].key}, {"text": moodOptions[1].label, "callback_data": "mood:" + moodOptions[1].key}},
			{{"text": moodOptions[2].label, "callback_data": "mood:" + moodOptions[2].key}, {"text": moodOptions[3].label, "callback_data": "mood:" + moodOptions[3].key}},
			{{"text": moodOptions[4].label, "callback_data": "mood:" + moodOptions[4].key}, {"text": moodOptions[5].label, "callback_data": "mood:" + moodOptions[5].key}},
			{{"text": moodOptions[6].label, "callback_data": "mood:" + moodOptions[6].key}},
			{{"text": supportButtonText, "url": support}},
		},
	}
}

func (b *Bot) moodMarkup() tg.ReplyMarkupClass {
	rows := []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{moodButton(moodOptions[0]), moodButton(moodOptions[1])}},
		{Buttons: []tg.KeyboardInlineButton{moodButton(moodOptions[2]), moodButton(moodOptions[3])}},
		{Buttons: []tg.KeyboardInlineButton{moodButton(moodOptions[4]), moodButton(moodOptions[5])}},
		{Buttons: []tg.KeyboardInlineButton{moodButton(moodOptions[6])}},
		{Buttons: []tg.KeyboardInlineButton{{Text: supportButtonText, Type: &tg.InlineButtonTypeURL{URL: b.moodSupportURL()}}}},
	}
	return &tg.ReplyInlineMarkup{Rows: rows}
}

func moodButton(mood moodOption) tg.KeyboardInlineButton {
	return tg.KeyboardInlineButton{
		Text: mood.label,
		Type: &tg.InlineButtonTypeCallback{Data: []byte("mood:" + mood.key)},
	}
}

func (b *Bot) moodSupportURL() string {
	_, _, support := b.startLinks()
	return support
}

func (b *Bot) handleMoodCallback(
	ctx context.Context,
	e tg.Entities,
	q *tg.UpdateBotCallbackQuery,
	peer tg.InputPeerClass,
	data string,
	answer func(string),
) {
	if !b.spam.allowCallback(q.UserID, data) {
		answer("Please wait a moment")
		return
	}
	if peer == nil {
		answer("Could not find this chat")
		return
	}
	mood, ok := moodByKey(strings.TrimPrefix(data, "mood:"))
	if !ok {
		answer("Unknown mood")
		return
	}
	chatID := chatIDOf(q.Peer)
	if !b.store.Get(chatID).MoodEnabled {
		answer("Turn mood selection on with /mood on")
		return
	}

	name := ""
	if user, ok := e.Users[q.UserID]; ok && user != nil {
		name = strings.TrimSpace(user.FirstName + " " + user.LastName)
		if name == "" {
			name = user.Username
		}
	}
	c := &cmdCtx{
		ctx:      ctx,
		entities: e,
		msg:      &tg.Message{PeerID: q.Peer},
		peer:     peer,
		userID:   q.UserID,
		userName: name,
		chatID:   chatID,
		replyTo:  q.MsgID,
	}
	if b.store.Get(chatID).PlayAdminOnly && !b.isAdmin(c) {
		answer("Only chat admins can start playback")
		return
	}

	answer("Finding a Hindi " + mood.key + " playlist…")
	endPlayRequest := b.beginPlayRequest(chatID)
	go func() {
		defer endPlayRequest()
		workCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		c.ctx = workCtx
		if err := b.queueMood(c, mood); err != nil {
			b.log.Warn("could not queue mood playlist", "chat", chatID, "mood", mood.key, "err", err)
			b.reply(workCtx, peer, q.MsgID, "❌ "+err.Error())
		}
	}()
}

func (b *Bot) queueMood(c *cmdCtx, mood moodOption) error {
	if !b.store.Get(c.chatID).MoodEnabled {
		return errors.New("mood selection is off")
	}
	infos, err := b.yt.Search(c.ctx, mood.query, 25)
	if err != nil {
		return fmt.Errorf("could not find Hindi %s songs: %w", mood.key, err)
	}
	if !b.store.Get(c.chatID).MoodEnabled {
		return errors.New("mood selection was turned off")
	}

	known := make(map[string]struct{})
	if player := b.manager.Get(c.chatID); player != nil && !player.Closed() {
		if current, ok := player.Current(); ok {
			known[videoKey(current.URL)] = struct{}{}
		}
		for _, track := range player.QueueSnapshot() {
			known[videoKey(track.URL)] = struct{}{}
		}
	}
	tracks, total := selectMoodTracks(infos, known, c.userID, c.userName)
	if err := validateMoodTracks(mood.key, tracks); err != nil {
		return err
	}

	player, created, err := b.ensurePlayer(c)
	if err != nil {
		return err
	}
	if mode, ok := music.ParseLoopMode(b.store.Get(c.chatID).Loop); ok {
		player.SetLoop(mode)
	}
	added, err := player.Enqueue(tracks)
	if err != nil {
		return fmt.Errorf("queue is full; %d mood tracks were added", added)
	}
	if added == 0 {
		return errors.New("these mood songs are already playing or queued")
	}
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
	}
	message := fmt.Sprintf("🎧 Hindi %s playlist queued: %d tracks, about %s.", mood.key, added, music.FormatDuration(total))
	if total < moodMinDuration {
		message = fmt.Sprintf("🎧 Only %s of unique songs were found, so I queued the %d available %s tracks.", music.FormatDuration(total), added, mood.key)
	}
	b.reply(c.ctx, c.peer, c.replyTo, message)
	return nil
}

func validateMoodTracks(mood string, tracks []music.Track) error {
	if len(tracks) == 0 {
		return fmt.Errorf("could not find any playable %s songs; try again shortly", mood)
	}
	return nil
}

func selectMoodTracks(infos []ytdl.Info, known map[string]struct{}, requesterID int64, requesterName string) ([]music.Track, time.Duration) {
	selected := make([]music.Track, 0, len(infos))
	var total time.Duration
	for _, info := range infos {
		if info.Live || info.Duration <= 0 {
			continue
		}
		key := videoKey(info.WebpageURL)
		if key == "" {
			key = "title:" + strings.ToLower(strings.Join(strings.Fields(info.Title), " "))
		}
		if _, exists := known[key]; exists {
			continue
		}
		if total+info.Duration > moodMaxDuration {
			continue
		}
		known[key] = struct{}{}
		selected = append(selected, music.Track{
			Title:         info.Title,
			URL:           info.WebpageURL,
			Duration:      info.Duration,
			Uploader:      info.Uploader,
			Artist:        info.Artist,
			Thumbnail:     info.Thumbnail,
			RequesterID:   requesterID,
			RequesterName: requesterName,
		})
		total += info.Duration
		if total >= moodTargetDuration {
			break
		}
	}
	return selected, total
}

func moodByKey(key string) (moodOption, bool) {
	for _, mood := range moodOptions {
		if mood.key == key {
			return mood, true
		}
	}
	return moodOption{}, false
}

func isSameVideo(a, b string) bool {
	return videoKey(a) != "" && videoKey(a) == videoKey(b)
}

func videoKey(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return strings.ToLower(strings.TrimSpace(raw))
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "youtu.be" {
		return "youtube:" + strings.Trim(parsed.Path, "/")
	}
	if host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") {
		if id := parsed.Query().Get("v"); id != "" {
			return "youtube:" + id
		}
		parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
			return "youtube:" + parts[1]
		}
	}
	return strings.ToLower(parsed.String())
}
