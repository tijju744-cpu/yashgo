// Yash Go Music Bot
// File: internal/telegram/handlers_playback.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"strconv"
	"strings"
	"time"
)

func (b *Bot) cmdPause(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.Pause() {
		b.stopVideoPresentation(c.chatID)
		b.say(c, "⏸ Paused")
		return
	}
	b.say(c, "ℹ️ Already paused or nothing is playing.")
}

func (b *Bot) cmdResume(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.Resume() {
		if track, ok := p.Current(); ok && track.Video {
			b.startVideoPresentation(p, track, p.Position())
		}
		b.say(c, "▶️ Resumed")
		return
	}
	b.say(c, "ℹ️ Playback is not paused.")
}

func (b *Bot) cmdSkip(c *cmdCtx, args string) {
	if !b.requireGroupAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if _, ok := p.Current(); !ok {
		b.say(c, "The bot is not streaming in the video chat.")
		return
	}
	count := 1
	if args != "" {
		v, err := strconv.Atoi(args)
		if err != nil || v <= 0 {
			b.say(c, "❓ Usage: "+b.cfg.Prefix+"skip [positive number]")
			return
		}
		count = v
	}
	removed, err := p.Skip(count)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	msg := "⏭ Skipped"
	if removed > 0 {
		msg += fmt.Sprintf(" (+%d queued tracks)", removed)
	}
	b.say(c, msg)
}

// cmdStop stops playback, clears the queue and makes the assistant leave the
// voice chat right away.
func (b *Bot) cmdStop(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.manager.Get(c.chatID)
	if p == nil || p.Closed() {
		b.say(c, "ℹ️ Nothing was playing.")
		return
	}
	cleared, err := p.Stop()
	if err != nil {
		cleared = 0
	}
	b.stopVideoPresentation(c.chatID)
	b.manager.Leave(c.chatID, "stop command")
	b.say(c, fmt.Sprintf("⏹ Stopped — %d queued tracks cleared, assistant left the voice chat.", cleared))
	b.audit(c.chatID, "⏹ /stop — playback stopped, assistant left the voice chat")
}

func (b *Bot) cmdNowPlaying(c *cmdCtx) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	t, ok := p.Current()
	if !ok {
		b.say(c, "ℹ️ Nothing is playing right now.")
		return
	}
	pos := p.Position()
	duration := trackDuration(t)
	state := "▶️ Playing"
	if p.Paused() {
		state = "⏸ Paused"
	}
	lines := []string{
		state + ": " + t.Title,
		fmt.Sprintf("%s / %s", music.FormatDuration(pos), duration),
		progressBar(pos, t.Duration),
		fmt.Sprintf("🔊 %d%%  •  🔁 %s  •  🎛 %s", p.Volume(), p.Loop(), p.Filter().Label()),
		fmt.Sprintf("📜 Queue: %d", p.QueueLength()),
	}
	if t.RequesterName != "" {
		lines = append(lines, "🙋 "+t.RequesterName)
	}
	b.say(c, strings.Join(lines, "\n"))
}

func (b *Bot) cmdLoop(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, "🔁 Current loop mode: "+p.Loop().String()+
			"\nUsage: "+b.cfg.Prefix+"loop enable|disable")
		return
	}
	arg := strings.ToLower(strings.TrimSpace(args))
	switch arg {
	case "enable", "enabled", "on", "true", "1":
		arg = "track"
	case "disable", "disabled", "off", "false", "0":
		arg = "off"
	}
	mode, ok := music.ParseLoopMode(arg)
	if !ok {
		b.say(c, "❌ Valid modes: off, track, queue")
		return
	}
	if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.Loop = mode.String() }); err != nil {
		b.say(c, "❌ Could not save loop mode: "+err.Error())
		return
	}
	p.SetLoop(mode)
	b.say(c, "🔁 Loop mode: "+mode.String())
}

func (b *Bot) cmdShuffle(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.QueueLength() < 2 {
		b.say(c, "ℹ️ Shuffle needs at least 2 tracks in the queue.")
		return
	}
	p.Shuffle()
	b.say(c, "🔀 Queue shuffled.")
}

