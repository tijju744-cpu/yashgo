// Yash Go Music Bot
// File: internal/music/manager.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/gotd/td/telegram/calls"
	"github.com/gotd/td/tg"
)

// JoinFunc joins the group call of a chat, returning the live call handle.
type JoinFunc func(ctx context.Context) (*calls.GroupCall, error)

// Manager owns one Player per chat.
type Manager struct {
	log   *slog.Logger
	res   Resolver
	opts  Options
	hooks Hooks
	start time.Time

	mu      sync.Mutex
	players map[int64]*Player
}

// NewManager creates the player manager.
func NewManager(log *slog.Logger, res Resolver, opts Options, hooks Hooks) *Manager {
	return &Manager{
		log:     log,
		res:     res,
		opts:    opts,
		hooks:   hooks,
		start:   time.Now(),
		players: map[int64]*Player{},
	}
}

// Get returns the player of a chat, if it has one.
func (m *Manager) Get(chatID int64) *Player {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.players[chatID]
	if p != nil && p.ChatID() != chatID {
		if m.log != nil {
			m.log.Error("refusing player mapped to a different chat", "requested_chat", chatID, "player_chat", p.ChatID())
		}
		delete(m.players, chatID)
		return nil
	}
	return p
}

// Players returns a snapshot of every tracked player.
func (m *Manager) Players() []*Player {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Player, 0, len(m.players))
	for chatID, p := range m.players {
		if p == nil {
			if m.log != nil {
				m.log.Error("skipping nil player mapping", "mapped_chat", chatID)
			}
			continue
		}
		if p.ChatID() != chatID {
			if m.log != nil {
				m.log.Error("skipping player mapped to a different chat", "mapped_chat", chatID, "player_chat", p.ChatID())
			}
			continue
		}
		out = append(out, p)
	}
	return out
}

// Ensure returns a live player for the chat, joining the voice chat through
// join when needed.
func (m *Manager) Ensure(ctx context.Context, chat ChatInfo, join JoinFunc) (*Player, error) {
	if chat.Call == nil {
		return nil, errors.New("no voice chat is active in this group")
	}

	m.mu.Lock()
	existing := m.players[chat.ID]
	if existing != nil && existing.ChatID() != chat.ID {
		if m.log != nil {
			m.log.Error("discarding invalid player mapping", "requested_chat", chat.ID, "player_chat", existing.ChatID())
		}
		delete(m.players, chat.ID)
		existing = nil
	}
	if existing != nil && !existing.Closed() && sameGroupCall(existing.Chat().Call, chat.Call) {
		m.mu.Unlock()
		return existing, nil
	}
	if existing != nil {
		delete(m.players, chat.ID)
	}
	m.mu.Unlock()
	if existing != nil {
		existing.Close("voice chat changed")
	}

	gc, err := join(ctx)
	if err != nil {
		return nil, err
	}

	p := newPlayer(m.log, m.res, m.hooks, m.opts, chat, gc, func(pl *Player) {
		m.remove(chat.ID, pl)
	})

	m.mu.Lock()
	existing = m.players[chat.ID]
	if existing != nil && existing.ChatID() != chat.ID {
		if m.log != nil {
			m.log.Error("discarding invalid player mapping", "requested_chat", chat.ID, "player_chat", existing.ChatID())
		}
		delete(m.players, chat.ID)
		existing = nil
	}
	if existing != nil && !existing.Closed() {
		if sameGroupCall(existing.Chat().Call, chat.Call) {
			m.mu.Unlock()
			go func() {
				leaveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = gc.Leave(leaveCtx)
			}()
			return existing, nil
		}
		delete(m.players, chat.ID)
	}
	m.players[chat.ID] = p
	m.mu.Unlock()
	if existing != nil {
		existing.Close("voice chat changed")
	}

	p.start()
	return p, nil
}

func sameGroupCall(a, b *tg.InputGroupCall) bool {
	return a != nil && b != nil && a.ID == b.ID && a.AccessHash == b.AccessHash
}

func (m *Manager) remove(chatID int64, p *Player) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current, ok := m.players[chatID]; ok && current == p {
		delete(m.players, chatID)
	}
}

// Leave closes the player of a chat.
func (m *Manager) Leave(chatID int64, reason string) bool {
	p := m.Get(chatID)
	if p == nil {
		return false
	}
	p.Close(reason)
	return true
}

// Shutdown closes every player.
func (m *Manager) Shutdown() {
	for _, p := range m.Players() {
		p.Close("shutdown")
	}
}

// Stats returns the number of active players and queued tracks.
func (m *Manager) Stats() (active, queued int) {
	for _, p := range m.Players() {
		if p.Closed() {
			continue
		}
		active++
		queued += p.QueueLength()
	}
	return active, queued
}

// Uptime returns how long the manager has been running.
func (m *Manager) Uptime() time.Duration { return time.Since(m.start) }
