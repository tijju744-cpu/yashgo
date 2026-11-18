// Yash Go Music Bot
// File: internal/telegram/start.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/tg"
)

// startTemplate is the /start card. {user} and {bot} are replaced at send time.
const startTemplate = `★ ʜєʏ {user}

❖ ɪ ᴀᴍ {bot} ʏᴏᴜʀ ᴍᴜꜱɪᴄ ᴘʟᴀʏєʀ ʙᴏᴛ 🎧

<blockquote expandable>▸ ꜰᴀꜱᴛ • ʟᴀɢ ꜰʀєє • ɴᴏ ᴀᴅꜱ.
▸ ᴀᴜᴛᴏᴘʟᴀʏ, ᴀᴜᴅɪᴏ, ᴠɪᴅєᴏ ᴘʟᴀʏ.
▸ ʜɪɢʜ ǫᴜᴀʟɪᴛʏ ꜱᴏᴜɴᴅ ᴡɪᴛʜ ꜱᴍᴏᴏᴛʜ ꜱᴛʀєᴀᴍɪɴɢ.
▸ ʏᴏᴜᴛᴜʙє, ꜱᴘᴏᴛɪꜰʏ ᴀɴᴅ ᴍᴀɴʏ ꜱᴏᴜʀᴄєꜱ ꜱᴜᴘᴘᴏʀᴛєᴅ.
▸ ǫᴜєᴜє, ꜱᴋɪᴘ, ᴘᴀᴜꜱє, ʀєꜱᴜᴍє ᴀɴᴅ ʟᴏᴏᴘ ᴄᴏɴᴛʀᴏʟꜱ.
▸ 24/7 ᴏɴʟɪɴє, ʙᴜɪʟᴛ ꜰᴏʀ ʙєᴛᴛєʀ ᴠᴄ єxᴘєʀɪєɴᴄє.</blockquote>

❖ ᴀᴅᴅ ᴍє ᴛᴏ ʏᴏᴜʀ ɢʀᴏᴜᴘ ᴀɴᴅ єɴᴊᴏʏ ᴍᴜꜱɪᴄ ᴡɪᴛʜ ꜰʀɪєɴᴅꜱ 🎶
❖ ᴊᴜꜱᴛ ᴘʟᴀʏ, ʀєʟᴀx ᴀɴᴅ ᴠɪʙє 💫

▸ ᴍᴏʀє ɪɴꜰᴏ → ᴛᴀᴘ ʜєʟᴘ ʙᴜᴛᴛᴏɴ.`

// cmdStart sends the styled welcome card with inline buttons.
func (b *Bot) cmdStart(c *cmdCtx) {
	api := b.commandAPI()
	if api == nil {
		return
	}
	text := strings.ReplaceAll(startTemplate, "{user}", displayName(c.userName))
	text = strings.ReplaceAll(text, "{bot}", b.botDisplayName())

	// The card ships as a video message so the intro clip plays inline.
	if video := strings.TrimSpace(b.cfg.StartVideo); video != "" && b.apiSender != nil {
		if chatID := chatIDOfInputPeer(c.peer); chatID != 0 {
			if err := b.apiSender.sendVideo(c.ctx, chatID, video, text, 0, "HTML", b.startMarkupJSON()); err == nil {
				return
			} else {
				b.log.Warn("could not send start video, falling back to text", "err", err)
			}
		}
	}

	resolver := func(int64) (tg.InputUserClass, error) {
		return nil, errors.New("no user resolver")
	}
	sender := message.NewSender(api)
	_, err := sender.To(c.peer).Markup(b.startMarkup()).StyledText(c.ctx, html.String(resolver, text))
	if err == nil {
		return
	}
	b.log.Warn("could not send start card over MTProto, retrying via Bot API", "err", err)
	chatID := chatIDOfInputPeer(c.peer)
	if chatID == 0 || b.apiSender == nil {
		return
	}
	if apiErr := b.apiSender.sendText(c.ctx, chatID, text, 0, "HTML", b.startMarkupJSON()); apiErr != nil {
		b.log.Warn("could not send start card", "err", apiErr)
	}
}

// startMarkupJSON is the Bot API representation of startMarkup.
// startCardText renders the start card for the given display name.
func (b *Bot) startCardText(name string) string {
	text := strings.ReplaceAll(startTemplate, "{user}", displayName(name))
	return strings.ReplaceAll(text, "{bot}", b.botDisplayName())
}