func (b *Bot) cmdVolume(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, fmt.Sprintf("🔊 Volume: %d%%", p.Volume()))
		return
	}
	v, err := strconv.Atoi(strings.TrimSuffix(args, "%"))
	if err != nil || v < 0 || v > 200 {
		b.say(c, "❌ Volume must be a number between 0 and 200: "+b.cfg.Prefix+"volume 80")
		return
	}
	oldVolume := p.Volume()
	if err := p.SetVolume(v); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	if err := b.store.Update(c.chatID, func(ch *store.Chat) {
		ch.Volume = v
		ch.VolumeSet = true
	}); err != nil {
		if revertErr := p.SetVolume(oldVolume); revertErr != nil {
			b.log.Error("could not restore volume after persistence failure", "chat", c.chatID, "err", revertErr)
		}
		b.restartVideoPresentation(p)
		b.say(c, "❌ Could not save volume: "+err.Error())
		return
	}
	b.restartVideoPresentation(p)
	b.say(c, fmt.Sprintf("🔊 Volume set to %d%%", v))
}

func (b *Bot) cmdSeek(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"seek 1:30")
		return
	}
	d, err := parseTimestamp(args)
	if err != nil {
		b.say(c, "❌ Give time as mm:ss or seconds, e.g. 1:30")
		return
	}
	if err := p.Seek(d); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.restartVideoPresentation(p)
	b.say(c, "⏩ Seeked to "+music.FormatDuration(d))
}

// cmdSeekBack rewinds the current track, 10 seconds when no argument is given.
func (b *Bot) cmdSeekBack(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	back := 10 * time.Second
	if args != "" {
		d, err := parseTimestamp(args)
		if err != nil || d <= 0 {
			b.say(c, "❓ Usage: "+b.cfg.Prefix+"seekback 30")
			return
		}
		back = d
	}
	target := p.Position() - back
	if target < 0 {
		target = 0
	}
	if err := p.Seek(target); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.restartVideoPresentation(p)
	b.say(c, "⏪ Seeked back to "+music.FormatDuration(target))
}

func (b *Bot) cmdFilter(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		names := make([]string, 0, len(music.FilterList()))
		for _, f := range music.FilterList() {
			names = append(names, string(f))
		}
		b.say(c, "🎛 Current filter: "+p.Filter().Label()+
			"\nAvailable: "+strings.Join(names, ", "))
		return
	}
	filter, ok := music.ParseFilter(args)
	if !ok {
		b.say(c, "❌ Unknown filter. Use off, bassboost, nightcore, vaporwave, 8d")
		return
	}
	oldFilter := p.Filter()
	if err := p.SetFilter(filter); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.Filter = string(filter) }); err != nil {
		if revertErr := p.SetFilter(oldFilter); revertErr != nil {
			b.log.Error("could not restore filter after persistence failure", "chat", c.chatID, "err", revertErr)
		}
		b.restartVideoPresentation(p)
		b.say(c, "❌ Could not save filter: "+err.Error())
		return
	}
	b.restartVideoPresentation(p)
	b.say(c, "🎛 Filter: "+filter.Label())
}

func (b *Bot) cmdJoin(c *cmdCtx) {
	p, created, err := b.ensurePlayer(c)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
		b.say(c, "🔊 Joined the voice chat. Now send "+b.cfg.Prefix+"play <song>.")
		return
	}
	b.say(c, fmt.Sprintf("🔊 Already connected (%d queued tracks).", p.QueueLength()))
}

func (b *Bot) cmdLeave(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	b.stopVideoPresentation(c.chatID)
	if !b.manager.Leave(c.chatID, "leave command") {
		b.say(c, "ℹ️ I am not in any voice chat.")
		return
	}
	b.audit(c.chatID, "🔇 Assistant ne voice chat chhodi")
	b.say(c, "👋 Voice chat chhod di.")
}

func (b *Bot) cmdStay(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, fmt.Sprintf("ℹ️ 24/7 mode: %v", p.Stay247()))
		return
	}
	var on bool
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "on", "true", "1":
		on = true
	case "off", "false", "0":
		on = false
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"247 on|off")
		return
	}
	if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.Stay247 = on }); err != nil {
		b.say(c, "❌ Could not save 24/7 mode: "+err.Error())
		return
	}
	p.SetStay247(on)
	if on {
		b.say(c, "♾ 24/7 mode on: I will stay in the voice chat even when the queue ends.")
		return
	}
	b.say(c, "⏹ 24/7 mode off: I will leave the voice chat when idle.")
}
