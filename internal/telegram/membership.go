// Yash Go Music Bot
// File: internal/telegram/membership.go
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
)

var errAssistantNotInGroup = errors.New("assistant is not in this group")

func (b *Bot) inviteAssistant(c *cmdCtx) error {
	if b.apiSender == nil {
		return errors.New("automatic assistant invite requires BOT_TOKEN")
	}
	assistantAPI := b.assistantAPIClient()
	if assistantAPI == nil || b.assistantSelf() == nil {
		return errors.New("assistant account is not ready to accept the group invite")
	}
	chatID := chatIDOfInputPeer(c.peer)
	if chatID == 0 {
		return errors.New("could not determine the group id for the assistant invite")
	}

	inviteCtx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
	defer cancel()
	link, err := b.apiSender.createAssistantInvite(inviteCtx, chatID)
	if err != nil {
		return fmt.Errorf("could not create a one-use group invite; make the bot a group admin with Invite Users permission: %w", err)
	}
	b.say(c, "➕ Assistant isn't in this group. Creating a temporary invite and joining it now…")
	defer func() {
		revokeCtx, revokeCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer revokeCancel()
		if err := b.apiSender.revokeAssistantInvite(revokeCtx, chatID, link); err != nil {
			b.log.Warn("could not revoke temporary assistant invite", "chat", chatID, "err", err)
		}
	}()

	hash, err := inviteHash(link)
	if err != nil {
		return err
	}
	joined, err := assistantAPI.MessagesImportChatInvite(inviteCtx, hash)
	alreadyMember := err != nil && strings.Contains(err.Error(), "USER_ALREADY_PARTICIPANT")
	if err != nil && !alreadyMember {
		return fmt.Errorf("assistant could not join using the temporary invite: %w", err)
	}
	if err == nil {
		switch result := joined.(type) {
		case *tg.MessagesChatInviteJoinResultOk:
			b.cacheInviteUpdates(result.Updates)
		default:
			return fmt.Errorf("unexpected Telegram invite result: %T", joined)
		}
	}
	if alreadyMember {
		b.log.Info("assistant was already a group member", "chat", chatID)
	} else {
		b.log.Info("assistant joined group using a temporary invite", "chat", chatID)
	}
	return nil
}

func (b *Bot) cacheInviteUpdates(updates tg.UpdatesClass) {
	switch result := updates.(type) {
	case *tg.Updates:
		b.cacheChats(result.Chats)
	case *tg.UpdatesCombined:
		b.cacheChats(result.Chats)
	}
}

func inviteHash(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Host != "t.me" && parsed.Host != "www.t.me" && parsed.Host != "telegram.me") {
		return "", errors.New("Telegram returned an invalid group invite link")
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) == 2 && parts[0] == "joinchat" {
		return parts[1], nil
	}
	if len(parts) == 1 {
		hash := strings.TrimPrefix(parts[0], "+")
		if hash != "" {
			return hash, nil
		}
	}
	return "", errors.New("Telegram returned an invite link without a valid invite hash")
}
