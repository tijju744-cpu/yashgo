// Yash Go Music Bot
// File: internal/telegram/antispam.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"fmt"
	"sync"
	"time"
)

// spamGuard keeps the bot from flooding a chat: it drops updates Telegram
// delivers twice (reconnects replay the update queue) and ignores commands a
// user repeats in quick succession.
type spamGuard struct {
	mu       sync.Mutex
	seen     map[string]time.Time // chat:message -> expiry
	lastCmd  map[string]time.Time // chat:command:args -> last handled
	lastUser map[chatUserKey]time.Time
}

type chatUserKey struct {
	chatID int64
	userID int64
}

const (
	// seenTTL is how long a processed message id is remembered.
	seenTTL = 5 * time.Minute
	// dupCmdWindow drops the same command+args in a chat within this window.
	dupCmdWindow = 3 * time.Second
	// userCooldown is the minimum gap between two accepted commands from one user.
	userCooldown = 1200 * time.Millisecond
)

func newSpamGuard() *spamGuard {
	return &spamGuard{
		seen:     map[string]time.Time{},
		lastCmd:  map[string]time.Time{},
		lastUser: map[chatUserKey]time.Time{},
	}
}

// allowUpdate reports whether this (chat, message) delivery is new.
func (g *spamGuard) allowUpdate(chatID int64, msgID int) bool {
	if g == nil || msgID <= 0 {
		return true
	}
	key := fmt.Sprintf("%d:%d", chatID, msgID)
	now := time.Now()

	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(now)
	if exp, ok := g.seen[key]; ok && exp.After(now) {
		return false
	}
	g.seen[key] = now.Add(seenTTL)
	return true
}

// allowCommand reports whether a command should be handled. Repeats from the
// same user in a chat, and machine-gun commands from one user, are dropped.
func (g *spamGuard) allowCommand(chatID, userID int64, name, args string) bool {
	if g == nil {
		return true
	}
	now := time.Now()
	cmdKey := fmt.Sprintf("%d:%d:%s:%s", chatID, userID, name, args)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(now)

	if exp, ok := g.lastCmd[cmdKey]; ok && now.Sub(exp) < dupCmdWindow {
		return false
	}
	if userID != 0 {
		userKey := chatUserKey{chatID: chatID, userID: userID}
		if last, ok := g.lastUser[userKey]; ok && now.Sub(last) < userCooldown {
			return false
		}
		g.lastUser[userKey] = now
	}
	g.lastCmd[cmdKey] = now
	return true
}

// allowCallback applies a short cooldown to inline button taps.
func (g *spamGuard) allowCallback(chatID, userID int64, data string) bool {
	if g == nil {
		return true
	}
	now := time.Now()
	key := fmt.Sprintf("cb:%d:%d:%s", chatID, userID, data)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.prune(now)
	if last, ok := g.lastCmd[key]; ok && now.Sub(last) < 2*time.Second {
		return false
	}
	g.lastCmd[key] = now
	return true
}

// prune drops expired entries so the maps stay small on long uptimes.
func (g *spamGuard) prune(now time.Time) {
	if len(g.seen) > 512 {
		for k, exp := range g.seen {
			if exp.Before(now) {
				delete(g.seen, k)
			}
		}
	}
	if len(g.lastCmd) > 512 {
		for k, last := range g.lastCmd {
			if now.Sub(last) > time.Minute {
				delete(g.lastCmd, k)
			}
		}
	}
	if len(g.lastUser) > 2048 {
		for k, last := range g.lastUser {
			if now.Sub(last) > time.Minute {
				delete(g.lastUser, k)
			}
		}
	}
}
