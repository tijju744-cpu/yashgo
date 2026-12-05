// Yash Go Music Bot
// File: internal/telegram/handlers_autoplay.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/rich"
	"github.com/gotd/td/tg"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
)

const autoplayToggleCallback = "autoplay_toggle"

// Prefer rich messages; fall back to Bot API HTML to retain coloured buttons.
const autoplayUseRich = true

func (b *Bot) cmdAutoplay(c *cmdCtx, args string) {
	if !b.requireGroupAdmin(c) {
		return
	}
	if strings.TrimSpace(args) != "" {
		b.say(c, "❓ Use "+b.cfg.Prefix+"autoplay while a song is playing, then toggle autoplay with the button.")
		return
	}
	player := b.manager.Get(c.chatID)
	if player == nil || player.Closed() {
		b.say(c, "Bot is not streaming in the voice chat.")
		return
	}
	if _, playing := player.Current(); !playing {
		b.say(c, "Bot is not streaming in the voice chat.")
		return
	}
	enabled := b.store.Get(c.chatID).AutoPlay
	if autoplayUseRich {
		api := b.commandAPI()
		if api == nil {
			api = b.assistantAPIClient()
		}
		if api != nil {
			if err := sendAutoplayRich(c.ctx, message.NewSender(api), c.peer, enabled); err == nil {
				return
			} else {
				b.log.Warn("could not send rich autoplay control, using fallback", "chat", c.chatID, "err", err)
			}
		}
	}
	if b.apiSender != nil {
		chatID := chatIDOfInputPeer(c.peer)
		_, err := b.apiSender.sendTextWithID(c.ctx, chatID, autoplayControlText(), c.replyTo, "HTML", autoplayMarkupJSON(enabled))
		if err == nil {
			return
		}
		b.log.Warn("could not send coloured autoplay control, using fallback", "chat", c.chatID, "err", err)
	}
	if err := b.sendStyled(c.ctx, c.peer, c.replyTo, autoplayControlText(),
		autoplayMarkup(enabled), autoplayMarkupJSON(enabled)); err != nil {
		b.log.Warn("could not send autoplay control", "chat", c.chatID, "err", err)
		b.say(c, "❌ Could not open autoplay controls.")
	}
}

func (b *Bot) handleAutoplayCallback(
	ctx context.Context,
	q *tg.UpdateBotCallbackQuery,
	peer tg.InputPeerClass,
	answer func(string),
) {
	if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, autoplayToggleCallback) {
		answer("Please wait a moment")
		return
	}
	if peer == nil {
		answer("Could not find this chat")
		return
	}

	chatID := chatIDOf(q.Peer)
	command := &cmdCtx{
		ctx:    ctx,
		msg:    &tg.Message{PeerID: q.Peer},
		peer:   peer,
		userID: q.UserID,
		chatID: chatID,
	}
	isAdmin, err := b.isGroupAdmin(command)
	if err != nil {
		b.log.Warn("could not verify group admin for autoplay", "chat", chatID, "user", q.UserID, "err", err)
		answer("Could not verify group admin status")
		return
	}
	if !isAdmin {
		answer("Only group admins can change autoplay")
		return
	}

	player := b.manager.Get(chatID)
	if player == nil || player.Closed() {
		answer("Bot is not streaming in the voice chat.")
		return
	}
	if _, playing := player.Current(); !playing {
		answer("Bot is not streaming in the voice chat.")
		return
	}

	callID := int64(0)
	if call := player.Chat().Call; call != nil {
		callID = call.ID
	}
	enabled, err := b.toggleAutoplay(chatID, callID)
	if err != nil {
		b.log.Warn("could not toggle autoplay", "chat", chatID, "err", err)
		answer("Could not save autoplay setting")
		return
	}

	if err := b.editCard(ctx, peer, q.MsgID, autoplayControlText(),
		autoplayMarkup(enabled), autoplayMarkupJSON(enabled)); err != nil {
		b.log.Warn("could not update autoplay control", "chat", chatID, "err", err)
	}
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	answer(fmt.Sprintf("Autoplay has been %s.", state))
}