func (b *Bot) startMarkupJSON() map[string]any {
	addURL, owner, support := b.startLinks()
	return map[string]any{
		"inline_keyboard": [][]map[string]any{
			{{"text": "『 ᴀᴅᴅ ᴍᴇ ᴛᴏ ʏᴏᴜʀ ɢʀᴏᴜᴘ 』", "url": addURL}},
			{
				{"text": "『 ᴏᴡɴᴇʀ 』", "url": owner},
				{"text": "『 ꜱᴜᴘᴘᴏʀᴛ 』", "url": support},
			},
			{{"text": "『 ʜᴇʟᴘ & ᴄᴏᴍᴍᴀɴᴅꜱ 』", "callback_data": "help"}},
		},
	}
}

func (b *Bot) botDisplayName() string {
	if self := b.commandSelf(); self != nil {
		if self.Username != "" {
			return "@" + self.Username
		}
		if self.FirstName != "" {
			return self.FirstName
		}
	}
	return "music bot"
}

func displayName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "there"
	}
	return name
}

// startLinks returns the three button targets.
func (b *Bot) startLinks() (addURL, owner, support string) {
	addURL = "https://t.me/" + strings.TrimPrefix(b.botDisplayName(), "@") + "?startgroup=true"
	owner = strings.TrimSpace(b.cfg.OwnerURL)
	if owner == "" {
		owner = b.ownerFallbackURL()
	}
	support = strings.TrimSpace(b.cfg.SupportURL)
	if support == "" {
		support = owner
	}
	return addURL, owner, support
}

// startMarkup builds the three button rows of the start card.
func (b *Bot) startMarkup() tg.ReplyMarkupClass {
	addURL, owner, support := b.startLinks()

	rows := []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "『 ᴀᴅᴅ ᴍᴇ ᴛᴏ ʏᴏᴜʀ ɢʀᴏᴜᴘ 』", Type: &tg.InlineButtonTypeURL{URL: addURL}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "『 ᴏᴡɴᴇʀ 』", Type: &tg.InlineButtonTypeURL{URL: owner}},
			{Text: "『 ꜱᴜᴘᴘᴏʀᴛ 』", Type: &tg.InlineButtonTypeURL{URL: support}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "『 ʜᴇʟᴘ & ᴄᴏᴍᴍᴀɴᴅꜱ 』", Type: &tg.InlineButtonTypeCallback{Data: []byte("help")}},
		}},
	}
	return &tg.ReplyInlineMarkup{Rows: rows}
}

// ownerFallbackURL links to the assistant account when OWNER_URL is unset.
func (b *Bot) ownerFallbackURL() string {
	if user := b.assistantSelf(); user != nil {
		if user.Username != "" {
			return "https://t.me/" + user.Username
		}
		if user.ID != 0 {
			return fmt.Sprintf("tg://user?id=%d", user.ID)
		}
	}
	return "https://t.me/telegram"
}

const (
	adminButtonText   = "• ᴀᴅᴍɪɴ •"
	authButtonText    = "• ᴀᴜᴛʜ •"
	langButtonText    = "• ʟᴀɴɢ •"
	audioButtonText   = "• ᴀᴜᴅɪᴏ •"
	voiceButtonText   = "• ᴠᴏɪᴄᴇ •"
	generalButtonText = "• ɢᴇɴᴇʀᴀʟ •"
	playButtonText    = "• ᴘʟᴀʏ •"
	queueButtonText   = "• ǫᴜᴇᴜᴇ •"
	backButtonText    = "• ʙᴀᴄᴋ •"
	closeButtonText   = "• ᴄʟᴏꜱᴇ •"
)

// helpMarkup is the keyboard under the help card: a grid of command categories.
func (b *Bot) helpMarkup() tg.ReplyMarkupClass {
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: adminButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("admin")}},
			{Text: authButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("auth")}},
			{Text: langButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("lang")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: generalButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("general")}},
			{Text: playButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("play")}},
			{Text: queueButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("queue")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: audioButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("audio")}},
			{Text: voiceButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("voice")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "• ᴏᴡɴᴇʀ •", Type: &tg.InlineButtonTypeCallback{Data: []byte("owner")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: backButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("start")}},
		}},
	}}
}

// categoryMarkup sits under every command card: BACK to the menu, CLOSE to delete.
func (b *Bot) categoryMarkup() tg.ReplyMarkupClass {
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: backButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("help")}},
			{Text: closeButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("close")}},
		}},
	}}
}

