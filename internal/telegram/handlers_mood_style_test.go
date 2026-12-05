// Yash Go Music Bot
// File: internal/telegram/handlers_mood_style_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"testing"

	"gomusicbot/internal/config"
)

func TestFancyTextUsesBoldInitialAndSmallCaps(t *testing.T) {
	if got := fancyText("your music"); got != "𝐘ᴏᴜʀ 𝐌ᴜꜱɪᴄ" {
		t.Fatalf("fancyText = %q, want %q", got, "𝐘ᴏᴜʀ 𝐌ᴜꜱɪᴄ")
	}
}

func TestMonoTextUsesMonospaceLettersAndDigits(t *testing.T) {
	if got := monoText("Choose a mood 30"); got != "𝙲𝙷𝙾𝙾𝚂𝙴 𝙰 𝙼𝙾𝙾𝙳 𝟹𝟶" {
		t.Fatalf("monoText = %q, want %q", got, "𝙲𝙷𝙾𝙾𝚂𝙴 𝙰 𝙼𝙾𝙾𝙳 𝟹𝟶")
	}
}

func TestMoodButtonsAreAllColoured(t *testing.T) {
	bot := &Bot{cfg: &config.Config{SupportURL: "https://t.me/supportgroup"}}
	rows, ok := bot.moodMarkupJSON()["inline_keyboard"].([][]map[string]any)
	if !ok {
		t.Fatal("mood markup does not contain an inline keyboard")
	}
	valid := map[string]bool{"primary": true, "success": true, "danger": true}
	for _, row := range rows {
		for _, button := range row {
			style, _ := button["style"].(string)
			if !valid[style] {
				t.Errorf("button %v has style %q, want primary, success or danger", button["text"], style)
			}
		}
	}
}
