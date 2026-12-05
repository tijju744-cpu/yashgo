// Yash Go Music Bot
// File: internal/telegram/reply.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
)

const maxMessageLength = 3800
const loadingMessageText = "🪽 𝓛𝓸𝓪𝓭𝓲𝓷𝓰... 💫"

type loadingMessage struct {
	bot       *Bot
	peer      tg.InputPeerClass
	api       *tg.Client
	botAPI    *botAPISender
	chatID    int64
	messageID int
	startedAt time.Time
	stop      chan struct{}
	done      chan struct{}
	once      sync.Once
}

func (b *Bot) startLoading(c *cmdCtx) *loadingMessage {
	if c == nil || c.peer == nil {
		return nil
	}

	handle := &loadingMessage{
		bot:       b,
		peer:      c.peer,
		startedAt: time.Now(),
		stop:      make(chan struct{}),
		done:      make(chan struct{}),
	}
	handle.chatID = chatIDOfInputPeer(c.peer)

	// Send through the Bot API first so deletion always targets a message
	// created by the same bot identity.
	if b.apiSender != nil && handle.chatID != 0 {
		id, err := b.apiSender.sendTextWithID(c.ctx, handle.chatID, loadingMessageText, c.replyTo, "", nil)
		if err == nil && id > 0 {
			handle.botAPI = b.apiSender
			handle.messageID = id
			b.log.Info("loading indicator started", "chat", c.chatID, "message", id, "sender", "bot_api")
			go handle.animate()
			return handle
		}
		if err != nil {
			b.log.Warn("could not send loading message through Bot API", "chat", c.chatID, "err", err)
		}
	}

	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api != nil {
		id, err := sendMessage(c.ctx, api, c.peer, c.replyTo, loadingMessageText)
		if err == nil && id > 0 {
			handle.api = api
			handle.messageID = id
			b.log.Info("loading indicator started", "chat", c.chatID, "message", id, "sender", "mtproto")
			go handle.animate()
			return handle
		}
		if err != nil {
			b.log.Warn("could not send loading message through MTProto", "chat", c.chatID, "err", err)
		}
	}
	return nil
}

func (m *loadingMessage) animate() {
	defer close(m.done)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	dots := 1
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			text := "🪽 𝓛𝓸𝓪𝓭𝓲𝓷𝓰" + strings.Repeat(".", dots) + " 💫"
			if err := m.edit(text); err != nil {
				m.bot.log.Warn("could not animate loading message", "err", err)
				return
			}
			dots = dots%3 + 1
		}
	}
}

func (m *loadingMessage) edit(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	text = styledBotText(text)
	if m.api != nil {
		_, err := m.api.MessagesEditMessage(ctx, &tg.MessagesEditMessageRequest{
			Peer:    m.peer,
			ID:      m.messageID,
			Message: text,
		})
		return err
	}
	return m.botAPI.editText(ctx, m.chatID, m.messageID, text, "", nil)
}

func (m *loadingMessage) finish() {
	if m == nil {
		return
	}
	m.once.Do(func() {
		close(m.stop)
		<-m.done

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if m.api != nil {
			_, err = m.api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
				Revoke: true,
				ID:     []int{m.messageID},
			})
		} else {
			err = m.botAPI.deleteMessage(ctx, m.chatID, m.messageID)
		}
		if err != nil {
			m.bot.log.Warn("could not delete loading message", "chat", m.chatID, "message", m.messageID, "err", err)
		} else {
			m.bot.log.Info("loading indicator deleted", "chat", m.chatID, "message", m.messageID, "duration", time.Since(m.startedAt))
		}
	})
}

// reply sends text into the chat, optionally as a reply to replyTo.
func (b *Bot) reply(ctx context.Context, peer tg.InputPeerClass, replyTo int, text string) int {
	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api == nil || peer == nil || strings.TrimSpace(text) == "" {
		return 0
	}
	if len(text) > maxMessageLength {
		text = text[:maxMessageLength] + "…"
	}
	id, err := sendMessage(ctx, api, peer, replyTo, text)
	if err == nil {
		return id
	}
	// A stale MTProto access hash gives CHANNEL_INVALID; the HTTP Bot API only
	// needs the numeric chat id, so retry there instead of staying silent.
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if apiErr := b.apiSender.sendText(ctx, chatID, text, replyTo, "", nil); apiErr == nil {
			return 0
		} else {
			b.log.Warn("could not send chat message", "err", apiErr)
			return 0
		}
	}
	b.log.Warn("could not send chat message", "err", err)
	return 0
}