// helpMarkupJSON is the Bot API form of helpMarkup.
func (b *Bot) helpMarkupJSON() map[string]any {
	return map[string]any{"inline_keyboard": [][]map[string]any{
		{
			{"text": adminButtonText, "callback_data": "admin"},
			{"text": authButtonText, "callback_data": "auth"},
			{"text": langButtonText, "callback_data": "lang"},
		},
		{
			{"text": generalButtonText, "callback_data": "general"},
			{"text": playButtonText, "callback_data": "play"},
			{"text": queueButtonText, "callback_data": "queue"},
		},
		{
			{"text": audioButtonText, "callback_data": "audio"},
			{"text": voiceButtonText, "callback_data": "voice"},
		},
		{{"text": "• ᴏᴡɴᴇʀ •", "callback_data": "owner"}},
		{{"text": backButtonText, "callback_data": "start"}},
	}}
}

// categoryMarkupJSON is the Bot API form of categoryMarkup.
func (b *Bot) categoryMarkupJSON() map[string]any {
	return map[string]any{"inline_keyboard": [][]map[string]any{
		{
			{"text": backButtonText, "callback_data": "help"},
			{"text": closeButtonText, "callback_data": "close"},
		},
	}}
}

// sendStyled sends HTML text with inline buttons over MTProto, falling back to
// the HTTP Bot API when the peer's access hash is unusable.
func (b *Bot) sendStyled(ctx context.Context, peer tg.InputPeerClass, replyTo int, text string, markup tg.ReplyMarkupClass, markupJSON map[string]any) error {
	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api == nil || peer == nil {
		return errors.New("no api or peer")
	}
	resolver := func(int64) (tg.InputUserClass, error) {
		return nil, errors.New("no user resolver")
	}
	rb := message.NewSender(api).To(peer)
	builder := &rb.Builder
	if replyTo != 0 {
		builder = builder.Reply(replyTo)
	}
	if markup != nil {
		builder = builder.Markup(markup)
	}
	_, err := builder.StyledText(ctx, html.String(resolver, text))
	if err == nil {
		return nil
	}
	b.log.Debug("styled send failed, retrying via Bot API", "err", err)
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		return b.apiSender.sendText(ctx, chatID, text, replyTo, "HTML", markupJSON)
	}
	return err
}

// editCard rewrites the card the button belongs to instead of sending a new
// message, so tapping through categories keeps one message on screen.
func (b *Bot) editCard(ctx context.Context, peer tg.InputPeerClass, msgID int, text string, markup tg.ReplyMarkupClass, markupJSON map[string]any) error {
	if peer == nil || msgID == 0 {
		return errors.New("no message to edit")
	}
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if err := b.apiSender.editText(ctx, chatID, msgID, text, "HTML", markupJSON); err == nil {
			return nil
		} else {
			b.log.Debug("could not edit card text", "err", err)
		}
		// The /start card is a video, so its card has a caption instead of text.
		if err := b.apiSender.editCaption(ctx, chatID, msgID, text, "HTML", markupJSON); err == nil {
			return nil
		}
	}
	if api := b.commandAPI(); api != nil {
		resolver := func(int64) (tg.InputUserClass, error) {
			return nil, errors.New("no user resolver")
		}
		rb := message.NewSender(api).To(peer)
		builder := &rb.Builder
		if markup != nil {
			builder = builder.Markup(markup)
		}
		// Styled edit keeps the quote block instead of showing raw HTML.
		if _, err := builder.Edit(msgID).StyledText(ctx, html.String(resolver, text)); err == nil {
			return nil
		} else {
			b.log.Debug("mtproto styled edit failed", "err", err)
		}
	}
	// Last resort: a fresh message, so the user still gets the buttons.
	return b.sendStyled(ctx, peer, 0, text, markup, markupJSON)
}

// deleteBotMessage removes one of the bot's own messages.
func (b *Bot) deleteBotMessage(ctx context.Context, peer tg.InputPeerClass, msgID int) {
	if msgID == 0 {
		return
	}
	if api := b.commandAPI(); api != nil {
		if _, err := api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
			Revoke: true,
			ID:     []int{msgID},
		}); err == nil {
			return
		} else {
			b.log.Debug("mtproto delete failed", "err", err)
		}
	}
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if err := b.apiSender.deleteMessage(ctx, chatID, msgID); err != nil {
			b.log.Warn("could not delete help message", "err", err)
		}
	}
}

