// Yash Go Music Bot
// File: internal/telegram/handlers_play.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"fmt"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
	stdhtml "html"
	"strings"
	"time"
)

func (b *Bot) cmdPlay(c *cmdCtx, args string) {
	b.cmdPlayMode(c, args, false)
}

func (b *Bot) cmdVPlay(c *cmdCtx, args string) {
	b.cmdPlayMode(c, args, true)
}

func (b *Bot) cmdPlayMode(c *cmdCtx, args string, video bool) {
	if video && !b.cfg.EnableVPlay {
		b.say(c, "❌ Video play is disabled. Set ENABLE_VPLAY=true in .env to enable it.")
		return
	}
	if args == "" {
		command := "play"
		if video {
			command = "vplay"
		}
		usage := " <song name or YouTube/SoundCloud link>"
		if !video {
			usage = " <song name, YouTube/SoundCloud link, or @username>"
		}
		b.say(c, "❓ Usage: "+b.cfg.Prefix+command+usage)
		return
	}
	if !b.adminPlayAllowed(c) {
		return
	}
	endPlayRequest := b.beginPlayRequest(c.chatID)
	defer endPlayRequest()

	loading := b.startLoading(c)

	resolveCtx, cancel := context.WithTimeout(c.ctx, 90*time.Second)
	defer cancel()
	type playerPrep struct {
		p       *music.Player
		created bool
		err     error
	}
	prepareCtx, cancelPrepare := context.WithCancel(c.ctx)
	defer cancelPrepare()
	prepareCommand := *c
	prepareCommand.ctx = prepareCtx
	prepCh := make(chan playerPrep, 1)
	go func() {
		p, created, err := b.ensurePlayer(&prepareCommand)
		prepCh <- playerPrep{p: p, created: created, err: err}
	}()

	// A text search should queue only its best match; URL playlists still
	// resolve all of their entries regardless of this search-result limit.
	resolveStarted := time.Now()
	var err error
	var tracks []music.Track
	if !video && isProfileAudioRequest(args) {
		tracks, err = b.resolveProfileAudio(resolveCtx, args, c)
	} else {
		var infos []ytdl.Info
		if video {
			infos, err = b.yt.Resolve(resolveCtx, args, 1)
		} else {
			infos, err = b.yt.ResolveAndStream(resolveCtx, args)
		}
		for _, info := range infos {
			if b.cfg.SongDurationLimit > 0 && info.Duration > b.cfg.SongDurationLimit {
				continue
			}
			tracks = append(tracks, music.Track{
				Title:         info.Title,
				URL:           info.WebpageURL,
				Duration:      info.Duration,
				Uploader:      info.Uploader,
				Artist:        info.Artist,
				Thumbnail:     info.Thumbnail,
				Live:          info.Live,
				Video:         video,
				RequesterID:   c.userID,
				RequesterName: c.userName,
			})
		}
	}
	b.log.Info("play request resolution completed",
		"chat", c.chatID,
		"video", video,
		"duration", time.Since(resolveStarted),
		"tracks", len(tracks),
		"error", err,
	)
	loading.finish()
	if err != nil {
		cancelPrepare()
		prepared := <-prepCh
		if prepared.err == nil && prepared.created {
			prepared.p.Close("play request failed")
		}
		b.say(c, "❌ Could not resolve: "+err.Error())
		return
	}

	if len(tracks) == 0 {
		cancelPrepare()
		prepared := <-prepCh
		if prepared.err == nil && prepared.created {
			prepared.p.Close("play request returned no playable tracks")
		}
		if !video && isProfileAudioRequest(args) {
			b.say(c, "❌ No playable profile audio was found for that user.")
		} else {
			b.say(c, "❌ No playable tracks were found within the configured duration limit.")
		}
		return
	}

	prepared := <-prepCh
	if prepared.err != nil {
		b.say(c, "❌ "+prepared.err.Error())
		return
	}
	p, created := prepared.p, prepared.created
	if mode, ok := music.ParseLoopMode(b.store.Get(c.chatID).Loop); ok {
		p.SetLoop(mode)
	}

	added, startsNow, err := p.EnqueueWithStatus(tracks)
	if err != nil {
		b.say(c, fmt.Sprintf("⚠️ Queue is full (%d tracks). %d tracks added.", b.cfg.MaxQueueSize, added))
		return
	}
	if added == 0 && len(tracks) > 0 {
		b.say(c, "ℹ️ This song is already playing or queued.")
		return
	}
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
	}

	if startsNow {
		if queued := added - 1; queued > 0 {
			b.say(c, fmt.Sprintf("➕ %d more tracks queued.", queued))
		}
		return
	}

	switch {
	case added == 1:
		t := tracks[0]
		position := 0
		for i, queued := range p.QueueSnapshot() {
			if queued.URL == t.URL {
				position = i
				break
			}
		}
		b.sendQueuedTrackCard(c, t, position)
	case added > 1:
		b.sendQueuedPlaylistCard(c, added, tracks, p)
	}
}

