// Yash Go Music Bot
// File: internal/telegram/membership_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import "testing"

func TestInviteHash(t *testing.T) {
	tests := []struct {
		link string
		want string
	}{
		{link: "https://t.me/+abc123", want: "abc123"},
		{link: "https://t.me/joinchat/abc123", want: "abc123"},
	}
	for _, test := range tests {
		got, err := inviteHash(test.link)
		if err != nil {
			t.Fatalf("inviteHash(%q) returned an error: %v", test.link, err)
		}
		if got != test.want {
			t.Errorf("inviteHash(%q) = %q, want %q", test.link, got, test.want)
		}
	}

	if _, err := inviteHash("https://example.com/+abc123"); err == nil {
		t.Fatal("inviteHash accepted a non-Telegram host")
	}
}