func (b *Bot) handleNowPlayingAutoplayCallback(
	ctx context.Context,
	q *tg.UpdateBotCallbackQuery,
	peer tg.InputPeerClass,
	answer func(string),
) {
	const callback = "np:autoplay"
	if !b.spam.allowCallback(chatIDOf(q.Peer), q.UserID, callback) {
		answer("Please wait a moment")
		return
	}
	if peer == nil {
		answer("Could not find this chat")
		return
	}
	chatID := chatIDOf(q.Peer)
	command := &cmdCtx{
		ctx:    ctx,
		msg:    &tg.Message{PeerID: q.Peer},
		peer:   peer,
		userID: q.UserID,
		chatID: chatID,
	}
	isAdmin, err := b.isGroupAdmin(command)
	if err != nil {
		b.log.Warn("could not verify group admin for now-playing autoplay", "chat", chatID, "user", q.UserID, "err", err)
		answer("Could not verify group admin status")
		return
	}
	if !isAdmin {
		answer("Only group admins can change autoplay")
		return
	}
	player := b.manager.Get(chatID)
	if player == nil || player.Closed() {
		answer("Bot is not streaming in the voice chat.")
		return
	}
	if _, playing := player.Current(); !playing {
		answer("Bot is not streaming in the voice chat.")
		return
	}
	callID := int64(0)
	if call := player.Chat().Call; call != nil {
		callID = call.ID
	}
	enabled, err := b.toggleAutoplay(chatID, callID)
	if err != nil {
		b.log.Warn("could not toggle autoplay from now-playing card", "chat", chatID, "err", err)
		answer("Could not save autoplay setting")
		return
	}
	if err := b.editReplyMarkup(ctx, peer, q.MsgID, nowPlayingMarkup(enabled), nowPlayingMarkupJSON(enabled)); err != nil {
		b.log.Warn("could not update now-playing autoplay button", "chat", chatID, "err", err)
		answer("Autoplay changed, but the button could not be updated")
		return
	}
	if enabled {
		answer("Autoplay enabled")
		return
	}
	answer("Autoplay disabled")
}

func (b *Bot) toggleAutoplay(chatID, callID int64) (bool, error) {
	enabled := false
	err := b.store.Update(chatID, func(chat *store.Chat) {
		enabled = !chat.AutoPlay
		chat.AutoPlay = enabled
		chat.AutoPlayPending = false
		if enabled && callID != 0 {
			chat.VoiceCallID = callID
		}
	})
	return enabled, err
}

func autoplayRichMessage() tg.InputRichMessageClass {
	return rich.New(
		rich.Paragraph(rich.Bold(rich.Plain(fancyText("Never Stop The Music")))),
		rich.Paragraph(rich.Plain(fancyText(autoplayDescription()))),
		rich.Divider(),
		rich.Paragraph(rich.Bold(rich.Plain("♫ "+fancyText("Smart Music Discovery")))),
		rich.Paragraph(rich.Plain(fancyText("Finds Similar Songs And Adds The Next Track Automatically, So You Can Keep Listening Without Managing The Queue."))),
	).Input()
}

func sendAutoplayRich(
	ctx context.Context,
	sender *message.Sender,
	peer tg.InputPeerClass,
	enabled bool,
) error {
	_, err := sender.To(peer).
		Markup(autoplayMarkup(enabled)).
		RichMessage(ctx, autoplayRichMessage())
	return err
}

func autoplayDescription() string {
	return "When The Queue Ends, Autoplay Finds A Similar Song And Continues Playing Music In Your Voice Chat."
}

// autoplayControlText is the HTML twin of the rich card.
func autoplayControlText() string {
	return "<b>" + fancyText("Never Stop The Music") + "</b>\n" +
		fancyText(autoplayDescription()) + "\n\n" +
		"♫ <b>" + fancyText("Smart Music Discovery") + "</b>\n" +
		fancyText("Finds Similar Songs And Adds The Next Track Automatically, So You Can Keep Listening Without Managing The Queue.")
}

func autoplayMarkupJSON(enabled bool) map[string]any {
	style := "danger"
	if enabled {
		style = "success"
	}
	return map[string]any{
		"inline_keyboard": [][]map[string]any{{
			{"text": autoplayButtonText(enabled), "callback_data": autoplayToggleCallback, "style": style},
		}},
	}
}

func autoplayMarkup(enabled bool) tg.ReplyMarkupClass {
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{
		Buttons: []tg.KeyboardInlineButton{{
			Text: autoplayButtonText(enabled),
			Type: &tg.InlineButtonTypeCallback{Data: []byte(autoplayToggleCallback)},
		}},
	}}}
}

func autoplayButtonText(enabled bool) string {
	if enabled {
		return styledBotText("♾ AUTO: ON ✅")
	}
	return styledBotText("♾ AUTO: OFF ❌")
}

