// Yash Go Music Bot
// File: internal/telegram/nowplaying.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bytes"
	"context"
	"fmt"
	stdhtml "html"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"net/url"
	"strings"
	"time"

	"github.com/gotd/td/telegram/message"
	gotdhtml "github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/tg"
	xdraw "golang.org/x/image/draw"

	"gomusicbot/internal/music"
)

const (
	nowPlayingDesignWidth  = 1080
	nowPlayingDesignHeight = 620
	homeURL                = "https://t.me/yashchronics"
	yashTelegramURL        = "tg://user?id=8488050150"
)

var smallCapsMap = map[rune]rune{
	'a': 'ᴀ', 'b': 'ʙ', 'c': 'ᴄ', 'd': 'ᴅ', 'e': 'ᴇ', 'f': 'ꜰ', 'g': 'ɢ',
	'h': 'ʜ', 'i': 'ɪ', 'j': 'ᴊ', 'k': 'ᴋ', 'l': 'ʟ', 'm': 'ᴍ', 'n': 'ɴ',
	'o': 'ᴏ', 'p': 'ᴘ', 'q': 'ǫ', 'r': 'ʀ', 's': 'ꜱ', 't': 'ᴛ', 'u': 'ᴜ',
	'v': 'ᴠ', 'w': 'ᴡ', 'y': 'ʏ', 'z': 'ᴢ',
}

func smallCaps(text string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(text) {
		if mapped, ok := smallCapsMap[r]; ok {
			sb.WriteRune(mapped)
		} else {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func fancyText(text string) string {
	return styledBotText(text)
}

func renderNowPlayingCard(cover image.Image) ([]byte, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, nowPlayingDesignWidth, nowPlayingDesignHeight))
	drawRect(canvas, canvas.Bounds(), color.RGBA{R: 25, G: 39, B: 52, A: 255})
	drawRoundedRect(canvas, image.Rect(12, 10, 1068, 610), 28, color.RGBA{R: 32, G: 48, B: 62, A: 255})
	drawRoundedRect(canvas, image.Rect(18, 18, 27, 602), 5, color.RGBA{R: 211, G: 88, B: 111, A: 255})

	banner := image.Rect(32, 20, 1056, 596)
	if cover != nil {
		drawCropped(canvas, banner, cover)
	} else {
		drawFallbackCover(canvas, banner)
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 84}); err != nil {
		return nil, fmt.Errorf("encode now-playing card: %w", err)
	}
	return out.Bytes(), nil
}

func (b *Bot) notifyNowPlaying(p *music.Player, track music.Track) {
	queueMessageID, hasQueueCard := b.takeQueueCardForTrack(p.ChatID(), track.URL)
	go func() {
		startedAt := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()

		cover, thumbnailErr := loadBestTrackThumbnail(ctx, track)
		if thumbnailErr != nil {
			b.log.Warn("could not load song thumbnail", "chat", p.ChatID(), "title", track.Title, "err", thumbnailErr)
		}
		card, err := renderNowPlayingCard(cover)
		sendCtx, sendCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer sendCancel()

		peer := p.Chat().Peer
		queueCardRemoved := false
		if err == nil && b.hasBot() && b.apiSender != nil {
			chatID := chatIDOfInputPeer(peer)
			if hasQueueCard {
				enabled := b.store.Get(p.ChatID()).AutoPlay
				err = b.apiSender.editPhoto(sendCtx, chatID, queueMessageID, card, nowPlayingMessage(track), nowPlayingMarkupJSON(enabled))
				if err == nil {
					b.log.Info("now-playing card updated", "chat", p.ChatID(), "title", track.Title, "duration", time.Since(startedAt))
					return
				}
				b.log.Warn("could not update queued message as now-playing photo", "chat", p.ChatID(), "title", track.Title, "err", err)
				b.deleteBotMessage(sendCtx, peer, queueMessageID)
				queueCardRemoved = true
			}
			err = b.apiSender.sendPhoto(sendCtx, chatID, card, nowPlayingMessage(track), nowPlayingMarkupJSON(b.store.Get(p.ChatID()).AutoPlay))
		} else if err == nil && peer != nil {
			if api := b.assistantAPIClient(); api != nil {
				resolver := func(int64) (tg.InputUserClass, error) {
					return nil, fmt.Errorf("no user resolver")
				}
				sender := message.NewSender(api).To(peer)
				_, err = sender.Upload(message.FromBytes("now-playing.jpg", card)).Photo(sendCtx, gotdhtml.String(resolver, nowPlayingMessage(track)))
			} else {
				err = fmt.Errorf("no Telegram client is available for now-playing image")
			}
		}
		if err != nil {
			b.log.Warn("could not send now-playing image", "chat", p.ChatID(), "title", track.Title, "err", err)
			if hasQueueCard && !queueCardRemoved {
				b.deleteBotMessage(sendCtx, peer, queueMessageID)
			}
			if sendErr := b.sendNowPlayingMessage(sendCtx, peer, 0, track); sendErr != nil {
				b.log.Warn("could not send now-playing text fallback", "chat", p.ChatID(), "title", track.Title, "err", sendErr)
				return
			}
		}
		b.log.Info("now-playing image sent", "chat", p.ChatID(), "title", track.Title, "duration", time.Since(startedAt))
	}()
}

