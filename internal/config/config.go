// Yash Go Music Bot
// File: internal/config/config.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Package config loads and validates the bot configuration from the
// environment, optionally seeded from a .env file.
package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultVolume      = 80
	defaultMaxQueue    = 200
	defaultSearchCount = 5
)

// Config holds every tunable of the bot.
type Config struct {
	AppID       int
	AppHash     string
	BotToken    string
	Phone       string
	Password    string
	AuthCode    string
	SessionFile string
	// BotSessionFile stores the bot account auth key so restarts never repeat
	// auth.importBotAuthorization (Telegram FLOOD_WAITs that).
	BotSessionFile string
	// AssistantSession is a Telethon-style string session for the account that
	// joins voice chats. Optional when a session file already exists.
	AssistantSession string

	MongoURI      string
	MongoDatabase string

	Prefix  string
	OwnerID int64
	Admins  []int64
	LogChat string
	// LofiURL is what /lofi plays by default (a 24/7 lofi radio stream).
	LofiURL string
	// OwnerURL / SupportURL are the links behind the /start buttons.
	OwnerURL   string
	SupportURL string
	// StartImages are candidate photos for the /start card.
	StartImages []string
	// JoinChat is an optional chat id the assistant joins on startup, so the
	// bot can enter the voice chat without a /join command.
	JoinChat         int64
	DataFile         string
	DefaultVolume    int
	MaxQueueSize     int
	SearchResults    int
	IdleTimeout      time.Duration
	FFmpegPath       string
	YTDLPPath        string
	YTDLPCookiesFile string
	LogLevel         string
	LogFile          string
}

// Load reads .env (when present) and then the process environment.
func Load() (*Config, error) {
	if err := LoadEnvFile(".env"); err != nil {
		return nil, err
	}

	cfg := &Config{
		AppID:            envInt("TG_APP_ID", 0),
		AppHash:          strings.TrimSpace(os.Getenv("TG_APP_HASH")),
		BotToken:         strings.TrimSpace(os.Getenv("BOT_TOKEN")),
		Phone:            strings.TrimSpace(os.Getenv("TG_PHONE")),
		Password:         os.Getenv("TG_PASSWORD"),
		AuthCode:         strings.TrimSpace(os.Getenv("TG_AUTH_CODE")),
		SessionFile:      envString("SESSION_FILE", "session.json"),
		BotSessionFile:   envString("BOT_SESSION_FILE", "bot-session.json"),
		AssistantSession: firstNonEmpty(os.Getenv("ASSISTANT_SESSION"), os.Getenv("STRING_SESSION"), os.Getenv("TG_SESSION")),
		MongoURI:         strings.TrimSpace(os.Getenv("MONGODB_URI")),
		MongoDatabase:    envString("MONGODB_DB", "musicbot"),
		Prefix:           envString("COMMAND_PREFIX", "/"),
		OwnerID:          envInt64("OWNER_ID", 8488050150),
		Admins:           envIntList("ADMINS"),
		LogChat:          strings.TrimSpace(os.Getenv("LOG_CHAT")),
		LofiURL:          envString("LOFI_URL", "https://www.youtube.com/@LofiGirl/live"),
		OwnerURL:         strings.TrimSpace(os.Getenv("OWNER_URL")),
		StartImages: envStringList("START_IMAGES", []string{
			"https://files.catbox.moe/mwestf.jpg",
			"https://files.catbox.moe/otm7gm.jpg",
		}),
		SupportURL:       strings.TrimSpace(os.Getenv("SUPPORT_URL")),
		JoinChat:         envInt64("JOIN_CHAT", 0),
		DataFile:         envString("DATA_FILE", "data/chats.json"),
		DefaultVolume:    envInt("DEFAULT_VOLUME", defaultVolume),
		MaxQueueSize:     envInt("MAX_QUEUE_SIZE", defaultMaxQueue),
		SearchResults:    envInt("SEARCH_RESULTS", defaultSearchCount),
		IdleTimeout:      envDuration("IDLE_TIMEOUT", 5*time.Minute),
		FFmpegPath:       envString("FFMPEG_PATH", "ffmpeg"),
		YTDLPPath:        envString("YTDLP_PATH", "yt-dlp"),
		YTDLPCookiesFile: envString("YTDLP_COOKIES_FILE", ""),
		LogLevel:         envString("LOG_LEVEL", "info"),
		LogFile:          envString("LOG_FILE", "logs/bot.log"),
	}

	if cfg.AppID == 0 || cfg.AppHash == "" {
		return nil, fmt.Errorf("TG_APP_ID / TG_APP_HASH are empty: create an app at https://my.telegram.org/apps")
	}
	if len(cfg.Prefix) != 1 {
		cfg.Prefix = "/"
	}
	if cfg.DefaultVolume < 0 || cfg.DefaultVolume > 200 {
		cfg.DefaultVolume = defaultVolume
	}
	if cfg.MaxQueueSize <= 0 {
		cfg.MaxQueueSize = defaultMaxQueue
	}
	if cfg.SearchResults <= 0 || cfg.SearchResults > 25 {
		cfg.SearchResults = defaultSearchCount
	}
	if cfg.IdleTimeout < 0 {
		cfg.IdleTimeout = 0
	}
	return cfg, nil
}

// LoadEnvFile parses a simple KEY=VALUE file without overwriting variables
// that already exist in the process environment.
func envInt64(key string, def int64) int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(os.Getenv(key)), 10, 64)
	if err != nil {
		return def
	}
	return v
}

func LoadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("config: open %s: %w", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if len(value) >= 2 {
			first, last := value[0], value[len(value)-1]
			if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
				value = value[1 : len(value)-1]
			}
		}
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, value)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	return nil
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envStringList(key string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return append([]string(nil), fallback...)
	}
	var values []string
	for _, value := range strings.Split(raw, ",") {
		if value = strings.TrimSpace(value); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return append([]string(nil), fallback...)
	}
	return values
}

func envInt(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return fallback
	}
	return v
}

func envIntList(key string) []int64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		v, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