func (b *Bot) sendQueuedTrackCard(c *cmdCtx, track music.Track, position int) {
	text := queuedTrackMessage(track, position)
	b.sendQueuedCard(c, []music.Track{track}, position, text)
}

// queuedTrackMessage returns the HTML text of the "added to queue" card.
// position is kept for callers; the new layout does not print it.
func queuedTrackMessage(track music.Track, position int) string {
	return queuedCardText(track, 0)
}

// queuedCardText builds the card. playlist > 1 adds a "PLAYLIST" line.
func queuedCardText(track music.Track, playlist int) string {
	requester := truncateText(oneLine(track.RequesterName), 60)
	if requester == "" {
		requester = "Unknown"
	}
	lines := []string{
		"🎧 " + fancyText("Title") + " : " + stdhtml.EscapeString(truncateText(oneLine(track.Title), 90)),
		"◷ " + fancyText("Duration") + " : " + queuedTrackClock(track),
		"♙ " + fancyText("Loaded by") + " : " + stdhtml.EscapeString(requester),
	}
	if playlist > 1 {
		lines = append(lines, fmt.Sprintf("▣ %s : %d %s", fancyText("Playlist"), playlist, fancyText("tracks")))
	}
	return "<blockquote>✦ ♫ " + fancyText("Added to queue") + "</blockquote>\n" +
		"<blockquote>" + strings.Join(lines, "\n") + "</blockquote>"
}

// queuedTrackClock formats the duration as 05:01 (or 1:05:01 for long tracks).
func queuedTrackClock(track music.Track) string {
	if track.Live || track.Duration <= 0 {
		return fancyText("live")
	}
	duration := track.Duration.Round(time.Second)
	hours := int(duration / time.Hour)
	minutes := int((duration % time.Hour) / time.Minute)
	seconds := int((duration % time.Minute) / time.Second)
	if hours > 0 {
		return fmt.Sprintf("%d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func queuedTrackLength(track music.Track) string {
	if track.Live || track.Duration <= 0 {
		return "live"
	}
	duration := track.Duration.Round(time.Second)
	hours := int(duration / time.Hour)
	minutes := int((duration % time.Hour) / time.Minute)
	seconds := int((duration % time.Minute) / time.Second)
	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	}
	return fmt.Sprintf("%dm %ds", int(duration/time.Minute), seconds)
}

func (b *Bot) sendQueuedPlaylistCard(c *cmdCtx, added int, tracks []music.Track, p *music.Player) {
	first := tracks[0]
	position := 0
	for i, queued := range p.QueueSnapshot() {
		if queued.URL == first.URL {
			position = i
			break
		}
	}
	text := queuedCardText(first, added)
	requested := make(map[string]bool, len(tracks))
	for _, track := range tracks {
		requested[track.URL] = true
	}
	cardTracks := make([]music.Track, 0, added)
	for _, queued := range p.QueueSnapshot() {
		if requested[queued.URL] && len(cardTracks) < added {
			cardTracks = append(cardTracks, queued)
		}
	}
	if len(cardTracks) == 0 {
		cardTracks = []music.Track{first}
	}
	b.sendQueuedCard(c, cardTracks, position, text)
}

func (b *Bot) sendQueuedCard(c *cmdCtx, tracks []music.Track, position int, text string) {
	markup := queuedCardMarkup(position)
	if b.apiSender != nil {
		chatID := chatIDOfInputPeer(c.peer)
		messageID, err := b.apiSender.sendTextWithID(c.ctx, chatID, text, c.replyTo, "HTML", markup)
		if err == nil {
			b.rememberQueueCard(c.chatID, messageID, tracks)
			return
		}
		b.log.Warn("could not send queued text card", "chat", c.chatID, "err", err)
	}
	if err := b.sendHTML(c.ctx, c.peer, c.replyTo, text, nil, markup); err != nil {
		b.log.Warn("could not send queued card fallback", "chat", c.chatID, "err", err)
	}
}

func queuedCardMarkup(position int) map[string]any {
	return map[string]any{
		"inline_keyboard": [][]map[string]any{{
			{"text": fancyText("play now"), "callback_data": fmt.Sprintf("queue:play:%d", position), "style": "success"},
			{"text": fancyText("close"), "callback_data": fmt.Sprintf("queue:close:%d", position), "style": "danger"},
		}},
	}
}

// cmdLofi starts a lofi radio stream (24/7 live) or a "lofi <mood>" search.
func (b *Bot) cmdLofi(c *cmdCtx, args string) {
	if !b.adminPlayAllowed(c) {
		return
	}
	target := b.cfg.LofiURL
	label := "lofi radio (24/7)"
	if mood := strings.TrimSpace(args); mood != "" {
		target = "lofi " + mood
		label = "lofi: " + mood
	}
	b.say(c, "🎧 Lofi mode on — loading "+label+"…")

	ctx, cancel := context.WithTimeout(c.ctx, 120*time.Second)
	defer cancel()
	infos, err := b.yt.Resolve(ctx, target, 1)
	if err != nil {
		b.say(c, "❌ Lofi load failed: "+err.Error())
		return
	}
	if len(infos) == 0 {
		b.say(c, "❌ No lofi stream found.")
		return
	}
	info := infos[0]

	p, created, err := b.ensurePlayer(c)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	track := music.Track{
		Title:         info.Title,
		URL:           info.WebpageURL,
		Duration:      info.Duration,
		Uploader:      info.Uploader,
		Artist:        info.Artist,
		Thumbnail:     info.Thumbnail,
		Live:          info.Live,
		RequesterID:   c.userID,
		RequesterName: c.userName,
	}
	if err := p.PlayNow(track); err != nil {
		b.say(c, "⚠️ "+err.Error())
		return
	}
	p.SetLoop(music.LoopTrack)
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
	}
}

