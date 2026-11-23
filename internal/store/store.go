// Yash Go Music Bot
// File: internal/store/store.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Package store persists per-chat settings, registered chat IDs and owner sudo
// IDs either in MongoDB or in a JSON file.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gomusicbot/internal/config"
)

// Chat is the stored configuration of one chat.
type Chat struct {
	Volume          int    `json:"volume,omitempty" bson:"volume,omitempty"`
	VolumeSet       bool   `json:"volume_set,omitempty" bson:"volume_set,omitempty"`
	Stay247         bool   `json:"stay_247,omitempty" bson:"stay_247,omitempty"`
	AutoPlay        bool   `json:"auto_play,omitempty" bson:"auto_play,omitempty"`
	VoiceCallID     int64  `json:"voice_call_id,omitempty" bson:"voice_call_id,omitempty"`
	AutoPlayPending bool   `json:"auto_play_pending,omitempty" bson:"auto_play_pending,omitempty"`
	MoodEnabled     bool   `json:"mood_enabled,omitempty" bson:"mood_enabled,omitempty"`
	LogEnabled      bool   `json:"log_enabled,omitempty" bson:"log_enabled,omitempty"`
	Loop            string `json:"loop,omitempty" bson:"loop,omitempty"`
	PlayAdminOnly   bool   `json:"play_admin_only,omitempty" bson:"play_admin_only,omitempty"`
	// AuthUsers may use admin commands without group admin rights.
	AuthUsers []int64 `json:"auth_users,omitempty" bson:"auth_users,omitempty"`
	// Lang is the chat language tag (only "en" is supported today).
	Lang string `json:"lang,omitempty" bson:"lang,omitempty"`
	// ChannelPlay auto-streams from this channel when the queue is empty.
	ChannelPlay  string `json:"channel_play,omitempty" bson:"channel_play,omitempty"`
	Filter       string `json:"filter,omitempty" bson:"filter,omitempty"`
	TracksPlayed int    `json:"tracks_played,omitempty" bson:"tracks_played,omitempty"`
}

// Store is the settings backend.
type Store interface {
	Get(chatID int64) Chat
	Update(chatID int64, mutate func(*Chat)) error
	RegisterChat(chatID int64) error
	ChatIDs() []int64
	SudoIDs() []int64
	SetSudoIDs(ids []int64) error
	IncPlayed(chatID int64)
	Close(ctx context.Context) error
	// Name reports the active backend, used in logs.
	Name() string
}

func cloneChat(chat Chat) Chat {
	chat.AuthUsers = append([]int64(nil), chat.AuthUsers...)
	return chat
}

// Open picks MongoDB when MONGODB_URI is set, otherwise a JSON file.
func Open(cfg *config.Config, log *slog.Logger) (Store, error) {
	if log == nil {
		log = slog.Default()
	}
	if strings.TrimSpace(cfg.MongoURI) != "" {
		return newMongoStore(cfg.MongoURI, cfg.MongoDatabase, log)
	}
	return newJSONStore(cfg.DataFile, log)
}

// ── JSON backend ─────────────────────────────────────────────

type jsonStore struct {
	mu   sync.RWMutex
	path string
	log  *slog.Logger
	data map[int64]Chat
}

func newJSONStore(path string, log *slog.Logger) (*jsonStore, error) {
	s := &jsonStore{path: path, log: log, data: map[int64]Chat{}}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *jsonStore) Name() string { return "json:" + s.path }

func (s *jsonStore) load() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("store: read %s: %w", s.path, err)
	}
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return fmt.Errorf("store: parse %s: %w", s.path, err)
	}
	if s.data == nil {
		s.data = map[int64]Chat{}
	}
	return nil
}

func (s *jsonStore) Get(chatID int64) Chat {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneChat(s.data[chatID])
}

func (s *jsonStore) ChatIDs() []int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]int64, 0, len(s.data))
	for id := range s.data {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *jsonStore) RegisterChat(chatID int64) error {
	if chatID == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.data[chatID]; exists {
		return nil
	}
	s.data[chatID] = Chat{}
	if err := s.saveLocked(); err != nil {
		delete(s.data, chatID)
		return err
	}
	return nil
}

func (s *jsonStore) SudoIDs() []int64 {
	// Chat ID 0 is reserved for bot-wide settings such as the sudo list.
	return append([]int64(nil), s.Get(0).AuthUsers...)
}

func (s *jsonStore) SetSudoIDs(ids []int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, existed := s.data[0]
	chat := old
	chat.AuthUsers = append([]int64(nil), ids...)
	s.data[0] = chat
	if err := s.saveLocked(); err != nil {
		if existed {
			s.data[0] = old
		} else {
			delete(s.data, 0)
		}
		return err
	}
	return nil
}

func (s *jsonStore) Update(chatID int64, mutate func(*Chat)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, existed := s.data[chatID]
	old = cloneChat(old)
	chat := cloneChat(s.data[chatID])
	mutate(&chat)
	if s.data == nil {
		s.data = map[int64]Chat{}
	}
	s.data[chatID] = cloneChat(chat)
	if err := s.saveLocked(); err != nil {
		if existed {
			s.data[chatID] = old
		} else {
			delete(s.data, chatID)
		}
		return err
	}
	return nil
}

func (s *jsonStore) IncPlayed(chatID int64) {
	if err := s.Update(chatID, func(c *Chat) { c.TracksPlayed++ }); err != nil && s.log != nil {
		s.log.Warn("could not persist play counter", "err", err)
	}
}

func (s *jsonStore) Close(context.Context) error { return nil }

func (s *jsonStore) saveLocked() error {
	if dir := filepath.Dir(s.path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("store: mkdir: %w", err)
		}
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("store: encode: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("store: write: %w", err)
	}
	return os.Rename(tmp, s.path)
}
