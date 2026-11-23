// Yash Go Music Bot
// File: internal/telegram/handlers_admin.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	"gomusicbot/internal/store"
	"strconv"
	"strings"

	"github.com/gotd/td/tg"
)

// cmdReload refreshes the cached admin list of the chat.
func (b *Bot) cmdReload(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	ids, err := b.reloadAdmins(c.ctx, c.chatID, c.peer)
	if err != nil {
		b.say(c, "❌ Could not refresh the admin cache: "+err.Error())
		return
	}
	b.say(c, fmt.Sprintf("♻️ Admin cache refreshed — %d admins loaded.", len(ids)))
}

// cmdAdmin toggles chat options, currently only "admin play on|off".
func (b *Bot) cmdAdmin(c *cmdCtx, args string) {
	if !b.requireGroupAdmin(c) {
		return
	}
	usage := "❓ Usage: " + b.cfg.Prefix + "admin play on|off"
	fields := strings.Fields(strings.ReplaceAll(args, "=", " "))
	if len(fields) == 0 {
		b.say(c, "⚙️ Admin-only play: "+onOff(b.store.Get(c.chatID).PlayAdminOnly)+"\n"+usage)
		return
	}
	if !strings.EqualFold(fields[0], "play") {
		b.say(c, usage)
		return
	}
	if len(fields) < 2 {
		b.say(c, "⚙️ Admin-only play: "+onOff(b.store.Get(c.chatID).PlayAdminOnly)+"\n"+usage)
		return
	}
	switch strings.ToLower(fields[1]) {
	case "on", "enable", "enabled", "true", "1":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.PlayAdminOnly = true }); err != nil {
			b.say(c, "❌ Could not save admin-only play setting: "+err.Error())
			return
		}
		b.say(c, "🔐 Admin-only play is ON — only group admins can start playback.")
		b.audit(c.chatID, "🔐 Admin-only play enabled")
	case "off", "disable", "disabled", "false", "0":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.PlayAdminOnly = false }); err != nil {
			b.say(c, "❌ Could not save admin-only play setting: "+err.Error())
			return
		}
		b.say(c, "🔓 Admin-only play is OFF — everyone can start playback.")
		b.audit(c.chatID, "🔓 Admin-only play disabled")
	default:
		b.say(c, usage)
	}
}

// cmdAddCookies explains the safe, host-local cookie configuration.
func (b *Bot) cmdAddCookies(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	b.say(c, "🔐 Cookies are account sign-in credentials, so uploading them through Telegram is disabled. Put cookies.txt on the bot host, set YTDLP_COOKIES_FILE to its absolute path in .env, then restart the bot. Never share or commit the cookie file.")
}

// targetUserID resolves a command target from a numeric id or a replied message.
func targetUserID(c *cmdCtx, args string) (int64, bool) {
	args = strings.TrimSpace(args)
	if args != "" {
		if v, err := strconv.ParseInt(strings.TrimPrefix(args, "@"), 10, 64); err == nil && v != 0 {
			return v, true
		}
	}
	if c.msg != nil && c.msg.ReplyTo != nil {
		if header, ok := c.msg.ReplyTo.(*tg.MessageReplyHeader); ok && header.ReplyToPeerID != nil {
			if peer, ok := header.ReplyToPeerID.(*tg.PeerUser); ok && peer.UserID != 0 {
				return peer.UserID, true
			}
		}
	}
	return 0, false
}