func (b *Bot) streamRelatedTrack(p *music.Player, previous music.Track) bool {
	if !b.store.Get(p.ChatID()).AutoPlay {
		return false
	}

	query, language := relatedAutoplayQuery(previous)
	title := autoplayTitleKey(previous.Title)
	if title == "" {
		title = previous.Title
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var infos []ytdl.Info
	var err error
	if strings.Contains(strings.ToLower(previous.URL), "youtube") ||
		strings.Contains(strings.ToLower(previous.URL), "youtu.be") {
		infos, err = b.yt.Recommendations(ctx, previous.URL, 25)
	}
	if err != nil || len(infos) == 0 {
		infos, err = b.yt.Search(ctx, query, 25)
	}
	if err != nil {
		b.log.Warn("related autoplay search failed", "chat", p.ChatID(), "title", previous.Title, "err", err)
		return false
	}

	for pass := 0; pass < 2; pass++ {
		for _, info := range infos {
			if info.Live || info.Duration <= 0 {
				continue
			}
			if !matchesAutoplayLanguage(language, info) {
				b.log.Info("related autoplay skipped different-language result", "chat", p.ChatID(), "language", language, "title", info.Title, "uploader", info.Uploader)
				continue
			}
			if isAutoplayNoiseResult(info.Title) {
				b.log.Info("related autoplay skipped remix or compilation", "chat", p.ChatID(), "title", info.Title)
				continue
			}
			if isSameVideo(info.WebpageURL, previous.URL) ||
				b.recentlyPlayedTrack(p.ChatID(), info.WebpageURL, info.Title) {
				b.log.Info("related autoplay skipped repeated song", "chat", p.ChatID(), "title", info.Title)
				continue
			}
			artistKey := autoplayArtistKey(info.Artist, info.Uploader)
			recentArtist := b.recentlyPlayedArtist(p.ChatID(), artistKey)
			if (pass == 0 && recentArtist) || (pass == 1 && !recentArtist) {
				if recentArtist {
					b.log.Info("related autoplay skipped recent artist", "chat", p.ChatID(), "artist", artistKey, "title", info.Title)
				}
				continue
			}
			if !b.store.Get(p.ChatID()).AutoPlay {
				return false
			}

			track := music.Track{
				Title:         info.Title,
				URL:           info.WebpageURL,
				Duration:      info.Duration,
				Uploader:      info.Uploader,
				Artist:        info.Artist,
				Thumbnail:     info.Thumbnail,
				RequesterName: "related autoplay",
			}
			if recentArtist {
				b.log.Info("related autoplay using recent artist fallback", "chat", p.ChatID(), "artist", artistKey, "title", track.Title)
			}
			added, err := b.enqueueAutomaticIfIdle(p, []music.Track{track})
			if err != nil {
				b.log.Warn("could not enqueue related autoplay track", "chat", p.ChatID(), "err", err)
				return false
			}

			if added > 0 {
				b.log.Info("related autoplay queued", "chat", p.ChatID(), "title", track.Title)
				b.audit(p.ChatID(), "🔁 related autoplay: "+track.Title)
				return true
			}
			if p.QueueLength() > 0 {
				return false
			}
		}
	}

	return false
}

func relatedAutoplayQuery(track music.Track) (string, string) {
	title := autoplayTitleKey(track.Title)
	if title == "" {
		title = track.Title
	}
	language := autoplayLanguage(track)
	if language != "" {
		return language + " songs similar to " + title, language
	}
	return "songs similar to " + title, ""
}

func autoplayLanguage(track music.Track) string {
	metadata := strings.ToLower(strings.Join([]string{track.Title, track.Artist, track.Uploader}, " "))
	for _, language := range []struct {
		name    string
		markers []string
	}{
		{name: "Bhojpuri", markers: []string{"bhojpuri", "bhojpuriya", "भोजपुरी"}},
		{name: "Hindi", markers: []string{"hindi", "bollywood", "हिंदी", "हिन्दी"}},
		{name: "Punjabi", markers: []string{"punjabi", "ਪੰਜਾਬੀ"}},
		{name: "Tamil", markers: []string{"tamil", "தமிழ்"}},
		{name: "Telugu", markers: []string{"telugu", "తెలుగు"}},
		{name: "Bengali", markers: []string{"bengali", "bangla", "বাংলা"}},
		{name: "Marathi", markers: []string{"marathi", "मराठी"}},
		{name: "Gujarati", markers: []string{"gujarati", "ગુજરાતી"}},
		{name: "Kannada", markers: []string{"kannada", "ಕನ್ನಡ"}},
		{name: "Malayalam", markers: []string{"malayalam", "മലയാളം"}},
		{name: "Urdu", markers: []string{"urdu", "اردو"}},
	} {
		for _, marker := range language.markers {
			if strings.Contains(metadata, marker) {
				return language.name
			}
		}
	}
	return ""
}

func matchesAutoplayLanguage(language string, info ytdl.Info) bool {
	if language == "" {
		return true
	}
	return strings.EqualFold(autoplayLanguage(music.Track{
		Title:    info.Title,
		Artist:   info.Artist,
		Uploader: info.Uploader,
	}), language)
}

func isAutoplayNoiseResult(title string) bool {
	title = strings.ToLower(title)
	for _, marker := range []string{
		"dj remix", "dj song", "trending dj", "nonstop", "non stop",
		"mashup", "full album", "jukebox", "karaoke", "status video",
		"reaction", "reacting to", "reacts to", "review of",
		"डीजे", "रीमिक्स", "माशअप", "नॉनस्टॉप",
	} {
		if strings.Contains(title, marker) {
			return true
		}
	}
	return false
}
