// Yash Go Music Bot
// File: internal/telegram/bot.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Package telegram wires the gotd MTProto clients to the music player.
//
// Two accounts can be used:
//   - the assistant (user account) that joins voice chats and streams audio,
//   - an optional bot account (BOT_TOKEN) that answers commands.
//
// When no BOT_TOKEN is configured the assistant itself answers commands.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/calls"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"

	"gomusicbot/internal/config"
	"gomusicbot/internal/music"
	"gomusicbot/internal/presentation"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
)

// Bot is the running assistant/bot pair.
type Bot struct {
	cfg     *config.Config
	log     *slog.Logger
	store   store.Store
	yt      *ytdl.Client
	manager *music.Manager

	assistantClient     *telegram.Client
	assistantDispatcher tg.UpdateDispatcher
	cmdDispatcher       tg.UpdateDispatcher

	// modeMu guards botClient, which is cleared when the bot token is invalid
	// and we fall back to assistant-only (userbot) mode.
	modeMu    sync.RWMutex
	botClient *telegram.Client

	apiMu        sync.RWMutex
	assistantAPI *tg.Client
	cmdAPI       *tg.Client

	selfMu   sync.RWMutex
	selfUser *tg.User
	selfBot  *tg.User

	peerMu sync.RWMutex
	peers  map[int64]*tg.Channel

	startedAt atomic.Int64

	logMu   sync.Mutex
	logPeer tg.InputPeerClass
	logAPI  *logAPISender
	// apiSender is the HTTP Bot API fallback for replies.
	apiSender *botAPISender
	// spam drops replayed updates and repeated commands.
	spam *spamGuard

	// adminMu guards adminCache, the per-chat admin list fetched from the Bot API.
	adminMu    sync.RWMutex
	adminCache map[int64]adminCacheEntry

	playRequestMu      sync.Mutex
	playRequestCond    *sync.Cond
	pendingPlayRequest map[int64]int

	runMu            sync.Mutex
	runCancel        context.CancelFunc
	restartRequested atomic.Bool

	broadcastMu     sync.Mutex
	broadcasting    bool
	broadcastCancel context.CancelFunc

	lastTrackMu  sync.RWMutex
	lastTrack    map[int64]music.Track
	recentTracks map[int64][]autoplayHistoryEntry

	profileAudioMu    sync.Mutex
	profileAudioCache map[int64]profileAudioCacheEntry

	startImageMu   sync.Mutex
	lastStartImage string

	presentationMu sync.Mutex
	presentations  map[int64]*videoPresentationRun

	queueCardMu sync.Mutex
	queueCards  map[queueCardKey]queueCardState

	closeOnce sync.Once
}

func (b *Bot) commandAPI() *tg.Client {
	b.apiMu.RLock()
	defer b.apiMu.RUnlock()
	return b.cmdAPI
}

func (b *Bot) assistantAPIClient() *tg.Client {
	b.apiMu.RLock()
	defer b.apiMu.RUnlock()
	return b.assistantAPI
}

// logChannelHint names the account that must be added to LOG_CHAT.
func (b *Bot) logChannelHint() string {
	if bot := b.botSelf(); bot != nil && bot.Username != "" {
		return bot.Username
	}
	if user := b.assistantSelf(); user != nil && user.Username != "" {
		return user.Username
	}
	return "the bot"
}

func (b *Bot) botSelf() *tg.User {
	b.selfMu.RLock()
	defer b.selfMu.RUnlock()
	return b.selfBot
}

func (b *Bot) assistantSelf() *tg.User {
	b.selfMu.RLock()
	defer b.selfMu.RUnlock()
	return b.selfUser
}

func (b *Bot) commandSelf() *tg.User {
	b.selfMu.RLock()
	defer b.selfMu.RUnlock()
	if b.selfBot != nil {
		return b.selfBot
	}
	return b.selfUser
}

func (b *Bot) resolveLogPeer(ctx context.Context) {
	api := b.commandAPI()
	raw := strings.TrimSpace(b.cfg.LogChat)
	if api == nil || raw == "" {
		return
	}
	resolveCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	if strings.EqualFold(raw, "me") || strings.EqualFold(raw, "self") {
		b.setLogPeer(&tg.InputPeerSelf{})
		return
	}

	if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if b.resolveNumericLogPeer(id) {
			b.log.Info("log chat resolved", "id", id)
			return
		}
		b.peerMu.RLock()
		known := make([]int64, 0, len(b.peers))
		for channelID := range b.peers {
			known = append(known, channelID)
		}
		b.peerMu.RUnlock()
		if b.logAPI != nil {
			b.log.Info("LOG_CHAT goes through the HTTP Bot API (no MTProto access hash needed)", "value", raw, "known_channels", known)
		} else {
			b.log.Warn("LOG_CHAT numeric id is not visible to the bot/assistant yet; add @"+b.logChannelHint()+" to that channel as admin and restart",
				"value", raw, "known_channels", known)
		}
		return
	}

	resolved, err := api.ContactsResolveUsername(resolveCtx, &tg.ContactsResolveUsernameRequest{
		Username: strings.TrimPrefix(raw, "@"),
	})
	if err != nil {
		b.log.Warn("could not resolve LOG_CHAT", "value", raw, "err", err)
		return
	}
	for _, chat := range resolved.Chats {
		if channel, ok := chat.(*tg.Channel); ok {
			b.setLogPeer(&tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash})
			return
		}
	}
	for _, user := range resolved.Users {
		if u, ok := user.(*tg.User); ok {
			b.setLogPeer(&tg.InputPeerUser{UserID: u.ID, AccessHash: u.AccessHash})
			return
		}
	}
	b.log.Warn("LOG_CHAT did not resolve to a chat", "value", raw)
}

// resolveNumericLogPeer maps a numeric chat id (-100… channel, -… basic group)
// to an input peer using the cached dialogs.
func (b *Bot) resolveNumericLogPeer(id int64) bool {
	if id >= 0 {
		return false
	}
	if id <= -1000000000000 {
		channelID := -id - 1000000000000
		b.peerMu.RLock()
		channel := b.peers[channelID]
		b.peerMu.RUnlock()
		if channel == nil || channel.AccessHash == 0 {
			return false
		}
		b.setLogPeer(&tg.InputPeerChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash})
		return true
	}
	b.setLogPeer(&tg.InputPeerChat{ChatID: -id})
	return true
}

