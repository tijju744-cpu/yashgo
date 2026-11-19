// Yash Go Music Bot
// File: internal/store/store_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package store

import (
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestMongoChatUpdateFieldsPersistsDisabledFlags(t *testing.T) {
	fields, err := mongoChatUpdateFields(Chat{Volume: 80})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"stay_247",
		"auto_play",
		"auto_play_pending",
		"mood_enabled",
		"log_enabled",
		"play_admin_only",
	} {
		value, ok := fields[key]
		if !ok {
			t.Errorf("Mongo update fields omitted %q", key)
			continue
		}
		if value != false {
			t.Errorf("Mongo update field %q = %v, want false", key, value)
		}
	}
	if fields["volume"] != int32(80) {
		t.Fatalf("volume field = %v, want 80", fields["volume"])
	}

	raw, err := bson.Marshal(fields)
	if err != nil {
		t.Fatalf("marshal update fields: %v", err)
	}
	var decoded bson.M
	if err := bson.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal update fields: %v", err)
	}
	if decoded["play_admin_only"] != false {
		t.Fatalf("decoded play_admin_only = %v, want false", decoded["play_admin_only"])
	}
}

func TestJSONStoreRegistersChatsAndPersistsSudoIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chats.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := newJSONStore(path, log)
	if err != nil {
		t.Fatalf("newJSONStore: %v", err)
	}
	for _, id := range []int64{-200, 300, -100} {
		if err := st.RegisterChat(id); err != nil {
			t.Fatalf("RegisterChat(%d): %v", id, err)
		}
	}
	if err := st.RegisterChat(0); err != nil {
		t.Fatalf("RegisterChat(0): %v", err)
	}
	wantChats := []int64{-200, -100, 300}
	if got := st.ChatIDs(); !reflect.DeepEqual(got, wantChats) {
		t.Fatalf("ChatIDs() = %v, want %v", got, wantChats)
	}
	wantSudos := []int64{123, 456}
	if err := st.SetSudoIDs(wantSudos); err != nil {
		t.Fatalf("SetSudoIDs: %v", err)
	}

	reloaded, err := newJSONStore(path, log)
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	if got := reloaded.SudoIDs(); !reflect.DeepEqual(got, wantSudos) {
		t.Fatalf("SudoIDs() = %v, want %v", got, wantSudos)
	}
	if got := reloaded.ChatIDs(); !reflect.DeepEqual(got, wantChats) {
		t.Fatalf("reloaded ChatIDs() = %v, want %v", got, wantChats)
	}
}
