// Yash Go Music Bot
// File: internal/telegram/handlers_help.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import "strings"

func (b *Bot) cmdHelp(c *cmdCtx) {
	text, markup, markupJSON := b.helpText(), b.helpMarkup(), b.helpMarkupJSON()
	if isGroupPeer(c.peer) {
		text = b.groupHelpText()
		markup, markupJSON = b.groupHelpMarkup()
	}
	if err := b.sendStyled(c.ctx, c.peer, 0, text, markup, markupJSON); err != nil {
		b.log.Debug("could not send help card", "err", err)
		b.say(c, text)
	}
}

func (b *Bot) groupHelpText() string {
	return "✦ <b>HELP &amp; COMMANDS</b>\n\n<blockquote>" +
		"OPEN THE BOT IN PRIVATE TO BROWSE ALL AVAILABLE COMMANDS.\n\n" +
		"◎ ALL COMMANDS USE THE " + b.cfg.Prefix + " PREFIX.</blockquote>"
}

// adminHelpText lists the admin-only commands inside a quote block.
func (b *Bot) adminHelpText() string {
	p := b.cfg.Prefix
	lines := []string{
		p + "pause — ᴩᴀᴜsᴇ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ ᴩʟᴀʏɪɴɢ sᴛʀᴇᴀᴍ.",
		p + "resume — ʀᴇsᴜᴍᴇ ᴛʜᴇ ᴩᴀᴜsᴇᴅ sᴛʀᴇᴀᴍ.",
		p + "skip — sᴋɪᴩ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ sᴛʀᴇᴀᴍ ᴀɴᴅ ᴩʟᴀʏ ɴᴇxᴛ ᴛʀᴀᴄᴋ.",
		p + "stop — ᴄʟᴇᴀʀ ᴛʜᴇ ǫᴜᴇᴜᴇ ᴀɴᴅ ᴇɴᴅ sᴛʀᴇᴀᴍ.",
		p + "queue [page] — sʜᴏᴡ ᴛʜᴇ ǫᴜᴇᴜᴇᴅ ᴛʀᴀᴄᴋs ʟɪsᴛ.",
		p + "loop [enable/disable] — ʟᴏᴏᴩ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ sᴛʀᴇᴀᴍ.",
		p + "shuffle — sʜᴜꜰꜰʟᴇ ᴛʜᴇ ǫᴜᴇᴜᴇᴅ ᴛʀᴀᴄᴋs.",
		p + "seek [secs] — sᴇᴇᴋ sᴛʀᴇᴀᴍ ᴛᴏ ɢɪᴠᴇɴ ᴅᴜʀᴀᴛɪᴏɴ.",
		p + "seekback [secs] — ʙᴀᴄᴋᴡᴀʀᴅ sᴇᴇᴋ ᴛʜᴇ sᴛʀᴇᴀᴍ.",
		p + "reload — ʀᴇꜰʀᴇsʜ ᴀᴅᴍɪɴ ᴄᴀᴄʜᴇ.",
		p + "admin play [on/off] — group admins only; when on, only group admins can start playback.",
		p + "addcookies — show how to configure a local yt-dlp cookies file.",
	}
	lines = append(lines, p+"setlog on|off — log playback events in this chat")
	return helpCard("ADMIN", lines) + "\n\n▸ Group admins only."
}

// helpText is the entry card: every command group lives behind its own button.
func (b *Bot) helpText() string {
	return "✦ <b>HELP &amp; COMMANDS</b>\n\n<blockquote>" +
		"SELECT A CATEGORY BELOW TO VIEW AVAILABLE COMMANDS.\n\n" +
		"◎ ALL COMMANDS USE THE " + b.cfg.Prefix + " PREFIX.</blockquote>"
}

// helpSection returns the command card of one category.
func (b *Bot) helpSection(category string) (string, bool) {
	switch category {
	case "general":
		return b.generalHelpText(), true
	case "play":
		return b.playHelpText(), true
	case "queue":
		return b.queueHelpText(), true
	case "admin":
		return b.adminHelpText(), true
	case "audio":
		return b.audioHelpText(), true
	case "voice":
		return b.voiceHelpText(), true
	case "auth":
		return b.authHelpText(), true
	case "lang":
		return b.langHelpText(), true
	}
	return "", false
}

// htmlEscaper keeps placeholders like <song/link> from being parsed as tags.
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// helpCard renders one category card: a header plus its commands in a quote.
func helpCard(title string, lines []string) string {
	escaped := make([]string, len(lines))
	for i, line := range lines {
		escaped[i] = htmlEscaper.Replace(line)
	}
	return "✦ <b>" + title + "</b>\n\n<blockquote>" + strings.Join(escaped, "\n") + "</blockquote>"
}

