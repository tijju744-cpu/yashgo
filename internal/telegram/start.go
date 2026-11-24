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
	stdhtml "html"
	"math/rand"
	"strconv"
	"strings"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/tg"
)

// startTemplate is the /start card. {user} and {image} are replaced at send time.
const startTemplate = `
<h2><b>Hey {user} 🪶</b></h2>

<table bordered compact>
<tr><td align="center"><b>This is {bot}. A music player bot with some awesome and useful features. Click on the help button for more info.</b></td></tr>
</table>

{image}

<table bordered compact>
<tr><td align="center"><b><i>𝐔𝐬𝐞 𝐭𝐡𝐞 𝐛𝐮𝐭𝐭𝐨𝐧𝐬 𝐛𝐞𝐥𝐨𝐰 𝐭𝐨 𝐠𝐨 𝐢𝐧𝐬𝐢𝐝𝐞 𝐨𝐫 𝐛𝐚𝐜𝐤.</i></b></td></tr>
</table>`

const startFallbackTemplate = `★ ʜєʏ {user}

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

// cmdStart sends the rich welcome card with inline buttons.
func (b *Bot) cmdStart(c *cmdCtx) {
	api := b.commandAPI()
	if api == nil {
		return
	}
	fallbackText := b.startFallbackCardText(c.userName)

	if b.apiSender != nil {
		if chatID := chatIDOfInputPeer(c.peer); chatID != 0 {
			images := b.nextStartImages()
			for _, image := range images {
				if err := b.apiSender.sendRichMessage(c.ctx, chatID, b.startRichMessage(c.userName, image), b.startMarkupJSON()); err == nil {
					b.rememberStartImage(image)
					return
				} else {
					b.log.Warn("could not send rich start card with image, trying another image", "image", image, "err", err)
				}
			}
			for _, image := range images {
				if err := b.apiSender.sendPhotoURL(c.ctx, chatID, image, fallbackText, "HTML", b.startMarkupJSON()); err == nil {
					b.rememberStartImage(image)
					return
				} else {
					b.log.Warn("could not send start photo, trying another image", "image", image, "err", err)
				}
			}
			if len(images) == 0 {
				if err := b.apiSender.sendRichMessage(c.ctx, chatID, b.startRichMessage(c.userName, ""), b.startMarkupJSON()); err == nil {
					return
				} else {
					b.log.Warn("could not send rich start card", "err", err)
				}
			}
		}
	}

	resolver := func(int64) (tg.InputUserClass, error) {
		return nil, errors.New("no user resolver")
	}
	sender := message.NewSender(api)
	_, err := sender.To(c.peer).Markup(b.startMarkup()).StyledText(c.ctx, html.String(resolver, fallbackText))
	if err == nil {
		return
	}
	b.log.Warn("could not send start card over MTProto, retrying via Bot API", "err", err)
	chatID := chatIDOfInputPeer(c.peer)
	if chatID == 0 || b.apiSender == nil {
		return
	}
	if apiErr := b.apiSender.sendText(c.ctx, chatID, fallbackText, 0, "HTML", b.startMarkupJSON()); apiErr != nil {
		b.log.Warn("could not send start card", "err", apiErr)
	}
}

func (b *Bot) nextStartImages() []string {
	b.startImageMu.Lock()
	defer b.startImageMu.Unlock()
	return startImageCandidates(b.cfg.StartImages, b.lastStartImage)
}

func (b *Bot) rememberStartImage(image string) {
	b.startImageMu.Lock()
	b.lastStartImage = image
	b.startImageMu.Unlock()
}

func (b *Bot) lastStartImageURL() string {
	b.startImageMu.Lock()
	defer b.startImageMu.Unlock()
	return b.lastStartImage
}

func startImageCandidates(images []string, previous string) []string {
	seen := make(map[string]struct{}, len(images))
	candidates := make([]string, 0, len(images))
	for _, image := range images {
		image = strings.TrimSpace(image)
		if image == "" {
			continue
		}
		if _, ok := seen[image]; ok {
			continue
		}
		seen[image] = struct{}{}
		candidates = append(candidates, image)
	}
	rand.Shuffle(len(candidates), func(i, j int) {
		candidates[i], candidates[j] = candidates[j], candidates[i]
	})
	if len(candidates) > 1 && candidates[0] == previous {
		candidates[0], candidates[1] = candidates[1], candidates[0]
	}
	return candidates
}

func randomStartImage(images []string, previous string) string {
	candidates := startImageCandidates(images, previous)
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
}

// startMarkupJSON is the Bot API representation of startMarkup.
func (b *Bot) startCardTextWithImage(name, image string) string {
	imageHTML := ""
	if strings.TrimSpace(image) != "" {
		imageHTML = `<img src="tg://photo?id=startphoto"/>`
	}
	return strings.NewReplacer(
		"{user}", `<i><b>`+stdhtml.EscapeString(displayName(name))+`</b></i>`,
		"{bot}", stdhtml.EscapeString(b.botDisplayName()),
		"{image}", imageHTML,
	).Replace(startTemplate)
}

func (b *Bot) startRichMessage(name, photoSource string) map[string]any {
	richMessage := map[string]any{
		"html": b.startCardTextWithImage(name, photoSource),
	}
	if photoSource = strings.TrimSpace(photoSource); photoSource != "" {
		richMessage["media"] = []map[string]any{
			{
				"id": "startphoto",
				"media": map[string]any{
					"type":  "photo",
					"media": photoSource,
				},
			},
		}
	}
	return richMessage
}

func (b *Bot) startFallbackCardText(name string) string {
	return strings.NewReplacer(
		"{user}", stdhtml.EscapeString(displayName(name)),
		"{bot}", stdhtml.EscapeString(b.botDisplayName()),
	).Replace(startFallbackTemplate)
}

func (b *Bot) editStartCard(ctx context.Context, peer tg.InputPeerClass, msgID int, name string) error {
	if peer == nil || msgID == 0 {
		return errors.New("no message to edit")
	}
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if err := b.apiSender.editRichMessage(ctx, chatID, msgID, b.startRichMessage(name, b.lastStartImageURL()), b.startMarkupJSON()); err == nil {
			return nil
		} else {
			b.log.Debug("could not edit rich start card", "err", err)
		}
	}
	return b.editCard(ctx, peer, msgID, b.startFallbackCardText(name), b.startMarkup(), b.startMarkupJSON())
}

func (b *Bot) startMarkupJSON() map[string]any {
	addURL, owner, support := b.startLinks()
	return map[string]any{
		"inline_keyboard": [][]map[string]any{
			{{"text": addGroupButtonText, "url": addURL}},
			{
				{"text": ownerButtonText, "url": owner},
				{"text": supportButtonText, "url": support},
			},
			{{"text": helpButtonText, "callback_data": "help"}},
		},
	}
}

func (b *Bot) botDisplayName() string {
	if self := b.commandSelf(); self != nil {
		if self.FirstName != "" {
			name := strings.TrimSpace(self.FirstName)
			if self.LastName != "" {
				name = strings.TrimSpace(name + " " + strings.TrimSpace(self.LastName))
			}
			return name
		}
		if self.Username != "" {
			return "@" + self.Username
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
	username := ""
	if self := b.commandSelf(); self != nil {
		username = strings.TrimPrefix(strings.TrimSpace(self.Username), "@")
	}
	if username == "" {
		username = strings.TrimPrefix(strings.TrimSpace(b.botDisplayName()), "@")
	}
	addURL = "https://t.me/" + username + "?startgroup=true"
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
			{Text: addGroupButtonText, Type: &tg.InlineButtonTypeURL{URL: addURL}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: ownerButtonText, Type: &tg.InlineButtonTypeURL{URL: owner}},
			{Text: supportButtonText, Type: &tg.InlineButtonTypeURL{URL: support}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: helpButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("help")}},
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
	addGroupButtonText  = "➕ 𝐀𝐃𝐃 𝐌𝐄 𝐓𝐎 𝐘𝐎𝐔𝐑 𝐆𝐑𝐎𝐔𝐏"
	ownerButtonText     = "👑 𝐎𝐖𝐍𝐄𝐑"
	supportButtonText   = "🆘 𝐒𝐔𝐏𝐏𝐎𝐑𝐓"
	helpButtonText      = "❔ 𝐇𝐄𝐋𝐏 & 𝐂𝐎𝐌𝐌𝐀𝐍𝐃𝐒"
	adminButtonText     = "🛠 𝐀𝐃𝐌𝐈𝐍"
	authButtonText      = "🔐 𝐀𝐔𝐓𝐇"
	langButtonText      = "🌐 𝐋𝐀𝐍𝐆"
	audioButtonText     = "🎧 𝐀𝐔𝐃𝐈𝐎"
	voiceButtonText     = "🎙 𝐕𝐎𝐈𝐂𝐄"
	generalButtonText   = "ℹ️ 𝐆𝐄𝐍𝐄𝐑𝐀𝐋"
	playButtonText      = "♬ 𝐏𝐋𝐀𝐘"
	queueButtonText     = "📜 𝐐𝐔𝐄𝐔𝐄"
	queuePlayButtonText = "▶️ 𝐏𝐋𝐀𝐘 𝐍𝐎𝐖"
	backButtonText      = "◀️ 𝐁𝐀𝐂𝐊"
	closeButtonText     = "✖️ 𝐂𝐋𝐎𝐒𝐄"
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
			{Text: ownerButtonText, Type: &tg.InlineButtonTypeCallback{Data: []byte("owner")}},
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
		{{"text": ownerButtonText, "callback_data": "owner"}},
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
		// The /start card is a photo, so its text is stored in the caption.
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
	if data == autoplayToggleCallback {
		b.handleAutoplayCallback(ctx, q, peer, answer)
		return nil
	}
	if strings.HasPrefix(data, "mood:") {
		b.handleMoodCallback(ctx, e, q, peer, data, answer)
		return nil
	}
	if strings.HasPrefix(data, "queue:close:") {
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Please wait a moment")
			return nil
		}
		if peer == nil {
			answer("Could not find this chat")
			return nil
		}
		position, err := strconv.Atoi(strings.TrimPrefix(data, "queue:close:"))
		if err != nil {
			answer("Could not remove this track")
			return nil
		}
		chatID := chatIDOf(q.Peer)
		player := b.manager.Get(chatID)
		if player == nil || player.Closed() {
			answer("Nothing is queued")
			return nil
		}
		c := &cmdCtx{
			ctx: ctx, peer: peer, userID: q.UserID, chatID: chatID,
			msg: &tg.Message{PeerID: q.Peer},
		}
		if !b.isAdmin(c) {
			answer("Only chat admins can remove queued tracks")
			return nil
		}
		state, hasQueueCard := b.queuedCard(chatID, q.MsgID)
		removed := 0
		if hasQueueCard {
			urls := make([]string, 0, len(state.tracks))
			for _, track := range state.tracks {
				urls = append(urls, track.URL)
			}
			removed = player.RemoveQueuedURLs(urls)
		} else if _, err := player.RemoveAt(position); err == nil {
			removed = 1
		}
		b.forgetQueueCard(chatID, q.MsgID)
		b.deleteBotMessage(ctx, peer, q.MsgID)
		if removed == 0 {
			answer("That track is no longer queued")
			return nil
		}
		answer("Removed from queue")
		return nil
	}
	if strings.HasPrefix(data, "queue:play:") {
		if !b.spam.allowCallback(q.UserID, data) {
			answer("Please wait a moment")
			return nil
		}
		if peer == nil {
			answer("Could not find this chat")
			return nil
		}
		position, err := strconv.Atoi(strings.TrimPrefix(data, "queue:play:"))
		if err != nil {
			answer("Could not start this track")
			return nil
		}
		chatID := chatIDOf(q.Peer)
		player := b.manager.Get(chatID)
		if player == nil || player.Closed() {
			answer("Nothing is queued")
			return nil
		}
		state, hasQueueCard := b.queuedCard(chatID, q.MsgID)
		if hasQueueCard && len(state.tracks) > 0 {
			if current, ok := player.Current(); ok && current.URL == state.tracks[0].URL {
				answer("This track is already playing")
				return nil
			}
			queuePosition, ok := player.QueuePositionByURL(state.tracks[0].URL)
			if !ok {
				answer("This track is no longer queued")
				return nil
			}
			position = queuePosition
		}
		c := &cmdCtx{
			ctx: ctx, peer: peer, userID: q.UserID, chatID: chatID,
			msg: &tg.Message{PeerID: q.Peer},
		}
		isAdmin, err := b.isGroupAdmin(c)
		if err != nil {
			b.log.Warn("could not verify group admin for queued play", "chat", chatID, "user", q.UserID, "err", err)
			answer("Could not verify group admin status")
			return nil
		}
		if !isAdmin {
			answer("Only group admins can play queued tracks")
			return nil
		}
		if _, ok := player.Current(); ok {
			if err := player.Move(position, 0); err != nil {
				answer("Could not move this track")
				return nil
			}
			if _, err := player.Skip(1); err != nil {
				answer("Could not play this track")
			} else {
				answer("Playing now")
				if !hasQueueCard {
					b.deleteBotMessage(ctx, peer, q.MsgID)
				}
			}
		} else if player.QueueLength() > 0 {
			if position > 0 {
				if err := player.Move(position, 0); err != nil {
					answer("Could not move this track")
					return nil
				}
			}
			player.Wake()
			answer("Playback started")
			if !hasQueueCard {
				b.deleteBotMessage(ctx, peer, q.MsgID)
			}
		} else {
			answer("Queue is empty")
		}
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
		if err := b.editStartCard(ctx, peer, q.MsgID, name); err != nil {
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
	case "queue:play":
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
		if player == nil || player.Closed() {
			answer("Nothing is queued")
			return nil
		}
		c := &cmdCtx{
			ctx: ctx, peer: peer, userID: q.UserID, chatID: chatID,
			msg: &tg.Message{PeerID: q.Peer},
		}
		isAdmin, err := b.isGroupAdmin(c)
		if err != nil {
			b.log.Warn("could not verify group admin for queued play", "chat", chatID, "user", q.UserID, "err", err)
			answer("Could not verify group admin status")
			return nil
		}
		if !isAdmin {
			answer("Only group admins can play queued tracks")
			return nil
		}
		if _, ok := player.Current(); ok {
			if _, err := player.Skip(1); err != nil {
				answer("Could not play queue now")
			} else {
				answer("Playing next track")
			}
		} else if player.QueueLength() > 0 {
			player.Wake()
			answer("Playback started")
		} else {
			answer("Queue is empty")
		}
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
		isAdmin, err := b.isGroupAdmin(c)
		if err != nil {
			b.log.Warn("could not verify group admin for playback control", "chat", chatID, "user", q.UserID, "err", err)
			answer("Could not verify group admin status")
			return nil
		}
		if !isAdmin {
			answer("Only group admins can control playback")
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
