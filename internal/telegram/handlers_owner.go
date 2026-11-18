// Yash Go Music Bot
// File: internal/telegram/handlers_owner.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

func (b *Bot) cmdOwner(c *cmdCtx) {
	if !b.requireOwner(c) {
		return
	}
	b.say(c, b.ownerHelpText())
}

func (b *Bot) ownerHelpText() string {
	p := b.cfg.Prefix
	return "👑 OWNER COMMANDS\n\n" +
		p + "sudolist — list sudo users\n" +
		p + "addsudo <user id> — add sudo user\n" +
		p + "rmsudo <user id> — remove sudo user\n" +
		p + "broadcast <message> — send to known users and groups; reply to copy a message\n" +
		p + "restart — gracefully restart the bot\n" +
		p + "speedtest — test download speed\n" +
		p + "ac — list active voice players\n" +
		p + "log [lines] — show recent log lines"
}

func (b *Bot) cmdSudo(c *cmdCtx, operation, args string) {
	if !b.isOwnerID(c.userID) {
		b.say(c, "🚫 Only the configured owner can manage sudo users.")
		return
	}
	fields := strings.Fields(args)
	if operation == "" {
		if len(fields) == 0 {
			operation = "list"
		} else {
			operation = strings.ToLower(fields[0])
			fields = fields[1:]
		}
	}
	switch operation {
	case "list", "sudolist":
		ids := b.store.SudoIDs()
		if len(ids) == 0 {
			b.say(c, fmt.Sprintf("👑 Owner: %d\nSudo list is empty.", b.cfg.OwnerID))
			return
		}
		lines := []string{fmt.Sprintf("👑 Owner: %d", b.cfg.OwnerID), "🛡 Sudo users:"}
		for i, id := range ids {
			lines = append(lines, fmt.Sprintf("%d. %d", i+1, id))
		}
		b.say(c, strings.Join(lines, "\n"))
	case "add", "addsudo":
		b.changeSudo(c, fields, true)
	case "remove", "rm", "rmsudo", "del":
		b.changeSudo(c, fields, false)
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"sudo list|add <user id>|remove <user id>")
	}
}

func (b *Bot) changeSudo(c *cmdCtx, fields []string, add bool) {
	arg := ""
	if len(fields) > 0 {
		arg = fields[0]
	}
	id, ok := targetUserID(c, arg)
	if !ok {
		command := "addsudo"
		if !add {
			command = "rmsudo"
		}
		b.say(c, "❓ Usage: "+b.cfg.Prefix+command+" <user id>")
		return
	}
	if id == b.cfg.OwnerID {
		b.say(c, "ℹ️ The owner cannot be added to or removed from the sudo list.")
		return
	}
	ids := b.store.SudoIDs()
	found := false
	for _, current := range ids {
		if current == id {
			found = true
			break
		}
	}
	if add && found {
		b.say(c, fmt.Sprintf("ℹ️ %d is already a sudo user.", id))
		return
	}
	if !add && !found {
		b.say(c, fmt.Sprintf("ℹ️ %d is not a sudo user.", id))
		return
	}
	if add {
		ids = append(ids, id)
	} else {
		kept := ids[:0]
		for _, current := range ids {
			if current != id {
				kept = append(kept, current)
			}
		}
		ids = kept
	}
	if err := b.store.SetSudoIDs(ids); err != nil {
		b.log.Warn("could not update sudo users", "user", id, "err", err)
		b.say(c, "❌ Could not save the sudo list.")
		return
	}
	action := "added to"
	if !add {
		action = "removed from"
	}
	b.say(c, fmt.Sprintf("✅ %d %s the sudo list.", id, action))
}

