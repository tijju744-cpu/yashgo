// Yash Go Music Bot
// File: internal/telegram/audit_format.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	stdhtml "html"
	"strings"

	"github.com/gotd/td/tg"
)

func (b *Bot) auditBotAdded(e tg.Entities, msg *tg.MessageService) {
	if msg == nil {
		return
	}
	bot := b.commandSelf()
	if bot == nil || bot.ID == 0 {
		return
	}
	actorID, added := groupAddActor(msg, bot.ID)
	if !added {
		return
	}

	chatID := chatIDOf(msg.PeerID)
	if chatID == 0 {
		return
	}

	actorName := "Unknown user"
	if user := e.Users[actorID]; user != nil {
		actorName = strings.TrimSpace(user.FirstName + " " + user.LastName)
		if actorName == "" && user.Username != "" {
			actorName = "@" + user.Username
		}
	}
	chatTitle := "Unknown group"
	switch peer := msg.PeerID.(type) {
	case *tg.PeerChannel:
		if channel := e.Channels[peer.ChannelID]; channel != nil {
			chatTitle = channel.Title
		}
	case *tg.PeerChat:
		if chat := e.Chats[peer.ChatID]; chat != nil {
			chatTitle = chat.Title
		}
	}

	b.auditHTML(chatID, formatBotAddedLog(b.botDisplayName(), chatTitle, chatID, actorName, actorID))
}

func groupAddActor(msg *tg.MessageService, botID int64) (int64, bool) {
	if msg == nil || botID <= 0 {
		return 0, false
	}
	switch action := msg.Action.(type) {
	case *tg.MessageActionChatAddUser:
		for _, userID := range action.Users {
			if userID == botID {
				return userIDOf(msg.FromID), true
			}
		}
	case *tg.MessageActionChatJoinedByLink:
		if userIDOf(msg.FromID) == botID {
			return action.InviterID, true
		}
	}
	return 0, false
}

func formatBotAddedLog(botName, groupName string, groupID int64, userName string, userID int64) string {
	return fmt.Sprintf(
		"♫ <b>Bot Started Successfully!</b>\n\n"+
			"👤 User : %s\n"+
			"🆔 User ID : <code>%s</code>\n"+
			"💬 Group : <b>%s</b>\n"+
			"🆔 Group ID : <code>%d</code>\n\n"+
			"<blockquote>✦ Powered by %s</blockquote>",
		htmlUserMention(userName, userID),
		htmlID(userID),
		stdhtml.EscapeString(groupName),
		groupID,
		stdhtml.EscapeString(botName),
	)
}

func formatSongStartedLog(botName, groupName string, groupID int64, trackTitle, requesterName string, requesterID int64) string {
	requester := strings.TrimSpace(requesterName)
	if requester == "" {
		requester = "Unknown"
	}
	return fmt.Sprintf(
		"♫ <b>Song Started Successfully!</b>\n\n"+
			"🎵 Song : <b>%s</b>\n"+
			"👤 Requested by : %s\n"+
			"💬 Group : <b>%s</b>\n"+
			"🆔 Group ID : <code>%d</code>\n\n"+
			"<blockquote>✦ Powered by %s</blockquote>",
		stdhtml.EscapeString(trackTitle),
		htmlUserMention(requester, requesterID),
		stdhtml.EscapeString(groupName),
		groupID,
		stdhtml.EscapeString(botName),
	)
}

func htmlUserMention(name string, userID int64) string {
	name = stdhtml.EscapeString(strings.TrimSpace(name))
	if name == "" {
		name = "Unknown"
	}
	if userID <= 0 {
		return name
	}
	return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, userID, name)
}

func htmlID(id int64) string {
	if id <= 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d", id)
}
