// Yash Go Music Bot
// File: internal/telegram/presentation.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import "gomusicbot/internal/music"

func (b *Bot) restartVideoPresentation(p *music.Player) {
	track, ok := p.Current()
	if !ok || !track.Video || p.Paused() {
		return
	}
	b.startVideoPresentation(p, track, p.Position())
}