func (b *Bot) setLogPeer(peer tg.InputPeerClass) {
	b.logMu.Lock()
	b.logPeer = peer
	b.logMu.Unlock()
}

func (b *Bot) getLogPeer() tg.InputPeerClass {
	b.logMu.Lock()
	defer b.logMu.Unlock()
	return b.logPeer
}

// ── updates ─────────────────────────────────────────────────

// onAssistantMessage caches peers and chat IDs, and handles commands when no
// bot account is configured.
func (b *Bot) onAssistantMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
	b.cacheEntities(e)
	if service, ok := u.Message.(*tg.MessageService); ok {
		if !b.hasBot() {
			b.auditBotAdded(e, service)
		}
		return nil
	}
	m, ok := u.Message.(*tg.Message)
	if !ok {
		return nil
	}
	b.registerChat(m.PeerID)
	if b.hasBot() {
		return nil
	}
	return b.handleMessage(ctx, e, m)
}

func (b *Bot) onAssistantChannelMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
	b.cacheEntities(e)
	if service, ok := u.Message.(*tg.MessageService); ok {
		if !b.hasBot() {
			b.auditBotAdded(e, service)
		}
		return nil
	}
	m, ok := u.Message.(*tg.Message)
	if !ok {
		return nil
	}
	b.registerChat(m.PeerID)
	if b.hasBot() {
		return nil
	}
	return b.handleMessage(ctx, e, m)
}

func (b *Bot) onAssistantGroupCall(_ context.Context, e tg.Entities, update *tg.UpdateGroupCall) error {
	if update == nil || update.GetLiveStory() {
		return nil
	}
	b.cacheEntities(e)
	peer, ok := update.GetPeer()
	if !ok {
		return nil
	}
	chatID := chatIDOf(peer)
	if chatID == 0 {
		return nil
	}

	switch call := update.GetCall().(type) {
	case *tg.GroupCall:
		if call.ID == 0 {
			return nil
		}
		if player := b.manager.Get(chatID); player != nil {
			currentCall := player.Chat().Call
			if currentCall == nil || currentCall.ID != call.ID || currentCall.AccessHash != call.AccessHash {
				b.manager.Leave(chatID, "voice chat restarted")
				b.stopVideoPresentation(chatID)
			}
		}

		settings := b.store.Get(chatID)
		if settings.VoiceCallID == call.ID && !settings.AutoPlayPending {
			return nil
		}
		reset := false
		if err := b.store.Update(chatID, func(chat *store.Chat) {
			reset = updateVoiceCallSession(chat, call.ID)
		}); err != nil {
			return fmt.Errorf("update voice-call settings for chat %d: %w", chatID, err)
		}
		if reset {
			b.log.Info("playback settings reset after voice chat restart", "chat", chatID, "call", call.ID)
		}
	case *tg.GroupCallDiscarded:
		if call.ID == 0 {
			return nil
		}
		if player := b.manager.Get(chatID); player != nil {
			currentCall := player.Chat().Call
			if currentCall != nil && currentCall.ID == call.ID {
				b.manager.Leave(chatID, "voice chat ended")
				b.stopVideoPresentation(chatID)
			}
		}
		settings := b.store.Get(chatID)
		if settings.VoiceCallID != call.ID {
			return nil
		}
		reset := false
		if err := b.store.Update(chatID, func(chat *store.Chat) {
			reset = endVoiceCallSession(chat, call.ID)
		}); err != nil {
			return fmt.Errorf("clear voice-call settings for chat %d: %w", chatID, err)
		}
		if reset {
			b.log.Info("playback settings reset after voice chat ended", "chat", chatID, "call", call.ID)
		}
	}
	return nil
}

func (b *Bot) onCommandMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
	if service, ok := u.Message.(*tg.MessageService); ok {
		b.auditBotAdded(e, service)
		return nil
	}
	m, ok := u.Message.(*tg.Message)
	if !ok {
		return nil
	}
	b.log.Debug("bot private update", "peer", fmt.Sprintf("%T", m.PeerID), "from", userIDOf(m.FromID))
	return b.handleMessage(ctx, e, m)
}

func (b *Bot) onCommandChannelMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
	if service, ok := u.Message.(*tg.MessageService); ok {
		b.auditBotAdded(e, service)
		return nil
	}
	m, ok := u.Message.(*tg.Message)
	if !ok {
		return nil
	}
	return b.handleMessage(ctx, e, m)
}

func (b *Bot) cacheEntities(e tg.Entities) {
	if len(e.Channels) == 0 {
		return
	}
	b.peerMu.Lock()
	for _, channel := range e.Channels {
		if channel != nil && channel.AccessHash != 0 {
			b.peers[channel.ID] = channel
		}
	}
	b.peerMu.Unlock()
	b.tryResolveNumericLogChat()
}

func (b *Bot) cacheChats(chats []tg.ChatClass) {
	b.peerMu.Lock()
	defer b.peerMu.Unlock()
	for _, chat := range chats {
		if channel, ok := chat.(*tg.Channel); ok && channel.AccessHash != 0 {
			b.peers[channel.ID] = channel
		}
	}
}

// loadDialogs fills the peer cache (assistant and bot) so private groups can be
// resolved without waiting for a new message.
func (b *Bot) loadDialogs(ctx context.Context) {
	// Bots cannot list dialogs (BOT_METHOD_INVALID); their peers arrive via updates.
	if api := b.assistantAPIClient(); api != nil {
		b.loadDialogsFrom(ctx, api, "assistant")
	}

	b.peerMu.RLock()
	count := len(b.peers)
	b.peerMu.RUnlock()
	b.log.Info("chat cache ready", "chats", count)
}

