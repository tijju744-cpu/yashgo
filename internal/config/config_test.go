// Yash Go Music Bot
// File: internal/config/config_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package config

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestEnvStringListSplitsAndTrimsValues(t *testing.T) {
	t.Setenv("START_IMAGES", " https://one.example/a.jpg, ,https://two.example/b.jpg ")
	got := envStringList("START_IMAGES", []string{"fallback"})
	want := []string{"https://one.example/a.jpg", "https://two.example/b.jpg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("image URLs = %#v, want %#v", got, want)
	}
}

func TestAssistantEnvAliases(t *testing.T) {
	t.Setenv("API_ID", "24168862")
	t.Setenv("TG_APP_ID", "999")
	t.Setenv("API_HASH", "api-hash")
	t.Setenv("TG_APP_HASH", "legacy-hash")
	t.Setenv("TOKEN", "bot-token")
	t.Setenv("STRING1", "")
	t.Setenv("STRING2", "second-session")
	t.Setenv("STRING3", "third-session")
	t.Setenv("ASSISTANT_SESSION", "")
	t.Setenv("STRING_SESSION", "")
	t.Setenv("TG_SESSION", "")
	t.Setenv("MONGO_URI", "mongodb://localhost")
	t.Setenv("DB_NAME", "MusicBot")
	t.Setenv("DOWNLOADS_DIR", "audio-cache")
	t.Setenv("AUDIO_BITRATE", "128000")
	t.Setenv("SONG_DURATION_LIMIT", "3600")
	t.Setenv("ENABLE_VPLAY", "true")
	t.Setenv("OWNER_ID", "")

	if got := envIntAliases(0, "API_ID", "TG_APP_ID"); got != 24168862 {
		t.Fatalf("API_ID alias = %d, want 24168862", got)
	}
	if got := envStringAliases("", "API_HASH", "TG_APP_HASH"); got != "api-hash" {
		t.Fatalf("API_HASH alias = %q", got)
	}
	if got := envStringAliases("", "TOKEN", "BOT_TOKEN"); got != "bot-token" {
		t.Fatalf("TOKEN alias = %q", got)
	}
	if got := assistantSessionFromEnv(); got != "second-session" {
		t.Fatalf("assistant session = %q, want first non-empty STRINGn", got)
	}
	if got := envStringAliases("", "MONGO_URI", "MONGODB_URI"); got != "mongodb://localhost" {
		t.Fatalf("MONGO_URI alias = %q", got)
	}
	if got := envInt64Aliases(0, "OWNER_ID"); got != 0 {
		t.Fatalf("empty OWNER_ID = %d, want 0", got)
	}
	if got := envBoolAliases(false, "ENABLE_VPLAY"); !got {
		t.Fatal("ENABLE_VPLAY was not parsed")
	}
}

func TestLoadRequiresAPIIDEvenWithSession(t *testing.T) {
	setSessionConfigEnv(t, "pyrogram-session", "api-hash")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "API_ID") {
		t.Fatalf("Load error = %v, want API_ID requirement", err)
	}
}

func TestLoadStillRequiresAPIHashWithSession(t *testing.T) {
	setSessionConfigEnv(t, "pyrogram-session", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "API_HASH") {
		t.Fatalf("Load error = %v, want API_HASH requirement", err)
	}
}

func TestLoadDefaultsMongoDatabaseToLowercase(t *testing.T) {
	setSessionConfigEnv(t, "pyrogram-session", "api-hash")
	t.Setenv("API_ID", "123")
	t.Setenv("DB_NAME", "")
	t.Setenv("MONGODB_DB", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.MongoDatabase != "musicbot" {
		t.Fatalf("MongoDatabase = %q, want musicbot", cfg.MongoDatabase)
	}
}

func setSessionConfigEnv(t *testing.T, session, apiHash string) {
	t.Helper()
	t.Setenv("API_ID", "")
	t.Setenv("TG_APP_ID", "")
	t.Setenv("API_HASH", apiHash)
	t.Setenv("TG_APP_HASH", "")
	t.Setenv("ASSISTANT_SESSION", session)
	t.Setenv("STRING_SESSION", "")
	t.Setenv("TG_SESSION", "")
	for i := 1; i <= 10; i++ {
		t.Setenv("STRING"+strconv.Itoa(i), "")
	}
}
