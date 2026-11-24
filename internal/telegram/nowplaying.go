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
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/styling"
	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"gomusicbot/internal/music"
	"gomusicbot/internal/ytdl"
)

const (
	nowPlayingDesignWidth  = 1200
	nowPlayingDesignHeight = 675
	nowPlayingWidth        = nowPlayingDesignWidth
	nowPlayingHeight       = nowPlayingDesignHeight
	relatedCardCount       = 4
	relatedCandidateLimit  = 8
	relatedSearchWait      = 3 * time.Second
	relatedArtworkWait     = 8 * time.Second
)

type relatedThumbnail struct {
	track music.Track
	cover image.Image
}

func renderNowPlayingCard(track music.Track, cover image.Image, related ...relatedThumbnail) ([]byte, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, nowPlayingDesignWidth, nowPlayingDesignHeight))

	if cover != nil {
		drawCropped(canvas, canvas.Bounds(), cover)
		blur(canvas, 14)
	} else {
		drawBackground(canvas)
	}
	title := oneLine(track.Title)
	if title == "" {
		title = "Unknown track"
	}
	uploader := oneLine(track.Uploader)
	sideCard := func(index int) relatedThumbnail {
		if index < len(related) && oneLine(related[index].track.Title) != "" {
			return related[index]
		}
		return relatedThumbnail{
			track: music.Track{Title: "Related music", Uploader: "Discover more"},
			cover: nil,
		}
	}

	draw.Draw(canvas, canvas.Bounds(), image.NewUniform(color.RGBA{R: 105, G: 48, B: 8, A: 108}), image.Point{}, draw.Over)
	iconColor := color.RGBA{R: 255, G: 238, B: 211, A: 255}

	farCard := color.RGBA{R: 20, G: 17, B: 15, A: 100}
	farLeft, farRight := sideCard(0), sideCard(3)
	nearLeft, nearRight := sideCard(1), sideCard(2)
	drawCarouselCard(canvas, image.Rect(132, 196, 335, 439), farLeft.cover, farLeft.track.Title, farLeft.track.Uploader, farCard, 18)
	drawCarouselCard(canvas, image.Rect(865, 196, 1068, 439), farRight.cover, farRight.track.Title, farRight.track.Uploader, farCard, 18)
	drawCarouselCard(canvas, image.Rect(270, 149, 466, 458), nearLeft.cover, nearLeft.track.Title, nearLeft.track.Uploader, color.RGBA{R: 16, G: 15, B: 15, A: 75}, 22)
	drawCarouselCard(canvas, image.Rect(734, 149, 930, 458), nearRight.cover, nearRight.track.Title, nearRight.track.Uploader, color.RGBA{R: 16, G: 15, B: 15, A: 75}, 22)

	center := image.Rect(408, 101, 792, 503)
	drawRoundedRect(canvas, image.Rect(center.Min.X-7, center.Min.Y-5, center.Max.X+7, center.Max.Y+8), 34, color.RGBA{R: 8, G: 6, B: 5, A: 130})
	drawRoundedRect(canvas, center, 30, color.RGBA{R: 43, G: 39, B: 34, A: 245})
	artRect := image.Rect(center.Min.X+7, center.Min.Y+7, center.Max.X-7, center.Min.Y+317)
	drawArtwork(canvas, artRect, cover, title)
	drawRoundedRect(canvas, image.Rect(center.Min.X+7, center.Min.Y+304, center.Max.X-7, center.Max.Y-7), 12, color.RGBA{R: 30, G: 28, B: 26, A: 245})
	drawTextFit(canvas, center.Min.X+30, center.Min.Y+354, title, 31, center.Dx()-60, color.White)
	if uploader != "" {
		drawTextFit(canvas, center.Min.X+30, center.Min.Y+389, uploader, 24, center.Dx()-60, color.RGBA{R: 242, G: 236, B: 226, A: 255})
	}
	drawRoundedBorder(canvas, center, 30, 2, color.RGBA{R: 255, G: 242, B: 219, A: 90})

	drawPlaybackDock(canvas, track, cover, title, uploader, iconColor)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 84}); err != nil {
		return nil, fmt.Errorf("encode now-playing card: %w", err)
	}
	return out.Bytes(), nil
}