func (b *Bot) loadDialogsFrom(ctx context.Context, api *tg.Client, who string) {
	loadCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Folder 0 is the main list, folder 1 the archive; both must be cached so
	// the assistant can resolve groups it has not opened recently.
	for _, folder := range []int{0, 1} {
		req := &tg.MessagesGetDialogsRequest{
			Limit:      200,
			OffsetPeer: &tg.InputPeerEmpty{},
		}
		if folder != 0 {
			req.SetFolderID(folder)
		}
		resp, err := api.MessagesGetDialogs(loadCtx, req)
		if err != nil {
			b.log.Warn("could not load dialogs", "account", who, "folder", folder, "err", err)
			continue
		}

		switch d := resp.(type) {
		case *tg.MessagesDialogs:
			b.cacheChats(d.Chats)
		case *tg.MessagesDialogsSlice:
			b.cacheChats(d.Chats)
		case *tg.MessagesDialogsNotModified:
			// nothing to cache
		}
	}
}

// watchLogPeer retries LOG_CHAT resolution: a numeric channel id only becomes
// usable after the account is added to that channel. When it works, the bot
// pings the channel once so the operator sees the logger is live.
func (b *Bot) watchLogPeer(ctx context.Context) {
	if strings.TrimSpace(b.cfg.LogChat) == "" || b.getLogPeer() != nil {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			b.tryResolveNumericLogChat()
			if b.getLogPeer() != nil {
				b.log.Info("logging to LOG_CHAT over MTProto", "chat", b.cfg.LogChat)
				return
			}
		}
	}
}

// tryResolveNumericLogChat fills the audit log peer once its channel shows up in
// the cache, without any extra RPC.
func (b *Bot) tryResolveNumericLogChat() {
	if b.getLogPeer() != nil {
		return
	}
	raw := strings.TrimSpace(b.cfg.LogChat)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return
	}
	if b.resolveNumericLogPeer(id) {
		b.log.Info("log chat resolved", "id", id)
	}
}

func (b *Bot) handleMessage(ctx context.Context, e tg.Entities, m *tg.Message) error {
	self := b.commandSelf()
	if self == nil || m == nil {
		return nil
	}
	fromID := userIDOf(m.FromID)
	if fromID == 0 {
		// Telegram omits from_id in a bot's private chats; the peer is the user.
		if p, ok := m.PeerID.(*tg.PeerUser); ok {
			fromID = p.UserID
		}
	}
	if fromID == 0 || fromID == self.ID {
		return nil
	}
	if user, ok := e.Users[fromID]; ok && user != nil && user.Bot {
		return nil
	}
	b.registerChat(m.PeerID)

	name, args, ok := b.parseCommand(m.Message)
	if !ok {
		return nil
	}
	if !b.spam.allowUpdate(chatIDOf(m.PeerID), m.ID) {
		b.log.Debug("dropping replayed update", "chat", chatIDOf(m.PeerID), "msg", m.ID)
		return nil
	}
	if !b.spam.allowCommand(chatIDOf(m.PeerID), fromID, name, args) {
		b.log.Debug("ignoring repeated command", "chat", chatIDOf(m.PeerID), "user", fromID, "command", name)
		return nil
	}

	peer, err := inputPeer(e, m.PeerID)
	if err != nil {
		b.log.Debug("skipping command without peer", "err", err)
		return nil
	}

	c := &cmdCtx{
		ctx:      ctx,
		entities: e,
		msg:      m,
		peer:     peer,
		userID:   fromID,
		chatID:   chatIDOf(m.PeerID),
		replyTo:  m.ID,
	}
	if user, ok := e.Users[fromID]; ok && user != nil {
		c.userName = strings.TrimSpace(user.FirstName + " " + user.LastName)
		if c.userName == "" {
			c.userName = user.Username
		}
	}

	b.log.Info("command", "chat", c.chatID, "user", c.userID, "command", name, "args", args)
	b.dispatch(c, name, args)
	return nil
}

func (b *Bot) registerChat(peer tg.PeerClass) {
	if err := b.store.RegisterChat(chatIDOf(peer)); err != nil {
		b.log.Warn("could not register chat for owner broadcast", "chat", chatIDOf(peer), "err", err)
	}
}

// cmdCtx carries everything a command handler needs.
type cmdCtx struct {
	ctx      context.Context
	entities tg.Entities
	msg      *tg.Message
	peer     tg.InputPeerClass
	userID   int64
	userName string
	chatID   int64
	replyTo  int
}

func (b *Bot) say(c *cmdCtx, text string) {
	b.reply(c.ctx, c.peer, c.replyTo, text)
}

// notify sends an unsolicited message without blocking the caller.
func (b *Bot) notify(peer tg.InputPeerClass, text string) {
	if peer == nil || b.commandAPI() == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		b.reply(ctx, peer, 0, text)
	}()
}

// audit posts an event to the configured log chats.
func (b *Bot) audit(chatID int64, text string) {
	line := fmt.Sprintf("[%s] %s", time.Now().Format("2006-01-02 15:04:05"), text)
	if b.store.Get(chatID).LogEnabled {
		if p := b.manager.Get(chatID); p != nil {
			b.notify(p.Chat().Peer, "📝 "+line)
		}
	}
	if peer := b.getLogPeer(); peer != nil {
		b.notify(peer, line)
	} else if b.logAPI != nil {
		b.logAPI.Send(context.Background(), line)
	}
}

func (b *Bot) auditHTML(chatID int64, text string) {
	if b.store.Get(chatID).LogEnabled {
		if p := b.manager.Get(chatID); p != nil {
			b.notifyHTML(p.Chat().Peer, text)
		}
	}
	if peer := b.getLogPeer(); peer != nil {
		b.notifyHTML(peer, text)
	} else if b.logAPI != nil {
		b.logAPI.SendHTML(context.Background(), text)
	}
}

func (b *Bot) notifyHTML(peer tg.InputPeerClass, text string) {
	if peer == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := b.sendHTML(ctx, peer, 0, text, nil, nil); err != nil {
			b.log.Warn("could not send formatted audit log", "chat", chatIDOfInputPeer(peer), "err", err)
		}
	}()
}

