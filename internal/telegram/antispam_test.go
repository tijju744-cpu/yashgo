// Yash Go Music Bot
// File: internal/telegram/antispam_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import "testing"

func TestSpamGuardDropsReplays(t *testing.T) {
	g := newSpamGuard()
	if !g.allowUpdate(100, 5) {
		t.Fatal("first delivery should pass")
	}
	if g.allowUpdate(100, 5) {
		t.Fatal("replayed update should be dropped")
	}
	if !g.allowUpdate(100, 6) {
		t.Fatal("new message id should pass")
	}
	if !g.allowUpdate(200, 5) {
		t.Fatal("same id in another chat should pass")
	}
}

func TestSpamGuardDropsRepeatedCommandFromSameUserOnly(t *testing.T) {
	g := newSpamGuard()
	if !g.allowCommand(100, 1, "start", "") {
		t.Fatal("first command should pass")
	}
	if g.allowCommand(100, 1, "start", "") {
		t.Fatal("same user's repeated command in the same chat should be dropped")
	}
	if !g.allowCommand(100, 2, "start", "") {
		t.Fatal("another user should not be blocked by the first user's command")
	}
	if !g.allowCommand(200, 3, "start", "") {
		t.Fatal("same command in another chat should pass")
	}
}

func TestSpamGuardUserCooldown(t *testing.T) {
	g := newSpamGuard()
	if !g.allowCommand(100, 1, "play", "song a") {
		t.Fatal("first command should pass")
	}
	if g.allowCommand(100, 1, "play", "song b") {
		t.Fatal("machine-gun commands from one user should be dropped")
	}
	if !g.allowCommand(100, 2, "play", "song b") {
		t.Fatal("another user should not be throttled")
	}
	if !g.allowCommand(200, 1, "play", "song b") {
		t.Fatal("user cooldown in one chat should not affect another chat")
	}
}

func TestSpamGuardCallbackCooldown(t *testing.T) {
	g := newSpamGuard()
	if !g.allowCallback(100, 7, "help") {
		t.Fatal("first tap should pass")
	}
	if g.allowCallback(100, 7, "help") {
		t.Fatal("rapid second tap should be dropped")
	}
	if !g.allowCallback(200, 7, "help") {
		t.Fatal("callback cooldown in one chat should not affect another chat")
	}
}