// authHelpText documents the auth list commands.
func (b *Bot) authHelpText() string {
	p := b.cfg.Prefix
	return "✦ <b>AUTH</b>\n\n<blockquote>➻ ᴀᴜᴛʜ ᴜsᴇʀs ᴄᴀɴ ᴜsᴇ ᴀᴅᴍɪɴ ʀɪɢʜᴛs ᴡɪᴛʜᴏᴜᴛ ᴀᴅᴍɪɴ ʀɪɢʜᴛs ɪɴ ᴛʜᴇ ɢʀᴏᴜᴩ.</blockquote>\n\n<blockquote>" +
		strings.Join([]string{
			htmlEscaper.Replace(p + "auth [user] — ᴀᴅᴅ ᴀ ᴜsᴇʀ ᴛᴏ ᴀᴜᴛʜ ʟɪsᴛ."),
			htmlEscaper.Replace(p + "unauth [user] — ʀᴇᴍᴏᴠᴇ ᴀ ᴜsᴇʀ ꜰʀᴏᴍ ᴀᴜᴛʜ ʟɪsᴛ."),
			htmlEscaper.Replace(p + "authusers — sʜᴏᴡ ᴛʜᴇ ʟɪsᴛ ᴏꜰ ᴀᴜᴛʜ ᴜsᴇʀs ᴏꜰ ᴛʜᴇ ɢʀᴏᴜᴩ."),
		}, "\n") + "</blockquote>"
}

// langHelpText documents the language command.
func (b *Bot) langHelpText() string {
	p := b.cfg.Prefix
	return "✦ <b>LANG</b>\n\n<blockquote>» ᴄʜᴀɴɢᴇ ᴛʜᴇ ʙᴏᴛ ʟᴀɴɢᴜᴀɢᴇ ꜰᴏʀ ᴛʜɪs ɢʀᴏᴜᴩ.</blockquote>\n\n<blockquote>" +
		htmlEscaper.Replace(p+"lang — ᴄʜᴀɴɢᴇ ᴛʜᴇ ʟᴀɴɢᴜᴀɢᴇ ꜰᴏʀ ᴛʜɪs ᴄʜᴀᴛ.") + "</blockquote>"
}

func (b *Bot) generalHelpText() string {
	p := b.cfg.Prefix
	return helpCard("GENERAL", []string{
		p + "start — show the welcome card and support buttons",
		p + "ping — check whether the bot is online",
		p + "help — this command menu",
		p + "nowplaying — current track and progress",
		p + "id — show chat and user ids",
		p + "stats — bot statistics",
	})
}

func (b *Bot) playHelpText() string {
	p := b.cfg.Prefix
	lines := []string{
		"<u>⚙️ PLAY COMMANDS :</u>",
		"",
		p + "autoplay : GROUP ADMINS ONLY; OPEN THE AUTOPLAY CONTROL WHILE A SONG IS PLAYING.",
		"",
		p + "mood on|off : OPEN OR DISABLE THE HINDI MOOD PLAYLIST BUTTONS.",
		"",
		"force : STANDS FOR FORCE PLAY.",
		"",
		p + "play : STREAM AUDIO FOR A TRACK OR PLAY PROFILE AUDIO WITH @USERNAME.",
		"",
		p + "vplay : STREAM AUDIO AND VIDEO IN THE ACTIVE VOICE CHAT.",
		"",
		p + "playforce OR " + p + "vplayforce : FORCE PLAY STOPPING CURRENT STREAM.",
		"",
		p + "fvplay [SONG / URL / REPLY] : FORCE PLAY VIDEO STOPPING CURRENT STREAM.",
		"",
		"<u>⚙️ CHANNEL PLAY COMMANDS :</u>",
		"",
		p + "channelplay [ID/DISABLE] : CONNECT CHANNEL TO GROUP AND STREAM.",
		"",
		"Examples: " + p + "play Blinding Lights  |  " + p + "play @username",
	}
	body := "<blockquote>" + strings.Join(lines, "\n") + "</blockquote>"
	return body
}

func (b *Bot) queueHelpText() string {
	p := b.cfg.Prefix
	return helpCard("QUEUE", []string{
		p + "queue [page] — show the queued tracks list",
		p + "remove <pos> — remove a queued track",
		p + "move <from> <to> — reorder the queue",
		p + "shuffle — shuffle the queued tracks",
		p + "loop [enable/disable] — loop the current stream",
		p + "clear — empty the queue",
	})
}

func (b *Bot) audioHelpText() string {
	p := b.cfg.Prefix
	return helpCard("AUDIO", []string{
		p + "volume [0-200] — show or set the volume",
		p + "filter off|bassboost|nightcore|vaporwave|8d",
	})
}

func (b *Bot) voiceHelpText() string {
	p := b.cfg.Prefix
	return helpCard("VOICE", []string{
		p + "join — join the current voice chat",
		p + "leave — leave the voice chat",
		p + "247 on|off — stay in the voice chat when idle",
	})
}