func (b *Bot) notifyNowPlaying(p *music.Player, track music.Track, fallback string) {
	queueMessageID, hasQueueCard := b.takeQueueCardForTrack(p.ChatID(), track.URL)
	go func() {
		startedAt := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()

		var cover image.Image
		var thumbnailErr error
		var related []relatedThumbnail
		var wait sync.WaitGroup
		wait.Add(2)
		go func() {
			defer wait.Done()
			cover, thumbnailErr = loadBestTrackThumbnail(ctx, track)
		}()
		go func() {
			defer wait.Done()
			related = b.loadRelatedThumbnails(ctx, p, track)
		}()
		wait.Wait()
		b.log.Info("now-playing artwork ready", "chat", p.ChatID(), "title", track.Title, "duration", time.Since(startedAt), "has_cover", cover != nil, "related_count", len(related))
		if thumbnailErr != nil {
			b.log.Warn("could not load song thumbnail", "chat", p.ChatID(), "title", track.Title, "err", thumbnailErr)
		}
		card, err := renderNowPlayingCard(track, cover, related...)
		sendCtx, sendCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer sendCancel()
		if err == nil {
			peer := p.Chat().Peer
			if b.hasBot() && b.apiSender != nil {
				chatID := chatIDOfInputPeer(peer)
				if hasQueueCard {
					err = b.apiSender.editPhoto(sendCtx, chatID, queueMessageID, card, nowPlayingCaption(track), nowPlayingMarkupJSON())
					if err == nil {
						b.log.Info("now-playing card updated", "chat", p.ChatID(), "title", track.Title, "duration", time.Since(startedAt))
						return
					}
					b.log.Warn("could not update queued card; sending a new now-playing card", "chat", p.ChatID(), "title", track.Title, "err", err)
					b.deleteBotMessage(sendCtx, peer, queueMessageID)
				}
				err = b.apiSender.sendPhoto(sendCtx, chatID, card, nowPlayingCaption(track), nowPlayingMarkupJSON())
			} else if api := b.assistantAPIClient(); api != nil && peer != nil {
				sender := message.NewSender(api).To(peer)
				_, err = sender.Upload(message.FromBytes("now-playing.jpg", card)).Photo(sendCtx, styling.Plain(nowPlayingCaption(track)))
			} else {
				err = errors.New("no Telegram client is available for now-playing image")
			}
		}
		if err == nil {
			b.log.Info("now-playing image sent", "chat", p.ChatID(), "title", track.Title, "duration", time.Since(startedAt))
			return
		}
		b.log.Warn("could not send now-playing image", "chat", p.ChatID(), "title", track.Title, "err", err)

		peer := p.Chat().Peer
		if api := b.commandAPI(); api != nil {
			b.reply(sendCtx, peer, 0, fallback)
			return
		}
		if api := b.assistantAPIClient(); api != nil && peer != nil {
			if _, sendErr := sendMessage(sendCtx, api, peer, 0, fallback); sendErr != nil {
				b.log.Warn("could not send now-playing fallback", "chat", p.ChatID(), "err", sendErr)
			}
		}
	}()
}

func (b *Bot) loadRelatedThumbnails(ctx context.Context, p *music.Player, current music.Track) []relatedThumbnail {
	ctx, cancel := context.WithTimeout(ctx, relatedArtworkWait)
	defer cancel()

	candidates := make([]music.Track, 0, relatedCandidateLimit)
	for _, queued := range p.QueueSnapshot() {
		candidates = appendDistinctRelatedTrack(candidates, current, queued)
		if len(candidates) >= relatedCardCount {
			break
		}
	}

	if len(candidates) < relatedCardCount && b.yt != nil {
		artist := strings.TrimSpace(current.Artist)
		if artist == "" {
			artist = strings.TrimSpace(current.Uploader)
		}
		query := strings.TrimSpace(strings.Join([]string{artist, current.Title, "related songs"}, " "))
		searchCtx, searchCancel := context.WithTimeout(ctx, relatedSearchWait)
		resultsCh := make(chan []ytdl.Info, 1)
		go func() {
			results, err := b.yt.Search(searchCtx, query, 12)
			if err == nil {
				resultsCh <- results
				return
			}
			resultsCh <- nil
		}()
		var results []ytdl.Info
		select {
		case results = <-resultsCh:
		case <-searchCtx.Done():
		}
		searchCancel()
		for _, result := range results {
			candidates = appendDistinctRelatedTrack(candidates, current, music.Track{
				Title:     result.Title,
				URL:       result.WebpageURL,
				Uploader:  result.Uploader,
				Artist:    result.Artist,
				Thumbnail: result.Thumbnail,
			})
			if len(candidates) == relatedCandidateLimit {
				break
			}
		}
	}

	artist := strings.ToLower(oneLine(current.Uploader))
	for _, queued := range p.QueueSnapshot() {
		if artist != "" && strings.EqualFold(artist, oneLine(queued.Uploader)) {
			candidates = appendDistinctRelatedTrack(candidates, current, queued)
		}
		if len(candidates) == relatedCandidateLimit {
			break
		}
	}

	cards := make([]relatedThumbnail, len(candidates))
	var wait sync.WaitGroup
	for index, candidate := range candidates {
		wait.Add(1)
		go func(index int, track music.Track) {
			defer wait.Done()
			cover, err := loadBestTrackThumbnail(ctx, track)
			if err != nil && ctx.Err() == nil {
				b.log.Warn("could not load related track thumbnail", "chat", p.ChatID(), "title", track.Title, "err", err)
			}
			cards[index] = relatedThumbnail{track: track, cover: cover}
		}(index, candidate)
	}
	wait.Wait()
	return completeRelatedThumbnailCards(cards)
}