// OnTrackStart begins/stops video presentation alongside audio playback.
func (b *Bot) OnTrackStart(p *music.Player, t music.Track) {
	b.log.Info("track selected for playback", "chat", p.ChatID(), "title", t.Title, "artist", autoplayArtistKey(t.Artist, t.Uploader), "loop", p.Loop().String(), "autoplay", b.store.Get(p.ChatID()).AutoPlay)
	if t.Video {
		b.startVideoPresentation(p, t, 0)
	} else {
		b.stopVideoPresentation(p.ChatID())
	}
}

// OnTrackReady is called after the first audio packet reaches the group call.
func (b *Bot) OnTrackReady(p *music.Player, t music.Track) {
	b.log.Info("track stream ready", "chat", p.ChatID(), "title", t.Title)
	b.rememberPlayedTrack(p.ChatID(), t)
	b.store.IncPlayed(p.ChatID())
	b.auditHTML(p.ChatID(), formatSongStartedLog(
		b.botDisplayName(),
		p.Chat().Title,
		p.ChatID(),
		t.Title,
		t.RequesterName,
		t.RequesterID,
	))

	b.notifyNowPlaying(p, t)
}

// OnQueueEnd is the music.Hooks implementation.
func (b *Bot) OnQueueEnd(p *music.Player) {
	b.stopVideoPresentation(p.ChatID())
	settings := b.store.Get(p.ChatID())
	b.log.Info("queue finished", "chat", p.ChatID(), "played", p.TracksPlayed(), "autoplay", settings.AutoPlay, "loop", p.Loop().String())
	b.waitForPlayRequest(p.ChatID())
	if p.QueueLength() > 0 {
		return
	}

	// /channelplay keeps the stream alive from the connected channel.
	if channel := strings.TrimSpace(b.store.Get(p.ChatID()).ChannelPlay); channel != "" {
		if b.streamChannelPlay(p, channel) {
			return
		}
		b.notify(p.Chat().Peer, "⚠️ Channel play could not load a track from "+channel+".")
	}
	if b.store.Get(p.ChatID()).AutoPlay {
		if previous, ok := b.lastTrackFor(p.ChatID()); ok {
			if b.streamRelatedTrack(p, previous) {
				return
			}
			if p.QueueLength() > 0 {
				return
			}
			if b.store.Get(p.ChatID()).AutoPlay {
				b.notify(p.Chat().Peer, "⚠️ Autoplay couldn't find another related track in the same language.")
			}
		}
	}
	b.audit(p.ChatID(), "⏹ Queue finished")
	b.notify(p.Chat().Peer, "✅ Queue finished. Send /play <song> to add a new track.")
}

func (b *Bot) OnTrackLoop(p *music.Player, track music.Track) {
	b.log.Info("track repeated by loop mode", "chat", p.ChatID(), "title", track.Title, "loop", p.Loop().String())
	if track.Video {
		b.startVideoPresentation(p, track, 0)
	}
}

type videoPresentationRun struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (b *Bot) startVideoPresentation(p *music.Player, track music.Track, offset time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	run := &videoPresentationRun{cancel: cancel, done: make(chan struct{})}
	b.presentationMu.Lock()
	if b.presentations == nil {
		b.presentations = make(map[int64]*videoPresentationRun)
	}
	previous := b.presentations[p.ChatID()]
	b.presentations[p.ChatID()] = run
	b.presentationMu.Unlock()
	if previous != nil {
		previous.cancel()
	}

	go func() {
		defer close(run.done)
		if previous != nil {
			<-previous.done
		}
		defer func() {
			b.presentationMu.Lock()
			if b.presentations[p.ChatID()] == run {
				delete(b.presentations, p.ChatID())
			}
			b.presentationMu.Unlock()
			cancel()
		}()
		if ctx.Err() != nil {
			return
		}
		api := b.assistantAPIClient()
		call := p.Chat().Call
		if api == nil || call == nil {
			b.notify(p.Chat().Peer, "⚠️ Video presentation is unavailable; audio will continue.")
			return
		}

		resolveCtx, resolveCancel := context.WithTimeout(ctx, 60*time.Second)
		videoURL, err := b.yt.VideoStreamURL(resolveCtx, track.URL)
		resolveCancel()
		if err == nil {
			err = presentation.Play(ctx, api, call, b.cfg.FFmpegPath, videoURL, offset, p.Position)
		}
		if err != nil && ctx.Err() == nil {
			b.log.Warn("video presentation failed", "chat", p.ChatID(), "title", track.Title, "err", err)
			b.notify(p.Chat().Peer, "⚠️ Video presentation failed; audio will continue: "+err.Error())
		}
	}()
}

func (b *Bot) stopVideoPresentation(chatID int64) {
	b.presentationMu.Lock()
	run := b.presentations[chatID]
	b.presentationMu.Unlock()
	if run != nil {
		run.cancel()
	}
}

func (b *Bot) stopAllVideoPresentations() {
	b.presentationMu.Lock()
	runs := make([]*videoPresentationRun, 0, len(b.presentations))
	for chatID, run := range b.presentations {
		runs = append(runs, run)
		delete(b.presentations, chatID)
	}
	b.presentationMu.Unlock()
	for _, run := range runs {
		run.cancel()
	}
	for _, run := range runs {
		select {
		case <-run.done:
		case <-time.After(10 * time.Second):
			b.log.Warn("timed out stopping video presentation")
		}
	}
}

func (b *Bot) lastTrackFor(chatID int64) (music.Track, bool) {
	b.lastTrackMu.RLock()
	defer b.lastTrackMu.RUnlock()
	track, ok := b.lastTrack[chatID]
	return track, ok
}

const autoplayHistoryLimit = 50

type autoplayHistoryEntry struct {
	videoKey  string
	titleKey  string
	artistKey string
}

