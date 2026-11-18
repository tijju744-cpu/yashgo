package music

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/gotd/td/telegram/calls"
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
	return m.players[chatID]
}

// Players returns a snapshot of every tracked player.
func (m *Manager) Players() []*Player {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Player, 0, len(m.players))
	for _, p := range m.players {
		out = append(out, p)
	}
	return out
}

// Ensure returns a live player for the chat, joining the voice chat through
// join when needed.
func (m *Manager) Ensure(ctx context.Context, chat ChatInfo, join JoinFunc) (*Player, error) {
	if existing := m.Get(chat.ID); existing != nil && !existing.Closed() {
		return existing, nil
	}
	if chat.Call == nil {
		return nil, errors.New("no voice chat is active in this group")
	}

	gc, err := join(ctx)
	if err != nil {
		return nil, err
	}

	p := newPlayer(m.log, m.res, m.hooks, m.opts, chat, gc, func(pl *Player) {
		m.remove(chat.ID, pl)
	})

	m.mu.Lock()
	if existing, ok := m.players[chat.ID]; ok && !existing.Closed() {
		m.mu.Unlock()
		go func() {
			leaveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = gc.Leave(leaveCtx)
		}()
		return existing, nil
	}
	m.players[chat.ID] = p
	m.mu.Unlock()

	p.start()
	return p, nil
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