func completeRelatedThumbnailCards(cards []relatedThumbnail) []relatedThumbnail {
	available := make([]relatedThumbnail, 0, relatedCardCount)
	for _, card := range cards {
		if card.cover != nil && oneLine(card.track.Title) != "" {
			available = append(available, card)
		}
	}
	if len(available) == 0 {
		return nil
	}
	if len(available) > relatedCardCount {
		return available[:relatedCardCount]
	}
	return available
}

func appendDistinctRelatedTrack(tracks []music.Track, current, candidate music.Track) []music.Track {
	if sameTrack(current, candidate) {
		return tracks
	}
	for _, existing := range tracks {
		if sameTrack(existing, candidate) {
			return tracks
		}
	}
	return append(tracks, candidate)
}

func sameTrack(a, b music.Track) bool {
	if aID, bID := youtubeVideoID(a.URL), youtubeVideoID(b.URL); aID != "" && bID != "" {
		return aID == bID
	}
	if a.URL != "" && b.URL != "" && strings.EqualFold(strings.TrimSpace(a.URL), strings.TrimSpace(b.URL)) {
		return true
	}
	return strings.EqualFold(oneLine(a.Title), oneLine(b.Title)) &&
		strings.EqualFold(oneLine(a.Uploader), oneLine(b.Uploader))
}

func drawBackground(dst *image.RGBA) {
	bounds := dst.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			dx := float64(x-bounds.Min.X) / float64(bounds.Dx())
			dy := float64(y-bounds.Min.Y) / float64(bounds.Dy())
			edge := 1 - min(dx, 1-dx)
			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(106 + 100*edge - 18*dy),
				G: uint8(43 + 77*edge - 16*dy),
				B: uint8(14 + 31*edge),
				A: 255,
			})
		}
	}
}

func drawArtwork(dst *image.RGBA, rect image.Rectangle, cover image.Image, title string) {
	if cover != nil {
		drawRoundedCropped(dst, rect, cover, 22)
		return
	}
	drawFallbackCover(dst, rect, title)
}

func drawRoundedCropped(dst *image.RGBA, rect image.Rectangle, src image.Image, radius int) {
	if rect.Empty() || src == nil {
		return
	}
	bounds := image.Rect(0, 0, rect.Dx(), rect.Dy())
	layer := image.NewRGBA(bounds)
	drawCropped(layer, bounds, src)
	mask := image.NewAlpha(bounds)
	if radius < 0 {
		radius = 0
	}
	radius = min(radius, min(rect.Dx(), rect.Dy())/2)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cx := max(radius, min(x, bounds.Max.X-radius-1))
			cy := max(radius, min(y, bounds.Max.Y-radius-1))
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				mask.SetAlpha(x, y, color.Alpha{A: 255})
			}
		}
	}
	draw.DrawMask(dst, rect, layer, image.Point{}, mask, image.Point{}, draw.Over)
}