func (b *Bot) cmdSearch(c *cmdCtx, args string) {
	if args == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"search <query>")
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 60*time.Second)
	defer cancel()
	infos, err := b.yt.Search(ctx, args, b.cfg.SearchResults)
	if err != nil {
		b.say(c, "❌ Search fail: "+err.Error())
		return
	}
	lines := []string{"🔎 Results for: " + args}
	for i, info := range infos {
		lines = append(lines, formatTrackLine(i+1, info.Title, music.FormatDuration(info.Duration)))
	}
	lines = append(lines, "", "To play: "+b.cfg.Prefix+"play <exact title or link>")
	b.say(c, strings.Join(lines, "\n"))
}

// cmdPlayForce drops the current stream and queue, then plays the request.
func (b *Bot) cmdPlayForce(c *cmdCtx, args string) {
	b.cmdPlayForceMode(c, args, false)
}

func (b *Bot) cmdVPlayForce(c *cmdCtx, args string) {
	b.cmdPlayForceMode(c, args, true)
}

func (b *Bot) cmdPlayForceMode(c *cmdCtx, args string, video bool) {
	if strings.TrimSpace(args) == "" {
		command := "playforce"
		if video {
			command = "vplayforce"
		}
		b.say(c, "❓ Usage: "+b.cfg.Prefix+command+" <song name or link>")
		return
	}
	if !b.adminPlayAllowed(c) {
		return
	}
	if p := b.manager.Get(c.chatID); p != nil && !p.Closed() {
		_, _ = p.Stop()
		b.stopVideoPresentation(c.chatID)
		b.say(c, "⚡ Force play — current stream stopped.")
	}
	b.cmdPlayMode(c, args, video)
}

// channelPlayURL turns a stored channel id, handle or link into a videos URL.
func channelPlayURL(id string) string {
	switch {
	case id == "":
		return ""
	case strings.HasPrefix(id, "http://"), strings.HasPrefix(id, "https://"):
		return id
	case strings.HasPrefix(id, "@"):
		return "https://www.youtube.com/" + id + "/videos"
	default:
		return "https://www.youtube.com/channel/" + id + "/videos"
	}
}

// cmdChannelPlay connects a channel so it streams whenever the queue is empty.
func (b *Bot) cmdChannelPlay(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	arg := strings.TrimSpace(args)
	if arg == "" {
		current := b.store.Get(c.chatID).ChannelPlay
		if current == "" {
			current = "disabled"
		}
		b.say(c, "📺 Channel play: "+current+"\nUsage: "+b.cfg.Prefix+"channelplay <channel id | @handle | url>  •  "+b.cfg.Prefix+"channelplay disable")
		return
	}
	switch strings.ToLower(arg) {
	case "disable", "off", "none":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.ChannelPlay = "" }); err != nil {
			b.say(c, "❌ Could not disable channel play: "+err.Error())
			return
		}
		b.say(c, "📺 Channel play disabled.")
		return
	}
	if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.ChannelPlay = arg }); err != nil {
		b.say(c, "❌ Could not save channel play setting: "+err.Error())
		return
	}
	b.say(c, "📺 Channel play connected: "+arg+"\n▸ New tracks stream automatically when the queue is empty.")
	b.audit(c.chatID, "📺 channel play set: "+arg)
}