func (b *Bot) sendNowPlayingMessage(ctx context.Context, peer tg.InputPeerClass, replyTo int, track music.Track) error {
	var markup tg.ReplyMarkupClass
	var markupJSON map[string]any
	if b.hasBot() {
		enabled := b.store.Get(internalChatIDOfInputPeer(peer)).AutoPlay
		markup = nowPlayingMarkup(enabled)
		markupJSON = nowPlayingMarkupJSON(enabled)
	}
	return b.sendHTML(ctx, peer, replyTo, nowPlayingMessage(track), markup, markupJSON)
}

func rgbaForDrawing(fill color.Color) color.RGBA {
	premultiply := func(channel, alpha uint8) uint8 {
		return uint8(uint16(channel) * uint16(alpha) / 255)
	}
	switch value := fill.(type) {
	case color.RGBA:
		if value.R <= value.A && value.G <= value.A && value.B <= value.A {
			return value
		}
		return color.RGBA{
			R: premultiply(value.R, value.A),
			G: premultiply(value.G, value.A),
			B: premultiply(value.B, value.A),
			A: value.A,
		}
	case color.NRGBA:
		return color.RGBA{
			R: premultiply(value.R, value.A),
			G: premultiply(value.G, value.A),
			B: premultiply(value.B, value.A),
			A: value.A,
		}
	default:
		r, g, b, a := fill.RGBA()
		return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
	}
}

func drawFallbackCover(dst *image.RGBA, rect image.Rectangle) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			ratio := float64(x-rect.Min.X+y-rect.Min.Y) / float64(rect.Dx()+rect.Dy())
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(118 + 110*ratio),
				G: uint8(48 + 76*ratio),
				B: uint8(14 + 24*ratio),
				A: 255,
			})
		}
	}
}

func drawCropped(dst draw.Image, rect image.Rectangle, src image.Image) {
	source := src.Bounds()
	if source.Empty() || rect.Empty() {
		return
	}
	targetRatio := float64(rect.Dx()) / float64(rect.Dy())
	sourceRatio := float64(source.Dx()) / float64(source.Dy())
	if sourceRatio > targetRatio {
		width := int(float64(source.Dy()) * targetRatio)
		source.Min.X += (source.Dx() - width) / 2
		source.Max.X = source.Min.X + width
	} else {
		height := int(float64(source.Dx()) / targetRatio)
		source.Min.Y += (source.Dy() - height) / 2
		source.Max.Y = source.Min.Y + height
	}
	xdraw.CatmullRom.Scale(dst, rect, src, source, xdraw.Over, nil)
}