func (b *Bot) rememberPlayedTrack(chatID int64, track music.Track) {
	entry := autoplayHistoryEntry{
		videoKey:  videoKey(track.URL),
		titleKey:  autoplayTitleKey(track.Title),
		artistKey: autoplayArtistKey(track.Artist, track.Uploader),
	}
	b.lastTrackMu.Lock()
	defer b.lastTrackMu.Unlock()
	if b.lastTrack == nil {
		b.lastTrack = make(map[int64]music.Track)
	}
	b.lastTrack[chatID] = track
	if entry.videoKey == "" && entry.titleKey == "" {
		return
	}
	if b.recentTracks == nil {
		b.recentTracks = make(map[int64][]autoplayHistoryEntry)
	}
	history := b.recentTracks[chatID]
	if len(history) > 0 && entry.videoKey != "" && history[len(history)-1].videoKey == entry.videoKey {
		if entry.titleKey != "" {
			history[len(history)-1].titleKey = entry.titleKey
		}
		if entry.artistKey != "" {
			history[len(history)-1].artistKey = entry.artistKey
		}
		b.recentTracks[chatID] = history
		return
	}
	history = append(history, entry)
	if len(history) > autoplayHistoryLimit {
		history = append([]autoplayHistoryEntry(nil), history[len(history)-autoplayHistoryLimit:]...)
	}
	b.recentTracks[chatID] = history
}

func (b *Bot) recentlyPlayedTrack(chatID int64, rawURL, title string) bool {
	candidate := autoplayHistoryEntry{
		videoKey: videoKey(rawURL),
		titleKey: autoplayTitleKey(title),
	}
	if candidate.videoKey == "" && candidate.titleKey == "" {
		return false
	}
	b.lastTrackMu.RLock()
	defer b.lastTrackMu.RUnlock()
	for _, recent := range b.recentTracks[chatID] {
		if candidate.videoKey != "" && recent.videoKey == candidate.videoKey ||
			autoplayTitlesMatch(candidate.titleKey, recent.titleKey) {
			return true
		}
	}
	return false
}

func autoplayTitlesMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	aWords, bWords := strings.Fields(a), strings.Fields(b)
	if len(aWords) > len(bWords) {
		aWords, bWords = bWords, aWords
	}
	if len(aWords) < 2 {
		return false
	}
	minimumRun := len(aWords)
	if minimumRun > 3 {
		minimumRun = 3
	}
	for start := 0; start+minimumRun <= len(aWords); start++ {
		for candidateStart := 0; candidateStart+minimumRun <= len(bWords); candidateStart++ {
			matched := true
			for offset := 0; offset < minimumRun; offset++ {
				if aWords[start+offset] != bWords[candidateStart+offset] {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}

func autoplayTitleKey(title string) string {
	title = strings.ToLower(title)
	if separator := strings.Index(title, "|"); separator >= 0 {
		title = title[:separator]
	}
	for _, decoration := range []string{
		"official music video", "official video", "official audio",
		"lyrical video", "lyrics video", "full video", "full song",
		"lyrical", "lyrics", "remastered", "4k", "hd", "video", "audio",
		"full", "song", "with",
		"ऑफिशियल वीडियो", "फुल वीडियो", "फुल सॉन्ग", "लिरिकल", "ऑडियो", "गीत",
	} {
		title = strings.ReplaceAll(title, decoration, " ")
	}
	words := strings.FieldsFunc(title, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	return strings.Join(words, " ")
}

const autoplayArtistLookback = 5

func autoplayArtistKey(artist, uploader string) string {
	if strings.TrimSpace(artist) == "" {
		artist = uploader
	}
	words := strings.FieldsFunc(strings.ToLower(artist), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	normalized := words[:0]
	for _, word := range words {
		switch word {
		case "official", "topic", "vevo":
			continue
		default:
			normalized = append(normalized, word)
		}
	}
	return strings.Join(normalized, " ")
}

func (b *Bot) recentlyPlayedArtist(chatID int64, artistKey string) bool {
	if artistKey == "" {
		return false
	}
	b.lastTrackMu.RLock()
	defer b.lastTrackMu.RUnlock()
	history := b.recentTracks[chatID]
	if len(history) > autoplayArtistLookback {
		history = history[len(history)-autoplayArtistLookback:]
	}
	for _, recent := range history {
		if recent.artistKey == artistKey {
			return true
		}
	}
	return false
}

// streamChannelPlay enqueues the next track of the connected channel.
func (b *Bot) streamChannelPlay(p *music.Player, channel string) bool {
	url := channelPlayURL(channel)
	if url == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	infos, err := b.yt.Resolve(ctx, url, 1)
	if err != nil {
		b.log.Warn("channel play resolve failed", "chat", p.ChatID(), "channel", channel, "err", err)
		return false
	}
	if len(infos) == 0 {
		b.log.Warn("channel play found no tracks", "chat", p.ChatID(), "channel", channel)
		return false
	}
	tracks := make([]music.Track, 0, len(infos))
	for _, info := range infos {
		tracks = append(tracks, music.Track{
			Title:         info.Title,
			URL:           info.WebpageURL,
			Duration:      info.Duration,
			Uploader:      info.Uploader,
			Artist:        info.Artist,
			Thumbnail:     info.Thumbnail,
			Live:          info.Live,
			RequesterName: "channel play",
		})
	}
	added, err := b.enqueueAutomaticIfIdle(p, tracks)
	if err != nil {
		b.log.Warn("channel play enqueue failed", "chat", p.ChatID(), "err", err)
		return false
	}
	if added > 0 {
		b.log.Info("channel play enqueued", "chat", p.ChatID(), "tracks", added)
		b.audit(p.ChatID(), "📺 channel play: next track queued")
	}
	return true
}

func (b *Bot) beginPlayRequest(chatID int64) func() {
	b.playRequestMu.Lock()
	if b.pendingPlayRequest == nil {
		b.pendingPlayRequest = make(map[int64]int)
	}
	if b.playRequestCond == nil {
		b.playRequestCond = sync.NewCond(&b.playRequestMu)
	}
	b.pendingPlayRequest[chatID]++
	b.playRequestMu.Unlock()

	return func() {
		b.playRequestMu.Lock()
		if b.pendingPlayRequest[chatID] <= 1 {
			delete(b.pendingPlayRequest, chatID)
		} else {
			b.pendingPlayRequest[chatID]--
		}
		if b.playRequestCond != nil {
			b.playRequestCond.Broadcast()
		}
		b.playRequestMu.Unlock()
	}
}

func (b *Bot) waitForPlayRequest(chatID int64) {
	b.playRequestMu.Lock()
	if b.playRequestCond == nil {
		b.playRequestCond = sync.NewCond(&b.playRequestMu)
	}
	for b.pendingPlayRequest[chatID] > 0 {
		b.playRequestCond.Wait()
	}
	b.playRequestMu.Unlock()
}

func (b *Bot) enqueueAutomaticIfIdle(p *music.Player, tracks []music.Track) (int, error) {
	b.playRequestMu.Lock()
	defer b.playRequestMu.Unlock()
	if b.playRequestCond == nil {
		b.playRequestCond = sync.NewCond(&b.playRequestMu)
	}
	for b.pendingPlayRequest[p.ChatID()] > 0 {
		b.playRequestCond.Wait()
	}
	return p.EnqueueIfIdle(tracks)
}

// OnError is the music.Hooks implementation.
func (b *Bot) OnError(p *music.Player, err error) {
	b.log.Warn("playback error", "chat", p.ChatID(), "err", err)
	b.audit(p.ChatID(), "⚠️ "+err.Error())
	b.notify(p.Chat().Peer, "⚠️ Track skipped (error): "+err.Error())
}

// assistantChannel resolves the assistant side access hash of a group.
func (b *Bot) cachedChannel(chatID int64) *tg.Channel {
	b.peerMu.RLock()
	defer b.peerMu.RUnlock()
	return b.peers[chatID]
}

func (b *Bot) assistantChannel(ctx context.Context, chatID int64, title string) (*tg.InputChannel, error) {
	if channel := b.cachedChannel(chatID); channel != nil {
		return &tg.InputChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}, nil
	}
	// Archived folders and chats joined after startup are missing from the
	// dialog cache; a title search returns a usable access hash.
	if title != "" {
		if api := b.assistantAPIClient(); api != nil {
			searchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			resp, err := api.ContactsSearch(searchCtx, &tg.ContactsSearchRequest{Q: title, Limit: 20})
			if err != nil {
				b.log.Warn("could not search chats as the assistant", "title", title, "err", err)
			} else {
				b.cacheChats(resp.Chats)
				if channel := b.cachedChannel(chatID); channel != nil {
					return &tg.InputChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash}, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("%w — add the assistant account to the group", errAssistantNotInGroup)
}

// chatInfoByChannel loads a supergroup and its active group call.
func (b *Bot) chatInfoByChannel(ctx context.Context, channelID int64, title string) (music.ChatInfo, error) {
	assistantInput, err := b.assistantChannel(ctx, channelID, title)
	if err != nil {
		return music.ChatInfo{}, err
	}
	api := b.assistantAPIClient()
	if api == nil {
		return music.ChatInfo{}, errors.New("assistant is not ready yet, try again in a moment")
	}
	full, err := api.ChannelsGetFullChannel(ctx, assistantInput)
	if err != nil {
		return music.ChatInfo{}, fmt.Errorf("chat info: %w", err)
	}
	channelFull, ok := full.FullChat.(*tg.ChannelFull)
	if !ok {
		return music.ChatInfo{}, errors.New("this chat does not support voice chats")
	}
	groupCall, _ := channelFull.Call.(*tg.InputGroupCall)
	return music.ChatInfo{
		ID:    channelID,
		Title: title,
		Peer:  &tg.InputPeerChannel{ChannelID: assistantInput.ChannelID, AccessHash: assistantInput.AccessHash},
		Call:  groupCall,
	}, nil
}

// joinChatOnStart joins JOIN_CHAT's voice chat as soon as it exists, so the
// assistant does not need a /join command.
func (b *Bot) joinChatOnStart(ctx context.Context) {
	channelID := b.cfg.JoinChat
	if channelID <= -1000000000000 {
		channelID = -channelID - 1000000000000
	}

	logged := false
	for {
		if ctx.Err() != nil {
			return
		}
		channel := b.cachedChannel(channelID)
		title := ""
		if channel != nil {
			title = channel.Title
		}
		info, err := b.chatInfoByChannel(ctx, channelID, title)
		if err != nil {
			b.log.Warn("JOIN_CHAT: could not load chat", "chat", b.cfg.JoinChat, "err", err)
		} else if info.Call == nil {
			if !logged {
				b.log.Info("JOIN_CHAT: waiting for a voice chat to start", "chat", b.cfg.JoinChat, "title", info.Title)
				logged = true
			}
		} else {
			settings := b.store.Get(info.ID)
			if settings.VoiceCallID != info.Call.ID || settings.AutoPlayPending {
				reset := false
				if err := b.store.Update(info.ID, func(chat *store.Chat) {
					reset = updateVoiceCallSession(chat, info.Call.ID)
				}); err != nil {
					b.log.Warn("could not update JOIN_CHAT voice-call settings", "chat", info.ID, "call", info.Call.ID, "err", err)
				} else if reset {
					b.log.Info("playback settings reset after voice chat restart", "chat", info.ID, "call", info.Call.ID)
				}
			}
			// Keep the assistant in the call even with an empty queue.
			if err := b.store.Update(info.ID, func(c *store.Chat) { c.Stay247 = true }); err != nil {
				b.log.Warn("could not save JOIN_CHAT stay setting", "chat", info.ID, "err", err)
			}
			player, err := b.manager.Ensure(ctx, info, func(joinCtx context.Context) (*calls.GroupCall, error) {
				return b.joinCall(joinCtx, info)
			})
			if err != nil {
				b.log.Warn("JOIN_CHAT: join failed, retrying", "chat", b.cfg.JoinChat, "err", err)
			} else {
				player.SetStay247(true)
				b.log.Info("JOIN_CHAT: assistant is in the voice chat", "chat", b.cfg.JoinChat, "title", info.Title)
				b.audit(0, fmt.Sprintf("🎧 assistant joined the voice chat: %s", info.Title))
				return
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}

// chatInfo resolves a chat and its active group call.
func (b *Bot) chatInfo(ctx context.Context, e tg.Entities, peer tg.PeerClass) (music.ChatInfo, error) {
	switch p := peer.(type) {
	case *tg.PeerChannel:
		channel, ok := e.Channels[p.ChannelID]
		if !ok || channel == nil {
			return music.ChatInfo{}, errors.New("could not load this chat, try again")
		}
		return b.chatInfoByChannel(ctx, channel.ID, channel.Title)
	case *tg.PeerChat:
		return music.ChatInfo{
			ID:    p.ChatID,
			Title: "group",
			Peer:  &tg.InputPeerChat{ChatID: p.ChatID},
		}, nil
	}
	return music.ChatInfo{}, errors.New("voice chat works only in supergroups")
}

func sameCallReference(a, b *tg.InputGroupCall) bool {
	return a != nil && b != nil && a.ID == b.ID && a.AccessHash == b.AccessHash
}

func updateVoiceCallSession(settings *store.Chat, callID int64) bool {
	if callID == 0 || settings.VoiceCallID == callID {
		settings.AutoPlayPending = false
		return false
	}
	resetPlaybackSettings := settings.AutoPlay || settings.AutoPlayPending || settings.PlayAdminOnly
	settings.AutoPlay = false
	settings.PlayAdminOnly = false
	settings.VoiceCallID = callID
	settings.AutoPlayPending = false
	return resetPlaybackSettings
}

func endVoiceCallSession(settings *store.Chat, callID int64) bool {
	if callID == 0 || settings.VoiceCallID != callID {
		return false
	}
	resetPlaybackSettings := settings.AutoPlay || settings.AutoPlayPending || settings.PlayAdminOnly
	settings.AutoPlay = false
	settings.PlayAdminOnly = false
	settings.AutoPlayPending = false
	settings.VoiceCallID = 0
	return resetPlaybackSettings
}

func retryableGroupCallJoinError(err error) bool {
	if groupCallConnectTimedOut(err) {
		return true
	}
	if err == nil {
		return false
	}
	rpcErr, ok := tgerr.As(err)
	return ok && rpcErr.Code == 500 && rpcErr.Type == "INTERDC_CALL_ERROR"
}

func groupCallConnectTimedOut(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "timed out waiting for group call to connect")
}

// joinCall joins the active voice chat of the given chat with the assistant.
func (b *Bot) joinCall(ctx context.Context, chat music.ChatInfo) (*calls.GroupCall, error) {
	if chat.Call == nil {
		return nil, errors.New("no voice chat is active here — start a voice chat first")
	}
	api := b.assistantAPIClient()
	if api == nil {
		return nil, errors.New("assistant is not ready yet, try again in a moment")
	}
	self := b.assistantSelf()
	if self == nil {
		return nil, errors.New("assistant account is not loaded")
	}

	joinAs := &tg.InputPeerUser{UserID: self.ID, AccessHash: self.AccessHash}
	joinCtx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		groupCall := calls.NewGroupCall(api, calls.Options{})
		if err := groupCall.Join(joinCtx, chat.Call, joinAs); err != nil {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			if cleanupErr := groupCall.Leave(cleanupCtx); cleanupErr != nil {
				b.log.Warn("could not clean up failed voice chat join", "chat", chat.ID, "err", cleanupErr)
			}
			cleanupCancel()

			retryable := retryableGroupCallJoinError(err)
			if attempt == maxAttempts || !retryable || (groupCallConnectTimedOut(err) && attempt >= 2) {
				return nil, fmt.Errorf("voice chat join: %w", err)
			}
			b.log.Warn("temporary voice chat join error; retrying", "chat", chat.ID, "attempt", attempt, "err", err)
			timer := time.NewTimer(time.Duration(attempt) * time.Second)
			select {
			case <-joinCtx.Done():
				timer.Stop()
				return nil, fmt.Errorf("voice chat join: %w", joinCtx.Err())
			case <-timer.C:
			}
			continue
		}
		groupCall.Register(b.assistantDispatcher)
		b.log.Info("joined voice chat", "chat", chat.ID, "call", chat.Call.ID)
		return groupCall, nil
	}
	return nil, errors.New("voice chat join failed after retries")
}

// ensurePlayer joins the call when needed and returns the chat player.
func (b *Bot) ensurePlayer(c *cmdCtx) (*music.Player, bool, error) {
	chat, err := b.chatInfo(c.ctx, c.entities, c.msg.PeerID)
	if errors.Is(err, errAssistantNotInGroup) {
		if !b.isAdmin(c) {
			return nil, false, errors.New("assistant is not in this group — ask a group admin to run /join or /play")
		}
		if inviteErr := b.inviteAssistant(c); inviteErr != nil {
			return nil, false, inviteErr
		}
		chat, err = b.chatInfo(c.ctx, c.entities, c.msg.PeerID)
	}
	if err != nil {
		b.log.Warn("could not prepare player", "chat", chatIDOf(c.msg.PeerID), "err", err)
		return nil, false, err
	}
	peerChatID := chatIDOf(c.msg.PeerID)
	if chat.ID != c.chatID || chat.ID != peerChatID {
		b.log.Error("refusing player for mismatched chat", "command_chat", c.chatID, "peer_chat", peerChatID, "resolved_chat", chat.ID)
		return nil, false, fmt.Errorf("chat identity mismatch: command chat %d, resolved chat %d", c.chatID, chat.ID)
	}
	if chat.Call != nil {
		settings := b.store.Get(chat.ID)
		if settings.VoiceCallID != chat.Call.ID || settings.AutoPlayPending {
			resetPlaybackSettings := false
			if err := b.store.Update(chat.ID, func(ch *store.Chat) {
				resetPlaybackSettings = updateVoiceCallSession(ch, chat.Call.ID)
			}); err != nil {
				b.log.Warn("could not update voice chat session", "chat", chat.ID, "call", chat.Call.ID, "err", err)
				return nil, false, fmt.Errorf("update voice chat session: %w", err)
			}
			if resetPlaybackSettings {
				b.log.Info("playback settings reset after voice chat restart", "chat", chat.ID, "call", chat.Call.ID)
			}
		}
	}
	created := true
	if existing := b.manager.Get(chat.ID); existing != nil && !existing.Closed() {
		created = !sameCallReference(existing.Chat().Call, chat.Call)
	}
	p, err := b.manager.Ensure(c.ctx, chat, func(joinCtx context.Context) (*calls.GroupCall, error) {
		return b.joinCall(joinCtx, chat)
	})
	if err != nil {
		return nil, false, err
	}
	if created {
		settings := b.store.Get(chat.ID)
		if settings.Volume > 0 || settings.VolumeSet {
			if err := p.SetVolume(settings.Volume); err != nil {
				b.log.Warn("could not restore chat volume", "chat", chat.ID, "err", err)
			}
		}
		if mode, ok := music.ParseLoopMode(settings.Loop); ok {
			p.SetLoop(mode)
		}
		if filter, ok := music.ParseFilter(settings.Filter); ok {
			if err := p.SetFilter(filter); err != nil {
				b.log.Warn("could not restore chat filter", "chat", chat.ID, "err", err)
			}
		}
		p.SetStay247(settings.Stay247)
	}
	return p, created, nil
}

// adminCacheEntry is one chat's admin list with its fetch time.
type adminCacheEntry struct {
	ids map[int64]bool
	at  time.Time
}

// adminCacheTTL is how long a fetched admin list stays valid.
const adminCacheTTL = 10 * time.Minute

// adminIDs returns the chat's admins, refreshing the cache when it is stale.
func (b *Bot) adminIDs(ctx context.Context, chatID int64, peer tg.InputPeerClass, force bool) (map[int64]bool, error) {
	if !force {
		b.adminMu.RLock()
		entry, ok := b.adminCache[chatID]
		b.adminMu.RUnlock()
		if ok && time.Since(entry.at) < adminCacheTTL {
			return entry.ids, nil
		}
	}
	apiChatID := chatIDOfInputPeer(peer)
	if b.apiSender == nil || chatID == 0 || apiChatID == 0 {
		return nil, errors.New("admin list unavailable")
	}
	ids, err := b.apiSender.chatAdministrators(ctx, apiChatID)
	if err != nil {
		return nil, err
	}
	b.adminMu.Lock()
	if b.adminCache == nil {
		b.adminCache = map[int64]adminCacheEntry{}
	}
	b.adminCache[chatID] = adminCacheEntry{ids: ids, at: time.Now()}
	b.adminMu.Unlock()
	return ids, nil
}

// reloadAdmins drops the cached list for a chat and fetches it again.
func (b *Bot) reloadAdmins(ctx context.Context, chatID int64, peer tg.InputPeerClass) (map[int64]bool, error) {
	return b.adminIDs(ctx, chatID, peer, true)
}

// isAdmin reports whether the command author may change chat settings.
func (b *Bot) isAdmin(c *cmdCtx) bool {
	if c == nil || c.msg == nil {
		return false
	}
	if b.isOwnerID(c.userID) {
		return true
	}
	for _, admin := range b.cfg.Admins {
		if admin == c.userID {
			return true
		}
	}

	// Nothing group-wide happens in a private chat.
	if _, ok := c.msg.PeerID.(*tg.PeerUser); ok {
		return true
	}
	// Users on the chat's auth list may use admin commands.
	for _, authed := range b.store.Get(c.chatID).AuthUsers {
		if authed == c.userID {
			return true
		}
	}
	if ids, err := b.adminIDs(c.ctx, c.chatID, c.peer, false); err == nil {
		return ids[c.userID]
	}

	switch p := c.msg.PeerID.(type) {
	case *tg.PeerChat:
		_ = p
		return false
	case *tg.PeerChannel:
		api := b.commandAPI()
		channel, ok := c.entities.Channels[p.ChannelID]
		if api == nil || !ok || channel == nil || !channel.Megagroup {
			return false
		}
		user, ok := c.entities.Users[c.userID]
		if !ok || user == nil || user.AccessHash == 0 {
			return false
		}
		result, err := api.ChannelsGetParticipant(c.ctx, &tg.ChannelsGetParticipantRequest{
			Channel:     &tg.InputChannel{ChannelID: channel.ID, AccessHash: channel.AccessHash},
			Participant: &tg.InputPeerUser{UserID: user.ID, AccessHash: user.AccessHash},
		})
		if err != nil {
			b.log.Debug("participant lookup failed", "err", err)
			return false
		}
		switch result.Participant.(type) {
		case *tg.ChannelParticipantCreator, *tg.ChannelParticipantAdmin:
			return true
		}
	}
	return false
}

func (b *Bot) isOwnerID(userID int64) bool {
	if userID == 0 {
		return false
	}
	if userID == b.cfg.OwnerID {
		return true
	}
	for _, id := range b.store.SudoIDs() {
		if id == userID {
			return true
		}
	}
	return false
}

func (b *Bot) requireOwner(c *cmdCtx) bool {
	if c != nil && b.isOwnerID(c.userID) {
		return true
	}
	if c != nil {
		b.say(c, "🚫 This command is for the bot owner and sudo users only.")
	}
	return false
}

// statsText renders /stats.
func (b *Bot) statsText() string {
	active, queued := b.manager.Stats()

	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)

	var uptime time.Duration
	if started := b.startedAt.Load(); started != 0 {
		uptime = time.Since(time.Unix(started, 0)).Round(time.Second)
	}

	assistant := "offline"
	if self := b.assistantSelf(); self != nil {
		assistant = strings.TrimPrefix(self.Username, "@")
		if assistant == "" {
			assistant = fmt.Sprintf("id:%d", self.ID)
		}
	}

	return fmt.Sprintf(
		"📊 Bot stats\n"+
			"🤖 Assistant: %s\n"+
			"🗄 Store: %s\n"+
			"⏱ Uptime: %s\n"+
			"🔊 Active voice chats: %d\n"+
			"📜 Queued tracks: %d\n"+
			"🧠 Heap: %.1f MB\n"+
			"🧵 Goroutines: %d\n"+
			"🐹 Go: %s\n"+
			"🎵 Played this session: %d",
		assistant,
		b.store.Name(),
		uptime, active, queued,
		float64(mem.HeapAlloc)/(1024*1024),
		runtime.NumGoroutine(),
		runtime.Version(),
		b.playedCount(),
	)
}

func (b *Bot) playedCount() int {
	total := 0
	for _, p := range b.manager.Players() {
		total += p.TracksPlayed()
	}
	return total
}
