// Yash Go Music Bot
// File: internal/telegram/handlers_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"testing"

	"gomusicbot/internal/config"
)

func TestPingMarkupIncludesConfiguredSupportButton(t *testing.T) {
	bot := &Bot{cfg: &config.Config{SupportURL: "https://t.me/supportgroup"}}
	markup, ok := bot.pingMarkupJSON()["inline_keyboard"].([][]map[string]any)
	if !ok {
		t.Fatal("ping markup does not contain an inline keyboard")
	}
	if len(markup) != 1 || len(markup[0]) != 1 {
		t.Fatalf("ping keyboard = %#v, want one button row", markup)
	}
	button := markup[0][0]
	if button["text"] != "『 ꜱᴜᴘᴘᴏʀᴛ 』" || button["url"] != "https://t.me/supportgroup" {
		t.Fatalf("support button = %#v", button)
	}
}

func TestOwnerButtonIsInHelpMenuNotStartCard(t *testing.T) {
	bot := &Bot{cfg: &config.Config{OwnerURL: "https://t.me/owner"}}
	helpKeyboard := bot.helpMarkupJSON()["inline_keyboard"].([][]map[string]any)
	foundOwnerCallback := false
	for _, row := range helpKeyboard {
		for _, button := range row {
			if button["callback_data"] == "owner" {
				foundOwnerCallback = true
			}
		}
	}
	if !foundOwnerCallback {
		t.Fatal("help keyboard has no owner callback button")
	}

	startKeyboard := bot.startMarkupJSON()["inline_keyboard"].([][]map[string]any)
	for _, row := range startKeyboard {
		for _, button := range row {
			if button["callback_data"] == "owner" {
				t.Fatal("start card should not contain the owner commands button")
			}
		}
	}
}