func drawRoundedRect(dst *image.RGBA, rect image.Rectangle, radius int, fill color.Color) {
	if radius < 0 {
		radius = 0
	}
	if maxRadius := min(rect.Dx(), rect.Dy()) / 2; radius > maxRadius {
		radius = maxRadius
	}
	rgba := rgbaForDrawing(fill)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			cx := max(rect.Min.X+radius, min(x, rect.Max.X-radius-1))
			cy := max(rect.Min.Y+radius, min(y, rect.Max.Y-radius-1))
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				dst.SetRGBA(x, y, rgba)
			}
		}
	}
}

func drawRect(dst *image.RGBA, rect image.Rectangle, fill color.Color) {
	draw.Draw(dst, rect, image.NewUniform(rgbaForDrawing(fill)), image.Point{}, draw.Over)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
}

func nowPlayingMessage(track music.Track) string {
	title := stdhtml.EscapeString(truncateText(oneLine(track.Title), 28))
	if href := safeTrackHref(track.URL); href != "" {
		title = fmt.Sprintf(`<a href="%s">%s</a>`, href, title)
	}

	requester := truncateText(oneLine(track.RequesterName), 40)
	if requester == "" {
		requester = "Unknown"
	}
	requester = stdhtml.EscapeString(requester)
	if track.RequesterID > 0 {
		requester = fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, track.RequesterID, requester)
	}

	return fmt.Sprintf(
		"<blockquote>%s</blockquote>\n"+
			"<blockquote>▣ <u>%s</u>: %s\n"+
			"▣ <u>%s</u>: %s\n"+
			"▣ <u>%s</u>: %s</blockquote>\n"+
			"<blockquote>❖ %s» <a href=\"%s\">%s</a></blockquote>",
		fancyText("your music.")+" "+fancyText("your vibe.")+" "+fancyText("your friends."),
		fancyText("title"), title,
		fancyText("duration"), stdhtml.EscapeString(queuedTrackLength(track)),
		fancyText("requested"), requester,
		fancyText("powered"), yashTelegramURL, fancyText("yash"),
	)
}

func safeTrackHref(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.User != nil || parsed.Host == "" ||
		(!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) {
		return ""
	}
	return stdhtml.EscapeString(parsed.String())
}

func nowPlayingMarkup(autoplayEnabled bool) tg.ReplyMarkupClass {
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "⏯", Type: &tg.InlineButtonTypeCallback{Data: []byte("np:toggle")}},
			{Text: "⏭", Type: &tg.InlineButtonTypeCallback{Data: []byte("np:skip")}},
			{Text: "⏹", Type: &tg.InlineButtonTypeCallback{Data: []byte("np:stop")}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: autoplayButtonText(autoplayEnabled), Type: &tg.InlineButtonTypeCallback{Data: []byte("np:autoplay")}},
			{Text: "⌂ " + fancyText("home"), Type: &tg.InlineButtonTypeURL{URL: homeURL}},
		}},
		{Buttons: []tg.KeyboardInlineButton{
			{Text: "🗑 " + fancyText("close"), Type: &tg.InlineButtonTypeCallback{Data: []byte("np:close")}},
		}},
	}}
}

func nowPlayingMarkupJSON(autoplayEnabled bool) map[string]any {
	autoplayStyle := "danger"
	if autoplayEnabled {
		autoplayStyle = "success"
	}
	return map[string]any{"inline_keyboard": [][]map[string]string{
		{
			{"text": "⏯", "callback_data": "np:toggle"},
			{"text": "⏭", "callback_data": "np:skip"},
			{"text": "⏹", "callback_data": "np:stop"},
		},
		{
			{"text": autoplayButtonText(autoplayEnabled), "callback_data": "np:autoplay", "style": autoplayStyle},
			{"text": "⌂ " + fancyText("home"), "url": homeURL, "style": "primary"},
		},
		{
			{"text": "🗑 " + fancyText("close"), "callback_data": "np:close", "style": "danger"},
		},
	}}
}

func truncateText(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes-1]) + "…"
}
