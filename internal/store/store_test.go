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
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"go.mongodb.org/mongo-driver/bson"
)

func TestMongoChatUpdateFieldsPersistsDisabledFlags(t *testing.T) {
	fields, err := mongoChatUpdateFields(Chat{
		Volume:    80,
		VolumeSet: true,
		AuthUsers: []int64{},
	})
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
	if fields["volume"] != 80 {
		t.Fatalf("volume field = %T(%v), want 80", fields["volume"], fields["volume"])
	}
	for _, key := range []string{"volume_set", "voice_call_id", "auth_users", "loop", "channel_play", "filter", "tracks_played"} {
		if _, ok := fields[key]; !ok {
			t.Errorf("Mongo update fields omitted zero-valued %q", key)
		}
	}
	if users, ok := fields["auth_users"].([]int64); !ok || users == nil || len(users) != 0 {
		t.Fatalf("auth_users = %#v, want an explicit empty array", fields["auth_users"])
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

func TestJSONStoreUpdateFailureDoesNotChangeCache(t *testing.T) {
	dir := t.TempDir()
	blockingParent := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blockingParent, []byte("block"), 0o600); err != nil {
		t.Fatal(err)
	}
	st := &jsonStore{
		path: filepath.Join(blockingParent, "chats.json"),
		log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		data: map[int64]Chat{42: {Volume: 80}},
	}
	if err := st.Update(42, func(chat *Chat) { chat.Volume = 20 }); err == nil {
		t.Fatal("Update succeeded with an invalid parent path")
	}
	if got := st.Get(42).Volume; got != 80 {
		t.Fatalf("cached volume after failed update = %d, want unchanged 80", got)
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
