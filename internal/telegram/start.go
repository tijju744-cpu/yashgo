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
<tr><td align="center"><b>I bring music to your Telegram voice and video chats from YouTube, Spotify, SoundCloud, Apple Music and more — with seamless playback, queue management, autoplay, loop, shuffle, seek and speed controls. ♫</b></td></tr>
</table>

{image}

<p><b>✦ To access all my features, tap the buttons below!</b></p>`

const startFallbackTemplate = `★ Hey {user}

I bring music to your Telegram voice and video chats from YouTube, Spotify, SoundCloud, Apple Music and more — with seamless playback, queue management, autoplay, loop, shuffle, seek and speed controls. ♫

✦ To access all my features, tap the buttons below!`

// cmdStart sends the rich welcome card with inline buttons.
func (b *Bot) cmdStart(c *cmdCtx) {
	api := b.commandAPI()
	if api == nil {
		return
	}
	fallbackText := b.startFallbackCardText(c.userName)
	markup, markupJSON := b.startMarkup(), b.startMarkupJSON()
	groupChat := isGroupPeer(c.peer)
	if groupChat {
		markup, markupJSON = b.groupHelpMarkup()
	}

	if b.apiSender != nil {
		if chatID := chatIDOfInputPeer(c.peer); chatID != 0 {
			var images []string
			if !groupChat {
				images = b.nextStartImages()
			}
			for _, image := range images {
				if err := b.apiSender.sendRichMessage(c.ctx, chatID, b.startRichMessage(c.userName, image), markupJSON); err == nil {
					b.rememberStartImage(image)
					return
				} else {
					b.log.Warn("could not send rich start card with image, trying another image", "image", image, "err", err)
				}
			}
			for _, image := range images {
				if err := b.apiSender.sendPhotoURL(c.ctx, chatID, image, fallbackText, "HTML", markupJSON); err == nil {
					b.rememberStartImage(image)
					return
				} else {
					b.log.Warn("could not send start photo, trying another image", "image", image, "err", err)
				}
			}
			if len(images) == 0 {
				if err := b.apiSender.sendRichMessage(c.ctx, chatID, b.startRichMessage(c.userName, ""), markupJSON); err == nil {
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
	_, err := sender.To(c.peer).Markup(markup).StyledText(c.ctx, html.String(resolver, styledHTMLText(fallbackText)))
	if err == nil {
		return
	}
	b.log.Warn("could not send start card over MTProto, retrying via Bot API", "err", err)
	chatID := chatIDOfInputPeer(c.peer)
	if chatID == 0 || b.apiSender == nil {
		return
	}
	if apiErr := b.apiSender.sendText(c.ctx, chatID, fallbackText, 0, "HTML", markupJSON); apiErr != nil {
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

func (b *Bot) groupHelpMarkup() (tg.ReplyMarkupClass, map[string]any) {
	url := b.helpDeepLink()
	button := tg.KeyboardInlineButton{Text: styledBotText(helpButtonText)}
	buttonJSON := map[string]any{"text": helpButtonText}
	if url != "" {
		button.Type = &tg.InlineButtonTypeURL{URL: url}
		buttonJSON["url"] = url
	} else {
		button.Type = &tg.InlineButtonTypeCallback{Data: []byte("help")}
		buttonJSON["callback_data"] = "help"
	}
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{
		Buttons: []tg.KeyboardInlineButton{button},
	}}}, map[string]any{"inline_keyboard": [][]map[string]any{{buttonJSON}}}
}

func (b *Bot) helpDeepLink() string {
	if self := b.commandSelf(); self != nil {
		if username := strings.TrimPrefix(strings.TrimSpace(self.Username), "@"); username != "" {
			return "https://t.me/" + username + "?start=help"
		}
	}
	b.log.Warn("cannot create private help link because the bot username is unavailable")
	return ""
}

func isGroupPeer(peer tg.InputPeerClass) bool {
	switch peer.(type) {
	case *tg.InputPeerChannel, *tg.InputPeerChat:
		return true
	default:
		return false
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
			{Text: styledBotText(addGroupButtonText), Type: &tg.InlineButtonTypeURL{URL: addURL}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(ownerButtonText), Type: &tg.InlineButtonTypeURL{URL: owner}},
			{Text: styledBotText(supportButtonText), Type: &tg.InlineButtonTypeURL{URL: support}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(helpButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("help")}},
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
			{Text: styledBotText(adminButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("admin")}},
			{Text: styledBotText(authButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("auth")}},
			{Text: styledBotText(langButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("lang")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(generalButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("general")}},
			{Text: styledBotText(playButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("play")}},
			{Text: styledBotText(queueButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("queue")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(audioButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("audio")}},
			{Text: styledBotText(voiceButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("voice")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(ownerButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("owner")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(backButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("start")}},
		}},
	}}
}

// categoryMarkup sits under every command card: BACK to the menu, CLOSE to delete.
func (b *Bot) categoryMarkup() tg.ReplyMarkupClass {
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(backButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("help")}},
			{Text: styledBotText(closeButtonText), Type: &tg.InlineButtonTypeCallback{Data: []byte("close")}},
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
	return b.sendHTML(ctx, peer, replyTo, styledHTMLText(text), markup, markupJSON)
}

func (b *Bot) sendHTML(ctx context.Context, peer tg.InputPeerClass, replyTo int, text string, markup tg.ReplyMarkupClass, markupJSON map[string]any) error {
	text = styledHTMLText(text)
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
		var replyMarkup any
		if markupJSON != nil {
			replyMarkup = markupJSON
		}
		return b.apiSender.sendText(ctx, chatID, text, replyTo, "HTML", replyMarkup)
	}
	return err
}

// editCard rewrites the card the button belongs to instead of sending a new
// message, so tapping through categories keeps one message on screen.
func (b *Bot) editCard(ctx context.Context, peer tg.InputPeerClass, msgID int, text string, markup tg.ReplyMarkupClass, markupJSON map[string]any) error {
	if peer == nil || msgID == 0 {
		return errors.New("no message to edit")
	}
	text = styledHTMLText(text)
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

func (b *Bot) editReplyMarkup(ctx context.Context, peer tg.InputPeerClass, msgID int, markup tg.ReplyMarkupClass, markupJSON map[string]any) error {
	if peer == nil || msgID == 0 {
		return errors.New("no message to edit")
	}
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if err := b.apiSender.editReplyMarkup(ctx, chatID, msgID, markupJSON); err == nil {
			return nil
		} else {
			b.log.Debug("Bot API reply markup edit failed", "err", err)
		}
	}
	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api == nil {
		return errors.New("no Telegram client is available to edit reply markup")
	}
	req := &tg.MessagesEditMessageRequest{Peer: peer, ID: msgID}
	req.SetReplyMarkup(markup)
	if _, err := api.MessagesEditMessage(ctx, req); err != nil {
		return err
	}
	return nil
}

// deleteBotMessage removes one of the bot's own messages.
func (b *Bot) deleteBotMessage(ctx context.Context, peer tg.InputPeerClass, msgID int) error {
	fail := func(err error) error {
		b.log.Warn("could not delete Telegram message", "chat", chatIDOfInputPeer(peer), "message_id", msgID, "err", err)
		return err
	}
	if peer == nil || msgID <= 0 {
		return fail(errors.New("invalid peer or message id"))
	}

	var botAPIErr error
	if chatID := chatIDOfInputPeer(peer); chatID != 0 && b.apiSender != nil {
		if err := b.apiSender.deleteMessage(ctx, chatID, msgID); err == nil {
			return nil
		} else {
			botAPIErr = fmt.Errorf("Bot API delete failed: %w", err)
		}
	}

	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api == nil {
		if botAPIErr != nil {
			return fail(botAPIErr)
		}
		return fail(errors.New("no Telegram client is available to delete the message"))
	}

	var err error
	switch p := peer.(type) {
	case *tg.InputPeerChannel:
		channelID, accessHash := p.ChannelID, p.AccessHash
		if channel := b.cachedChannel(internalChatIDOfInputPeer(peer)); channel != nil && channel.AccessHash != 0 {
			accessHash = channel.AccessHash
		}
		_, err = api.ChannelsDeleteMessages(ctx, &tg.ChannelsDeleteMessagesRequest{
			Channel: &tg.InputChannel{ChannelID: channelID, AccessHash: accessHash},
			ID:      []int{msgID},
		})
	case *tg.InputPeerChat, *tg.InputPeerUser, *tg.InputPeerSelf:
		_, err = api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{
			Revoke: true,
			ID:     []int{msgID},
		})
	default:
		err = fmt.Errorf("unsupported peer type %T", peer)
	}
	if err != nil {
		if botAPIErr != nil {
			return fail(fmt.Errorf("%v; MTProto delete failed: %w", botAPIErr, err))
		}
		return fail(fmt.Errorf("MTProto delete failed: %w", err))
	}
	return nil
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
			Message: styledBotText(text),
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
	if data == "np:autoplay" {
		b.handleNowPlayingAutoplayCallback(ctx, q, peer, answer)
		return nil
	}
	if data == "np:close" {
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
			answer("Please wait a moment")
			return nil
		}
		if peer == nil {
			answer("Could not find this chat")
			return nil
		}
		if err := b.deleteBotMessage(ctx, peer, q.MsgID); err != nil {
			answer("Could not close the card")
			return nil
		}
		answer("Closed")
		return nil
	}
	if strings.HasPrefix(data, "queue:close:") {
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
			answer("Please wait a moment")
			return nil
		}
		if peer == nil {
			answer("Could not find this chat")
			return nil
		}
		if err := b.deleteBotMessage(ctx, peer, q.MsgID); err != nil {
			answer("Could not close the card")
			return nil
		}
		b.forgetQueueCard(chatIDOf(q.Peer), q.MsgID)
		answer("Closed")
		return nil
	}
	if strings.HasPrefix(data, "queue:play:") {
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
			if hasQueueCard {
				b.forgetQueueCard(chatID, q.MsgID)
			}
			if _, err := player.Skip(1); err != nil {
				if hasQueueCard {
					b.rememberQueueCard(chatID, q.MsgID, state.tracks)
				}
				answer("Could not play this track")
			} else {
				answer("Playing now")
				b.deleteBotMessage(ctx, peer, q.MsgID)
			}
		} else if player.QueueLength() > 0 {
			if position > 0 {
				if err := player.Move(position, 0); err != nil {
					answer("Could not move this track")
					return nil
				}
			}
			if hasQueueCard {
				b.forgetQueueCard(chatID, q.MsgID)
			}
			b.deleteBotMessage(ctx, peer, q.MsgID)
			player.Wake()
			answer("Playback started")
		} else {
			answer("Queue is empty")
		}
		return nil
	}
	switch data {
	case "help":
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
		if err := b.deleteBotMessage(ctx, peer, q.MsgID); err != nil {
			answer("Could not close the card")
			return nil
		}
		answer("Closed")
	case "queue:play":
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
	case "np:toggle", "np:queue", "np:skip", "np:stop":
		if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, data) {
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
		case "np:stop":
			cleared, err := player.Stop()
			if err != nil {
				answer("Could not stop playback: " + err.Error())
				return nil
			}
			b.stopVideoPresentation(chatID)
			b.manager.Leave(chatID, "now-playing stop")
			b.audit(chatID, "⏹ now-playing — playback stopped, assistant left the voice chat")
			answer(fmt.Sprintf("Stopped — %d queued tracks cleared", cleared))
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