// onCallbackQuery answers the inline buttons of the help and start cards.
func (b *Bot) onCallbackQuery(ctx context.Context, e tg.Entities, q *tg.UpdateBotCallbackQuery) error {
	api := b.commandAPI()
	if api == nil {
		return nil
	}
	data := string(q.Data)
	answer := func(text string) {
		if _, err := api.MessagesSetBotCallbackAnswer(ctx, &tg.MessagesSetBotCallbackAnswerRequest{
			QueryID: q.QueryID,
			Message: text,
		}); err != nil {
			b.log.Debug("could not answer callback", "err", err)
		}
	}

	peer := b.callbackPeer(q)
	if strings.HasPrefix(data, "mood:") {
		b.handleMoodCallback(ctx, e, q, peer, data, answer)
		return nil
	}
	switch data {
	case "help":
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Already sent 👇")
			return nil
		}
		if peer == nil {
			answer("Could not open here")
			return nil
		}
		answer("Menu")
		if err := b.editCard(ctx, peer, q.MsgID, b.helpText(), b.helpMarkup(), b.helpMarkupJSON()); err != nil {
			b.log.Warn("could not open help", "err", err)
		}
	case "start", "home":
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Already open 👇")
			return nil
		}
		if peer == nil {
			answer("Could not open here")
			return nil
		}
		name := ""
		if e.Users != nil {
			if u, ok := e.Users[q.UserID]; ok {
				name = strings.TrimSpace(u.FirstName + " " + u.LastName)
				if name == "" {
					name = u.Username
				}
			}
		}
		answer("Start")
		if err := b.editCard(ctx, peer, q.MsgID, b.startCardText(name), b.startMarkup(), b.startMarkupJSON()); err != nil {
			b.log.Warn("could not open start", "err", err)
		}
	case "general", "play", "queue", "admin", "audio", "voice", "auth", "lang":
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Already open 👇")
			return nil
		}
		text, ok := b.helpSection(data)
		if !ok {
			answer("Unknown action")
			return nil
		}
		if peer == nil {
			answer("Could not open here")
			return nil
		}
		answer("Opened")
		if err := b.editCard(ctx, peer, q.MsgID, text, b.categoryMarkup(), b.categoryMarkupJSON()); err != nil {
			b.log.Warn("could not open command card", "category", data, "err", err)
		}
	case "close":
		answer("Closed")
		b.deleteBotMessage(ctx, peer, q.MsgID)
	case "owner":
		if !b.isOwnerID(q.UserID) {
			answer("Owner and sudo users only")
			return nil
		}
		if peer == nil {
			answer("Could not open here")
			return nil
		}
		answer("Owner commands")
		if err := b.editCard(ctx, peer, q.MsgID, b.ownerHelpText(), b.categoryMarkup(), b.categoryMarkupJSON()); err != nil {
			b.log.Warn("could not open owner menu", "user", q.UserID, "err", err)
		}
	case "np:toggle", "np:queue", "np:skip":
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Please wait a moment")
			return nil
		}
		if peer == nil {
			answer("Could not find this chat")
			return nil
		}
		chatID := chatIDOf(q.Peer)
		player := b.manager.Get(chatID)
		if player == nil {
			answer("Nothing is playing")
			return nil
		}
		if data == "np:queue" {
			queue := player.QueueSnapshot()
			if len(queue) == 0 {
				answer("Queue is empty")
			} else {
				answer(fmt.Sprintf("Up next: %s", truncateText(oneLine(queue[0].Title), 120)))
			}
			return nil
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
			msg:      &tg.Message{PeerID: q.Peer},
			peer:     peer,
			userID:   q.UserID,
			userName: name,
			chatID:   chatID,
		}
		if !b.isAdmin(c) {
			answer("Only chat admins can control playback")
			return nil
		}
		switch data {
		case "np:toggle":
			if _, ok := player.Current(); !ok {
				answer("Nothing is playing")
			} else if player.TogglePause() {
				answer("Paused")
			} else {
				answer("Resumed")
			}
		case "np:skip":
			if _, err := player.Skip(1); err != nil {
				answer("Could not skip: " + err.Error())
			} else {
				answer("Skipped")
			}
		}
	default:
		answer("Unknown action")
	}
	return nil
}

// callbackPeer resolves the chat where the button was pressed, using the cached
// channel access hash so the reply can actually be delivered.
func (b *Bot) callbackPeer(q *tg.UpdateBotCallbackQuery) tg.InputPeerClass {
	switch p := q.Peer.(type) {
	case *tg.PeerChannel:
		if channel := b.cachedChannel(p.ChannelID); channel != nil {
			return &tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}
		}
		return &tg.InputPeerChannel{ChannelID: p.ChannelID}
	case *tg.PeerChat:
		return &tg.InputPeerChat{ChatID: p.ChatID}
	case *tg.PeerUser:
		if self := b.assistantSelf(); self != nil && self.ID == p.UserID {
			return &tg.InputPeerSelf{}
		}
		return &tg.InputPeerUser{UserID: p.UserID}
	}
	return nil
}