// cmdAuth lets a chosen user use admin commands without group admin rights.
func (b *Bot) cmdAuth(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	if strings.HasPrefix(strings.TrimSpace(args), "@") {
		b.say(c, "❌ Use the numeric user id, or reply to that user's message (bots cannot resolve usernames).")
		return
	}
	id, ok := targetUserID(c, args)
	if !ok {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"auth <user id> — or reply to their message")
		return
	}
	if id == c.userID {
		b.say(c, "ℹ️ You already have admin rights here.")
		return
	}
	added := false
	if err := b.store.Update(c.chatID, func(ch *store.Chat) {
		for _, user := range ch.AuthUsers {
			if user == id {
				return
			}
		}
		ch.AuthUsers = append(ch.AuthUsers, id)
		added = true
	}); err != nil {
		b.say(c, "❌ Could not save the auth list: "+err.Error())
		return
	}
	if !added {
		b.say(c, fmt.Sprintf("ℹ️ %d is already on the auth list.", id))
		return
	}
	b.say(c, fmt.Sprintf("✅ %d can now use admin commands in this chat.", id))
	b.audit(c.chatID, fmt.Sprintf("🔑 auth added: %d", id))
}

// cmdUnauth removes a user from the auth list.
func (b *Bot) cmdUnauth(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	id, ok := targetUserID(c, args)
	if !ok {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"unauth <user id> — or reply to their message")
		return
	}
	removed := false
	if err := b.store.Update(c.chatID, func(ch *store.Chat) {
		kept := ch.AuthUsers[:0]
		for _, user := range ch.AuthUsers {
			if user == id {
				removed = true
				continue
			}
			kept = append(kept, user)
		}
		ch.AuthUsers = kept
	}); err != nil {
		b.say(c, "❌ Could not save the auth list: "+err.Error())
		return
	}
	if !removed {
		b.say(c, fmt.Sprintf("ℹ️ %d is not on the auth list.", id))
		return
	}
	b.say(c, fmt.Sprintf("🗑 %d can no longer use admin commands here.", id))
	b.audit(c.chatID, fmt.Sprintf("🔑 auth removed: %d", id))
}

// cmdAuthUsers prints the chat's auth list.
func (b *Bot) cmdAuthUsers(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	users := b.store.Get(c.chatID).AuthUsers
	if len(users) == 0 {
		b.say(c, "🔑 Auth list is empty.")
		return
	}
	lines := []string{fmt.Sprintf("🔑 Auth users — %d", len(users)), ""}
	for i, id := range users {
		lines = append(lines, fmt.Sprintf("%d. %d", i+1, id))
	}
	b.say(c, strings.Join(lines, "\n"))
}

// cmdLang stores the chat language.
func (b *Bot) cmdLang(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	current := b.store.Get(c.chatID).Lang
	if current == "" {
		current = "en"
	}
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "":
		b.say(c, "🌐 Language: "+current+"\nUsage: "+b.cfg.Prefix+"lang en")
	case "en", "english":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.Lang = "en" }); err != nil {
			b.say(c, "❌ Could not save language setting: "+err.Error())
			return
		}
		b.say(c, "🌐 Language set to English.")
	default:
		b.say(c, "❌ Only English (en) is supported right now.")
	}
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func (b *Bot) cmdSetLog(c *cmdCtx, args string) {
	if !b.isAdmin(c) {
		b.say(c, "🚫 This command is for chat admins only.")
		return
	}
	switch strings.ToLower(args) {
	case "on", "true", "1":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.LogEnabled = true }); err != nil {
			b.say(c, "❌ Could not save logging setting: "+err.Error())
			return
		}
		b.say(c, "📝 Playback logging is on for this chat.")
	case "off", "false", "0":
		if err := b.store.Update(c.chatID, func(ch *store.Chat) { ch.LogEnabled = false }); err != nil {
			b.say(c, "❌ Could not save logging setting: "+err.Error())
			return
		}
		b.say(c, "📝 Logging off.")
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"setlog on|off")
	}
}

func (b *Bot) cmdStats(c *cmdCtx) {
	b.say(c, b.statsText())
}

func (b *Bot) cmdID(c *cmdCtx) {
	b.say(c, fmt.Sprintf("🆔 Chat ID: %d\n👤 Your user ID: %d\n\nAdd a user ID to ADMINS to make that user an admin.",
		c.chatID, c.userID))
}
