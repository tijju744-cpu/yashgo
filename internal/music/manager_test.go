// Yash Go Music Bot
// File: internal/music/manager_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/gotd/td/telegram/calls"
	"github.com/gotd/td/tg"
)

type managerTestHooks struct{}

func (managerTestHooks) OnTrackStart(*Player, Track) {}
func (managerTestHooks) OnTrackReady(*Player, Track) {}
func (managerTestHooks) OnQueueEnd(*Player)          {}
func (managerTestHooks) OnError(*Player, error)      {}

func TestEnsureRejoinsWhenVoiceChatCallChanges(t *testing.T) {
	hooks := managerTestHooks{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	manager := NewManager(log, nil, Options{IdleTimeout: time.Hour}, hooks)
	firstCall := &tg.InputGroupCall{ID: 1, AccessHash: 11}
	first := newPlayer(log, nil, hooks, Options{}, ChatInfo{ID: 42, Call: firstCall}, &calls.GroupCall{}, nil)
	manager.players[42] = first

	same, err := manager.Ensure(context.Background(), ChatInfo{ID: 42, Call: &tg.InputGroupCall{ID: 1, AccessHash: 11}}, func(context.Context) (*calls.GroupCall, error) {
		t.Fatal("joined again for the same voice chat")
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if same != first {
		t.Fatal("Ensure replaced the player for the same voice chat")
	}

	secondCall := &tg.InputGroupCall{ID: 2, AccessHash: 22}
	joined := false
	second, err := manager.Ensure(context.Background(), ChatInfo{ID: 42, Call: secondCall}, func(context.Context) (*calls.GroupCall, error) {
		joined = true
		return &calls.GroupCall{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !joined {
		t.Fatal("Ensure did not join the restarted voice chat")
	}
	if second == first || second.Chat().Call.ID != secondCall.ID {
		t.Fatal("Ensure did not replace the stale player with the restarted call")
	}
	if !first.Closed() {
		t.Fatal("Ensure did not close the player for the previous call")
	}
	second.Close("test cleanup")
}