func (b *Bot) cmdBroadcast(c *cmdCtx, args string) {
	if !b.requireOwner(c) {
		return
	}
	if b.apiSender == nil {
		b.say(c, "❌ Broadcast requires BOT_TOKEN to be configured.")
		return
	}

	text := strings.TrimSpace(args)
	sourceChat := chatIDOfInputPeer(c.peer)
	sourceMessage := 0
	if c.msg != nil {
		if header, ok := c.msg.ReplyTo.(*tg.MessageReplyHeader); ok {
			sourceMessage = header.ReplyToMsgID
		}
	}
	if text == "" && sourceMessage == 0 {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"broadcast <message> — or reply to a message with /broadcast")
		return
	}
	chats := b.store.ChatIDs()
	if len(chats) == 0 {
		b.say(c, "ℹ️ No chats are registered for broadcast yet.")
		return
	}

	b.broadcastMu.Lock()
	if b.broadcasting {
		b.broadcastMu.Unlock()
		b.say(c, "ℹ️ A broadcast is already in progress.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	b.broadcasting = true
	b.broadcastCancel = cancel
	b.broadcastMu.Unlock()

	b.say(c, fmt.Sprintf("📣 Broadcast started for %d chats.", len(chats)))
	peer := c.peer
	go func() {
		defer cancel()
		b.sendBroadcast(ctx, peer, chats, text, sourceChat, sourceMessage)
	}()
}

func (b *Bot) sendBroadcast(ctx context.Context, peer tg.InputPeerClass, chats []int64, text string, sourceChat int64, sourceMessage int) {
	defer func() {
		b.broadcastMu.Lock()
		b.broadcasting = false
		b.broadcastCancel = nil
		b.broadcastMu.Unlock()
	}()

	sent, failed := 0, 0
	for i, chatID := range chats {
		if ctx.Err() != nil {
			failed += len(chats) - i
			break
		}
		sendCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		var err error
		if text != "" {
			err = b.apiSender.sendText(sendCtx, chatID, text, 0, "", nil)
		} else {
			err = b.apiSender.copyMessage(sendCtx, chatID, sourceChat, sourceMessage)
		}
		cancel()
		if err != nil {
			failed++
			b.log.Warn("broadcast delivery failed", "chat", chatID, "err", err)
		} else {
			sent++
		}
		time.Sleep(40 * time.Millisecond)
	}
	b.reply(ctx, peer, 0, fmt.Sprintf("📣 Broadcast finished. Sent: %d; failed: %d.", sent, failed))
}

func (b *Bot) cmdRestart(c *cmdCtx) {
	if !b.requireOwner(c) {
		return
	}
	b.runMu.Lock()
	cancel := b.runCancel
	b.runMu.Unlock()
	if cancel == nil {
		b.say(c, "❌ The bot is not running under a restartable context.")
		return
	}
	b.restartRequested.Store(true)
	b.say(c, "♻️ Shutting down and restarting…")
	time.AfterFunc(500*time.Millisecond, cancel)
}

func (b *Bot) cmdSpeedtest(c *cmdCtx) {
	if !b.requireOwner(c) {
		return
	}
	b.say(c, "🌐 Testing download speed (1 MB)…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		const bytesToRead = int64(1 << 20)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			"https://speed.cloudflare.com/__down?bytes=1048576", nil)
		if err != nil {
			b.log.Warn("could not create speedtest request", "err", err)
			return
		}
		start := time.Now()
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			b.reply(ctx, c.peer, 0, "❌ Speed test failed: "+err.Error())
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			b.reply(ctx, c.peer, 0, fmt.Sprintf("❌ Speed test service returned HTTP %d.", resp.StatusCode))
			return
		}
		read, err := io.Copy(io.Discard, io.LimitReader(resp.Body, bytesToRead))
		if err != nil {
			b.reply(ctx, c.peer, 0, "❌ Speed test download failed: "+err.Error())
			return
		}
		elapsed := time.Since(start)
		if elapsed <= 0 || read == 0 {
			b.reply(ctx, c.peer, 0, "❌ Speed test returned no data.")
			return
		}
		mbps := float64(read*8) / elapsed.Seconds() / 1_000_000
		b.reply(ctx, c.peer, 0, fmt.Sprintf("🌐 Download speed: %.2f Mbps\n📦 Received: %.2f MB\n⏱ Time: %s",
			mbps, float64(read)/(1<<20), elapsed.Round(time.Millisecond)))
	}()
}

func (b *Bot) cmdActiveCalls(c *cmdCtx) {
	if !b.requireOwner(c) {
		return
	}
	lines := []string{"📞 Active voice players:"}
	for _, player := range b.manager.Players() {
		if player.Closed() {
			continue
		}
		if track, ok := player.Current(); ok {
			lines = append(lines, fmt.Sprintf("• Chat %d — %s", player.ChatID(), track.Title))
		} else {
			lines = append(lines, fmt.Sprintf("• Chat %d — connected, idle", player.ChatID()))
		}
	}
	if len(lines) == 1 {
		b.say(c, "📞 No active voice players.")
		return
	}
	b.say(c, strings.Join(lines, "\n"))
}

func (b *Bot) cmdOwnerLog(c *cmdCtx, args string) {
	if !b.requireOwner(c) {
		return
	}
	if _, ok := c.msg.PeerID.(*tg.PeerUser); !ok {
		b.say(c, "🔒 Use /log in a private chat so log contents are not exposed in a group.")
		return
	}
	limit := 20
	if raw := strings.TrimSpace(args); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 50 {
			b.say(c, "❓ Usage: "+b.cfg.Prefix+"log [1-50]")
			return
		}
		limit = value
	}
	file, err := os.Open(b.cfg.LogFile)
	if err != nil {
		b.log.Warn("could not open log file for owner command", "path", b.cfg.LogFile, "err", err)
		b.say(c, "❌ Could not read the configured log file.")
		return
	}
	defer file.Close()

	lines := make([]string, limit)
	count, index := 0, 0
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		lines[index] = scanner.Text()
		index = (index + 1) % limit
		count++
	}
	if err := scanner.Err(); err != nil {
		b.log.Warn("could not scan log file", "path", b.cfg.LogFile, "err", err)
		b.say(c, "❌ Could not read the configured log file.")
		return
	}
	if count == 0 {
		b.say(c, "📝 Log file is empty.")
		return
	}
	start := 0
	if count > limit {
		start = index
	}
	out := make([]string, 0, minInt(count, limit))
	for i := 0; i < minInt(count, limit); i++ {
		out = append(out, lines[(start+i)%limit])
	}
	text := strings.Join(out, "\n")
	if len(text) > maxMessageLength {
		text = text[len(text)-maxMessageLength:]
	}
	b.say(c, "📝 Recent logs:\n"+text)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
