// Yash Go Music Bot
// File: internal/telegram/handlers_owner_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"gomusicbot/internal/config"
	"gomusicbot/internal/store"
)

func TestIsOwnerIDAllowsConfiguredOwnerAndSudosOnly(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	if err := st.SetSudoIDs([]int64{1234}); err != nil {
		t.Fatalf("set sudo IDs: %v", err)
	}
	bot := &Bot{cfg: &config.Config{OwnerID: 8488050150}, store: st}
	for _, id := range []int64{8488050150, 1234} {
		if !bot.isOwnerID(id) {
			t.Errorf("isOwnerID(%d) = false, want true", id)
		}
	}
	if bot.isOwnerID(9876) {
		t.Error("unlisted user was authorized as owner or sudo")
	}
}