func drawRoundedOverlay(dst *image.RGBA, rect image.Rectangle, radius int, fill color.Color) {
	if rect.Empty() {
		return
	}
	bounds := image.Rect(0, 0, rect.Dx(), rect.Dy())
	mask := image.NewAlpha(bounds)
	radius = max(radius, 0)
	radius = min(radius, min(rect.Dx(), rect.Dy())/2)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			cx := max(radius, min(x, bounds.Max.X-radius-1))
			cy := max(radius, min(y, bounds.Max.Y-radius-1))
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				mask.SetAlpha(x, y, color.Alpha{A: 255})
			}
		}
	}
	draw.DrawMask(dst, rect, image.NewUniform(rgbaForDrawing(fill)), image.Point{}, mask, image.Point{}, draw.Over)
}

func drawRoundedBorder(dst *image.RGBA, rect image.Rectangle, radius, width int, fill color.Color) {
	if width < 1 {
		return
	}
	radius = max(radius, 0)
	radius = min(radius, min(rect.Dx(), rect.Dy())/2)
	inner := image.Rect(rect.Min.X+width, rect.Min.Y+width, rect.Max.X-width, rect.Max.Y-width)
	innerRadius := max(radius-width, 0)
	rgba := rgbaForDrawing(fill)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if insideRoundedRect(x, y, rect, radius) && !insideRoundedRect(x, y, inner, innerRadius) {
				dst.SetRGBA(x, y, rgba)
			}
		}
	}
}