// chatIDOfInputPeer maps an input peer to the numeric id the Bot API expects.
func chatIDOfInputPeer(peer tg.InputPeerClass) int64 {
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		return -(1000000000000 + p.ChannelID)
	case *tg.InputPeerChat:
		return -p.ChatID
	case *tg.InputPeerUser:
		return p.UserID
	}
	return 0
}

func internalChatIDOfInputPeer(peer tg.InputPeerClass) int64 {
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		return p.ChannelID
	case *tg.InputPeerChat:
		return p.ChatID
	case *tg.InputPeerUser:
		return p.UserID
	}
	return 0
}

func sendMessage(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, replyTo int, text string) (int, error) {
	text = styledBotText(text)
	req := &tg.MessagesSendMessageRequest{
		Peer:     peer,
		Message:  text,
		RandomID: rand.Int63(), //nolint:gosec // message de-duplication id
	}
	if replyTo != 0 {
		req.ReplyTo = &tg.InputReplyToMessage{ReplyToMsgID: replyTo}
	}
	updates, err := api.MessagesSendMessage(ctx, req)
	if err != nil {
		return 0, err
	}
	return messageIDOf(updates), nil
}

func messageIDOf(updates tg.UpdatesClass) int {
	switch u := updates.(type) {
	case *tg.Updates:
		for _, upd := range u.Updates {
			if m, ok := upd.(*tg.UpdateNewMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID
				}
			}
			if m, ok := upd.(*tg.UpdateNewChannelMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID
				}
			}
		}
	case *tg.UpdatesCombined:
		for _, upd := range u.Updates {
			if m, ok := upd.(*tg.UpdateNewMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID
				}
			}
			if m, ok := upd.(*tg.UpdateNewChannelMessage); ok {
				if msg, ok := m.Message.(*tg.Message); ok {
					return msg.ID
				}
			}
		}
	}
	return 0
}

// chatIDOf maps a peer to the id used for per-chat settings.
func chatIDOf(peer tg.PeerClass) int64 {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		return p.ChannelID
	case *tg.PeerChat:
		return p.ChatID
	case *tg.PeerUser:
		return p.UserID
	}
	return 0
}

func userIDOf(peer tg.PeerClass) int64 {
	if p, ok := peer.(*tg.PeerUser); ok {
		return p.UserID
	}
	return 0
}

// inputPeer turns an update peer into an input peer using the update entities.
// A missing access hash is not fatal: the reply path falls back to the HTTP Bot
// API, which only needs the numeric chat id.
func inputPeer(e tg.Entities, peer tg.PeerClass) (tg.InputPeerClass, error) {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		if channel, ok := e.Channels[p.ChannelID]; ok && channel != nil {
			return &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}, nil
		}
		return &tg.InputPeerChannel{ChannelID: p.ChannelID}, nil
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}, nil
	case *tg.PeerUser:
		if user, ok := e.Users[p.UserID]; ok && user != nil {
			return &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash}, nil
		}
		return &tg.InputPeerUser{UserID: p.UserID}, nil
	}
	return nil, errors.New("unsupported peer type")
}

// parseCommand splits "/name@assistant args" into name and arguments.
func (b *Bot) parseCommand(text string) (name, args string, ok bool) {
	text = strings.TrimSpace(text)
	if text == "" || !strings.HasPrefix(text, b.cfg.Prefix) {
		return "", "", false
	}
	text = strings.TrimPrefix(text, b.cfg.Prefix)
	if text == "" {
		return "", "", false
	}
	head, rest, _ := strings.Cut(text, " ")
	head = strings.ToLower(strings.TrimSpace(head))
	if at := strings.Index(head, "@"); at >= 0 {
		mention := head[at+1:]
		if self := b.commandSelf(); self != nil && self.Username != "" && !strings.EqualFold(mention, self.Username) {
			return "", "", false
		}
		head = head[:at]
	}
	if head == "" {
		return "", "", false
	}
	return head, strings.TrimSpace(rest), true
}

// formatTrackLine is one queue entry.
func formatTrackLine(index int, name, duration string) string {
	if duration == "" {
		duration = "live"
	}
	return fmt.Sprintf("%d. %s [%s]", index, name, duration)
}