func insideRoundedRect(x, y int, rect image.Rectangle, radius int) bool {
	if !image.Pt(x, y).In(rect) {
		return false
	}
	cx := max(rect.Min.X+radius, min(x, rect.Max.X-radius-1))
	cy := max(rect.Min.Y+radius, min(y, rect.Max.Y-radius-1))
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= radius*radius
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

func drawCarouselCard(dst *image.RGBA, rect image.Rectangle, cover image.Image, title, subtitle string, tint color.RGBA, radius int) {
	drawRoundedRect(dst, image.Rect(rect.Min.X+5, rect.Min.Y+8, rect.Max.X+5, rect.Max.Y+8), radius, color.RGBA{R: 8, G: 6, B: 5, A: 105})
	drawRoundedRect(dst, rect, radius, color.RGBA{R: 244, G: 215, B: 173, A: 155})
	art := image.Rect(rect.Min.X+4, rect.Min.Y+4, rect.Max.X-4, rect.Max.Y-4)
	drawArtwork(dst, art, cover, title)
	drawRoundedOverlay(dst, art, radius-4, tint)
	drawRoundedRect(dst, image.Rect(rect.Min.X+4, rect.Max.Y-65, rect.Max.X-4, rect.Max.Y-4), 12, color.RGBA{R: 24, G: 21, B: 19, A: 190})
	drawTextFit(dst, rect.Min.X+13, rect.Max.Y-37, title, 16, rect.Dx()-26, color.White)
	if subtitle != "" {
		drawTextFit(dst, rect.Min.X+13, rect.Max.Y-15, subtitle, 13, rect.Dx()-26, color.RGBA{R: 224, G: 217, B: 207, A: 255})
	}
}

func drawPlaybackDock(dst *image.RGBA, track music.Track, cover image.Image, title, uploader string, iconColor color.RGBA) {
	dock := image.Rect(70, 535, 1130, 635)
	drawRoundedRect(dst, dock, 48, color.RGBA{R: 255, G: 242, B: 219, A: 95})
	inner := image.Rect(dock.Min.X+2, dock.Min.Y+2, dock.Max.X-2, dock.Max.Y-2)
	drawRoundedRect(dst, inner, 46, color.RGBA{R: 24, G: 20, B: 17, A: 218})

	drawPrevious(dst, 145, 585, iconColor)
	drawPause(dst, 220, 585, iconColor)
	drawNext(dst, 295, 585, iconColor)

	miniCover := image.Rect(375, 554, 439, 616)
	drawRoundedRect(dst, image.Rect(miniCover.Min.X-3, miniCover.Min.Y-3, miniCover.Max.X+3, miniCover.Max.Y+3), 9, color.RGBA{R: 245, G: 214, B: 167, A: 210})
	drawArtwork(dst, miniCover, cover, title)
	drawTextFit(dst, 456, 579, title, 18, 272, color.White)
	drawTextFit(dst, 456, 601, uploader, 14, 272, color.RGBA{R: 222, G: 213, B: 199, A: 255})

	drawRoundedRect(dst, image.Rect(456, 610, 721, 614), 2, color.RGBA{R: 210, G: 196, B: 175, A: 120})
	drawRoundedRect(dst, image.Rect(456, 610, 494, 614), 2, color.RGBA{R: 255, G: 224, B: 181, A: 255})
	drawText(dst, 456, 630, "0:00", 11, color.RGBA{R: 223, G: 214, B: 200, A: 255})
	drawTextRight(dst, 721, 630, music.FormatDuration(track.Duration), 11, color.RGBA{R: 223, G: 214, B: 200, A: 255})

	drawMessageIcon(dst, 820, 585, iconColor)
	drawListIcon(dst, 924, 585, iconColor)
	drawVolumeIcon(dst, 1030, 585, iconColor)
}

func drawMessageIcon(dst *image.RGBA, cx, cy int, fill color.RGBA) {
	box := image.Rect(cx-15, cy-12, cx+15, cy+10)
	drawRoundedBorder(dst, box, 5, 2, fill)
	drawRect(dst, image.Rect(cx-7, cy+9, cx-3, cy+14), fill)
	drawRect(dst, image.Rect(cx-7, cy+10, cx-1, cy+12), fill)
}

func drawListIcon(dst *image.RGBA, cx, cy int, fill color.RGBA) {
	for _, offset := range []int{-10, 0, 10} {
		drawCircle(dst, cx-12, cy+offset, 2, fill)
		drawRoundedRect(dst, image.Rect(cx-5, cy+offset-1, cx+14, cy+offset+2), 1, fill)
	}
}

func drawVolumeIcon(dst *image.RGBA, cx, cy int, fill color.RGBA) {
	drawRect(dst, image.Rect(cx-17, cy-6, cx-11, cy+7), fill)
	drawTriangleRight(dst, cx-6, cy, 22, fill)
	drawSegment(dst, cx+5, cy-7, cx+10, cy-3, fill)
	drawSegment(dst, cx+10, cy-3, cx+12, cy, fill)
	drawSegment(dst, cx+12, cy, cx+10, cy+4, fill)
	drawSegment(dst, cx+10, cy+4, cx+5, cy+8, fill)
	drawSegment(dst, cx+12, cy-11, cx+19, cy-5, fill)
	drawSegment(dst, cx+19, cy-5, cx+21, cy, fill)
	drawSegment(dst, cx+21, cy, cx+19, cy+6, fill)
	drawSegment(dst, cx+19, cy+6, cx+12, cy+12, fill)
}

func drawSegment(dst *image.RGBA, x0, y0, x1, y1 int, fill color.Color) {
	dx := abs(x1 - x0)
	dy := -abs(y1 - y0)
	sx, sy := -1, -1
	if x0 < x1 {
		sx = 1
	}
	if y0 < y1 {
		sy = 1
	}
	err := dx + dy
	for {
		drawCircle(dst, x0, y0, 1, fill)
		if x0 == x1 && y0 == y1 {
			return
		}
		doubleErr := 2 * err
		if doubleErr >= dy {
			err += dy
			x0 += sx
		}
		if doubleErr <= dx {
			err += dx
			y0 += sy
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func drawFallbackCover(dst *image.RGBA, rect image.Rectangle, title string) {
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
	drawTextFit(dst, rect.Min.X+18, rect.Max.Y-22, title, 22, rect.Dx()-36, color.White)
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

func blur(img *image.RGBA, radius int) {
	if radius < 1 {
		return
	}
	tmp := image.NewRGBA(img.Bounds())
	blurPass(img, tmp, radius, true)
	blurPass(tmp, img, radius, false)
}

func blurPass(src, dst *image.RGBA, radius int, horizontal bool) {
	bounds := src.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			var sums [4]int
			count := 0
			for offset := -radius; offset <= radius; offset++ {
				sx, sy := x, y
				if horizontal {
					sx += offset
				} else {
					sy += offset
				}
				if !image.Pt(sx, sy).In(bounds) {
					continue
				}
				i := src.PixOffset(sx, sy)
				for channel := range sums {
					sums[channel] += int(src.Pix[i+channel])
				}
				count++
			}
			i := dst.PixOffset(x, y)
			for channel := range sums {
				dst.Pix[i+channel] = uint8(sums[channel] / count)
			}
		}
	}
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

func drawCircle(dst *image.RGBA, cx, cy, radius int, fill color.Color) {
	rgba := rgbaForDrawing(fill)
	for y := cy - radius; y <= cy+radius; y++ {
		for x := cx - radius; x <= cx+radius; x++ {
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				dst.SetRGBA(x, y, rgba)
			}
		}
	}
}

func drawTriangleRight(dst *image.RGBA, cx, cy, size int, fill color.Color) {
	rgba := rgbaForDrawing(fill)
	half := size / 2
	for row := 0; row < size; row++ {
		width := row
		if row > half {
			width = size - row
		}
		for x := 0; x <= width; x++ {
			dst.SetRGBA(cx+x-half/2, cy-half+row, rgba)
		}
	}
}

func drawPrevious(dst *image.RGBA, cx, cy int, fill color.Color) {
	drawRect(dst, image.Rect(cx-27, cy-20, cx-20, cy+20), fill)
	drawTriangleLeft(dst, cx+1, cy, 32, fill)
}

func drawNext(dst *image.RGBA, cx, cy int, fill color.Color) {
	drawTriangleRight(dst, cx-3, cy, 32, fill)
	drawRect(dst, image.Rect(cx+22, cy-20, cx+29, cy+20), fill)
}

func drawTriangleLeft(dst *image.RGBA, cx, cy, size int, fill color.Color) {
	rgba := rgbaForDrawing(fill)
	half := size / 2
	for row := 0; row < size; row++ {
		width := row
		if row > half {
			width = size - row
		}
		for x := 0; x <= width; x++ {
			dst.SetRGBA(cx-x+half/2, cy-half+row, rgba)
		}
	}
}

func drawPause(dst *image.RGBA, cx, cy int, fill color.Color) {
	drawRoundedRect(dst, image.Rect(cx-13, cy-19, cx-4, cy+19), 3, fill)
	drawRoundedRect(dst, image.Rect(cx+4, cy-19, cx+13, cy+19), 3, fill)
}

func newFace(size float64) (font.Face, error) {
	parsed, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, fmt.Errorf("parse card font: %w", err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, fmt.Errorf("create card font: %w", err)
	}
	return face, nil
}

func drawText(dst draw.Image, x, baseline int, text string, size float64, fill color.Color) {
	face, err := newFace(size)
	if err != nil {
		return
	}
	defer face.Close()
	d := font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(fill),
		Face: face,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(strings.ToValidUTF8(text, "�"))
}

func drawTextFit(dst draw.Image, x, baseline int, text string, size float64, maxWidth int, fill color.Color) {
	face, err := newFace(size)
	if err != nil {
		return
	}
	defer face.Close()
	text = strings.ToValidUTF8(oneLine(text), "�")
	runes := []rune(text)
	for len(runes) > 0 && font.MeasureString(face, string(runes)).Ceil() > maxWidth {
		runes = runes[:len(runes)-1]
	}
	if len(runes) < len([]rune(text)) && len(runes) > 0 {
		runes[len(runes)-1] = '…'
	}
	d := font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(fill),
		Face: face,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(string(runes))
}

func drawTextRight(dst draw.Image, right, baseline int, text string, size float64, fill color.Color) {
	face, err := newFace(size)
	if err != nil {
		return
	}
	defer face.Close()
	width := font.MeasureString(face, text).Ceil()
	d := font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(fill),
		Face: face,
		Dot:  fixed.P(right-width, baseline),
	}
	d.DrawString(text)
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(text)), " ")
}

func nowPlayingCaption(track music.Track) string {
	lines := []string{"▶ Now Streaming", "", "Title: " + truncateText(oneLine(track.Title), 300)}
	if track.Duration > 0 && !track.Live {
		lines = append(lines, "Duration: "+music.FormatDuration(track.Duration))
	} else {
		lines = append(lines, "Duration: Live")
	}
	if requester := oneLine(track.RequesterName); requester != "" {
		lines = append(lines, "Requested by: "+truncateText(requester, 150))
	}
	return strings.Join(lines, "\n")
}

func nowPlayingMarkupJSON() map[string]any {
	return map[string]any{"inline_keyboard": [][]map[string]string{
		{
			{"text": "⏯ 𝐏𝐀𝐔𝐒𝐄 / 𝐑𝐄𝐒𝐔𝐌𝐄", "callback_data": "np:toggle"},
			{"text": "➕ 𝐐𝐔𝐄𝐔𝐄", "callback_data": "np:queue"},
			{"text": "⏭ 𝐒𝐊𝐈𝐏", "callback_data": "np:skip"},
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
