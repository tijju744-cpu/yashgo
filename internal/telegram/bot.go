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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/calls"
	"github.com/gotd/td/tg"

	"gomusicbot/internal/config"
	"gomusicbot/internal/music"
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

	closeOnce sync.Once
}

func deviceConfig() telegram.DeviceConfig {
	return telegram.DeviceConfig{
		DeviceModel:    "GoMusicBot",
		SystemVersion:  "1.0",
		AppVersion:     "1.0",
		LangCode:       "en",
		SystemLangCode: "en",
	}
}

// New builds the bot. Connections start in Run.
func New(cfg *config.Config, log *slog.Logger) (*Bot, error) {
	st, err := store.Open(cfg, log.With("module", "store"))
	if err != nil {
		return nil, err
	}
	yt := ytdl.New(cfg.YTDLPPath, cfg.SearchResults, log.With("module", "ytdl"))

	assistantDispatcher := tg.NewUpdateDispatcher()
	b := &Bot{
		cfg:                 cfg,
		log:                 log,
		store:               st,
		yt:                  yt,
		assistantDispatcher: assistantDispatcher,
		cmdDispatcher:       tg.NewUpdateDispatcher(),
		peers:               map[int64]*tg.Channel{},
		logAPI:              newLogAPISender(cfg.BotToken, cfg.LogChat, log),
		apiSender:           newBotAPISender(cfg.BotToken, log),
		spam:                newSpamGuard(),
		adminCache:          map[int64]adminCacheEntry{},
	}

	assistantStorage, err := b.assistantSessionStorage()
	if err != nil {
		return nil, err
	}
	b.assistantClient = telegram.NewClient(cfg.AppID, cfg.AppHash, telegram.Options{
		SessionStorage: assistantStorage,
		UpdateHandler:  assistantDispatcher,
		Device:         deviceConfig(),
	})

	// The assistant dispatcher always feeds the peer cache so the assistant can
	// resolve group access hashes for voice chat joining.
	assistantDispatcher.OnNewMessage(b.onAssistantMessage)
	assistantDispatcher.OnNewChannelMessage(b.onAssistantChannelMessage)

	if cfg.BotToken != "" {
		b.botClient = telegram.NewClient(cfg.AppID, cfg.AppHash, telegram.Options{
			SessionStorage: &session.FileStorage{Path: cfg.BotSessionFile},
			UpdateHandler:  b.cmdDispatcher,
			Device:         deviceConfig(),
		})
		b.cmdDispatcher.OnNewMessage(b.onCommandMessage)
		b.cmdDispatcher.OnNewChannelMessage(b.onCommandChannelMessage)
		b.cmdDispatcher.OnBotCallbackQuery(b.onCallbackQuery)
	}

	b.manager = music.NewManager(log.With("module", "player"), yt, music.Options{
		Volume:      cfg.DefaultVolume,
		MaxQueue:    cfg.MaxQueueSize,
		IdleTimeout: cfg.IdleTimeout,
		FFmpegPath:  cfg.FFmpegPath,
	}, b)
	return b, nil
}

// assistantSessionStorage uses the session file when present, otherwise imports
// a Telethon string session from ASSISTANT_SESSION.
func (b *Bot) assistantSessionStorage() (session.Storage, error) {
	file := &session.FileStorage{Path: b.cfg.SessionFile}
	raw := strings.TrimSpace(b.cfg.AssistantSession)
	if raw == "" {
		return file, nil
	}
	if _, err := os.Stat(b.cfg.SessionFile); err == nil {
		return file, nil
	}
	data, err := session.TelethonSession(raw)
	if err != nil {
		// Most session generators emit Pyrogram's format instead.
		data, err = pyrogramSession(raw, b.cfg.AppID)
		if err != nil {
			return nil, fmt.Errorf("ASSISTANT_SESSION is not a valid Telethon/Pyrogram string session: %w", err)
		}
	}
	if dir := filepath.Dir(b.cfg.SessionFile); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create session directory: %w", err)
		}
	}
	loader := session.Loader{Storage: file}
	if err := loader.Save(context.Background(), data); err != nil {
		return nil, fmt.Errorf("import ASSISTANT_SESSION: %w", err)
	}
	b.log.Info("imported ASSISTANT_SESSION into the session file", "path", b.cfg.SessionFile)
	return file, nil
}

// Run starts the assistant and (optionally) the bot client until ctx ends.
func (b *Bot) Run(ctx context.Context) error {
	errCh := make(chan error, 2)

	go func() { errCh <- b.runAssistant(ctx) }()

	if b.hasBot() {
		go b.keepBotOnline(ctx)
	}

	select {
	case <-ctx.Done():
		b.shutdown()
		return nil
	case err := <-errCh:
		b.shutdown()
		return err
	}
}

func (b *Bot) shutdown() {
	b.closeOnce.Do(func() {
		b.log.Info("shutting down, leaving all voice chats")
		b.manager.Shutdown()
		closeCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := b.store.Close(closeCtx); err != nil {
			b.log.Warn("could not close settings store", "err", err)
		}
	})
}

func (b *Bot) runAssistant(ctx context.Context) error {
	return b.assistantClient.Run(ctx, func(ctx context.Context) error {
		flow := auth.NewFlow(newAuthenticator(b.cfg, b.log), auth.SendCodeOptions{})
		if err := b.assistantClient.Auth().IfNecessary(ctx, flow); err != nil {
			return fmt.Errorf("assistant login: %w", err)
		}

		self, err := b.assistantClient.Self(ctx)
		if err != nil {
			return fmt.Errorf("load assistant account: %w", err)
		}
		api := b.assistantClient.API()
		b.selfMu.Lock()
		b.selfUser = self
		b.selfMu.Unlock()
		b.apiMu.Lock()
		b.assistantAPI = api
		b.apiMu.Unlock()

		if b.startedAt.Load() == 0 {
			b.startedAt.Store(time.Now().Unix())
		}
		b.log.Info("assistant online",
			"id", self.ID,
			"username", self.Username,
			"mode", b.modeName(),
			"store", b.store.Name(),
		)

		b.checkDependencies(ctx)
		b.loadDialogs(ctx)
		b.resolveLogPeer(ctx)
		go b.watchLogPeer(ctx)
		b.audit(0, fmt.Sprintf("🟢 music bot online (%s)", b.modeName()))
		if b.cfg.JoinChat != 0 {
			go b.joinChatOnStart(ctx)
		}

		<-ctx.Done()
		return nil
	})
}

func (b *Bot) runBot(ctx context.Context) error {
	return b.botClient.Run(ctx, func(ctx context.Context) error {
		if err := b.botLogin(ctx); err != nil {
			return fmt.Errorf("bot login (check BOT_TOKEN and TG_APP_ID/TG_APP_HASH): %w", err)
		}
		self, err := b.botClient.Self(ctx)
		if err != nil {
			return fmt.Errorf("load bot account: %w", err)
		}
		api := b.botClient.API()
		b.selfMu.Lock()
		b.selfBot = self
		b.selfMu.Unlock()
		b.apiMu.Lock()
		b.cmdAPI = api
		b.apiMu.Unlock()

		b.log.Info("bot online", "id", self.ID, "username", self.Username)
		b.resolveLogPeer(ctx)
		<-ctx.Done()
		return nil
	})
}

// botLogin authenticates the bot and rides out Telegram flood waits instead of
// dropping to assistant-only mode.
func (b *Bot) botLogin(ctx context.Context) error {
	for attempt := 1; ; attempt++ {
		_, err := b.botClient.Auth().Bot(ctx, b.cfg.BotToken)
		if err == nil {
			return nil
		}
		seconds, isFlood := floodWaitSeconds(err)
		if !isFlood || attempt >= 4 {
			return err
		}
		wait := time.Duration(seconds+2) * time.Second
		if wait > 20*time.Minute {
			wait = 20 * time.Minute
		}
		b.log.Warn("bot login flood-wait, waiting it out", "seconds", seconds, "attempt", attempt)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// floodWaitSeconds extracts the wait from a FLOOD_WAIT error.
func floodWaitSeconds(err error) (int, bool) {
	if err == nil {
		return 0, false
	}
	msg := err.Error()
	idx := strings.Index(msg, "FLOOD_WAIT")
	if idx < 0 {
		return 0, false
	}
	rest := msg[idx+len("FLOOD_WAIT"):]
	start := strings.IndexByte(rest, '(')
	end := strings.IndexByte(rest, ')')
	if start < 0 || end < start {
		return 30, true
	}
	seconds, convErr := strconv.Atoi(strings.TrimSpace(rest[start+1 : end]))
	if convErr != nil || seconds <= 0 {
		return 30, true
	}
	return seconds, true
}

func (b *Bot) hasBot() bool {
	b.modeMu.RLock()
	defer b.modeMu.RUnlock()
	return b.botClient != nil
}

func (b *Bot) modeName() string {
	if b.hasBot() {
		return "bot+assistant"
	}
	return "assistant only"
}

// keepBotOnline retries the bot connection; the assistant stays in the voice
// chat but never sends chat messages.
func (b *Bot) keepBotOnline(ctx context.Context) {
	backoff := 10 * time.Second
	for ctx.Err() == nil {
		err := b.runBot(ctx)
		if ctx.Err() != nil {
			return
		}
		b.log.Error("bot account unavailable, retrying", "err", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 2*time.Minute {
			backoff *= 2
		}
	}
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

func (b *Bot) botAPIClient() *tg.Client {
	b.modeMu.RLock()
	client := b.botClient
	b.modeMu.RUnlock()
	if client == nil {
		return nil
	}
	return client.API()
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

func (b *Bot) checkDependencies(ctx context.Context) {
	checkCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	if version, err := b.yt.Version(checkCtx); err != nil {
		b.log.Warn("yt-dlp is not usable; /play will fail until it is installed", "path", b.cfg.YTDLPPath, "err", err)
	} else {
		b.log.Info("yt-dlp ready", "version", version)
	}

	path, err := exec.LookPath(b.cfg.FFmpegPath)
	if err != nil {
		b.log.Warn("ffmpeg is not usable; streaming will fail", "path", b.cfg.FFmpegPath, "err", err)
		return
	}
	b.log.Info("ffmpeg ready", "path", path)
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

// onAssistantMessage caches peers and, in assistant-only mode, handles commands.
// The assistant only feeds the peer cache; every command reply is sent by the
// bot account so a chat never shows two different "bots" talking.
func (b *Bot) onAssistantMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
	b.cacheEntities(e)
	return nil
}

func (b *Bot) onAssistantChannelMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
	b.cacheEntities(e)
	return nil
}

func (b *Bot) onCommandMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewMessage) error {
	m, ok := u.Message.(*tg.Message)
	if !ok {
		return nil
	}
	b.log.Debug("bot private update", "peer", fmt.Sprintf("%T", m.PeerID), "from", userIDOf(m.FromID))
	return b.handleMessage(ctx, e, m)
}

func (b *Bot) onCommandChannelMessage(ctx context.Context, e tg.Entities, u *tg.UpdateNewChannelMessage) error {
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

// OnTrackStart is the music.Hooks implementation.
func (b *Bot) OnTrackStart(p *music.Player, t music.Track) {
	b.log.Info("track start", "chat", p.ChatID(), "title", t.Title)
	b.store.IncPlayed(p.ChatID())
	if t.RequesterName != "" {
		b.audit(p.ChatID(), fmt.Sprintf("▶️ %s (by %s)", t.Title, t.RequesterName))
	} else {
		b.audit(p.ChatID(), "▶️ "+t.Title)
	}

	lines := []string{
		"🎶 Now playing",
		"• " + t.Title,
	}
	details := make([]string, 0, 2)
	if d := trackDuration(t); d != "" {
		details = append(details, "⏱ "+d)
	}
	if strings.TrimSpace(t.Uploader) != "" {
		details = append(details, "👤 "+t.Uploader)
	}
	if len(details) > 0 {
		lines = append(lines, strings.Join(details, "  •  "))
	}
	if t.RequesterName != "" {
		lines = append(lines, "🙋 Requested by "+t.RequesterName)
	}
	if strings.TrimSpace(t.URL) != "" {
		// The link also gives Telegram the thumbnail/channel preview card.
		lines = append(lines, "🔗 "+t.URL)
	}
	lines = append(lines, fmt.Sprintf("📜 Queue: %d  •  🔊 %d%%  •  🔁 %s",
		p.QueueLength(), p.Volume(), p.Loop()))
	if filter := p.Filter(); filter != music.FilterOff {
		lines = append(lines, "🎛 Filter: "+filter.Label())
	}
	b.notify(p.Chat().Peer, strings.Join(lines, "\n"))
}

// OnQueueEnd is the music.Hooks implementation.
func (b *Bot) OnQueueEnd(p *music.Player) {
	b.log.Info("queue finished", "chat", p.ChatID(), "played", p.TracksPlayed())
	// /channelplay keeps the stream alive from the connected channel.
	if channel := strings.TrimSpace(b.store.Get(p.ChatID()).ChannelPlay); channel != "" {
		if b.streamChannelPlay(p, channel) {
			b.audit(p.ChatID(), "📺 channel play: next track queued")
			return
		}
		b.notify(p.Chat().Peer, "⚠️ Channel play could not load a track from "+channel+".")
	}
	b.audit(p.ChatID(), "⏹ Queue finished")
	b.notify(p.Chat().Peer, "✅ Queue finished. Send /play <song> to add a new track.")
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
			Thumbnail:     info.Thumbnail,
			Live:          info.Live,
			RequesterName: "channel play",
		})
	}
	if _, err := p.Enqueue(tracks); err != nil {
		b.log.Warn("channel play enqueue failed", "chat", p.ChatID(), "err", err)
		return false
	}
	b.log.Info("channel play enqueued", "chat", p.ChatID(), "tracks", len(tracks))
	return true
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
	return nil, errors.New("assistant is not in this group — add @Resso_assistant0 to the group and try again")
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
			// Keep the assistant in the call even with an empty queue.
			_ = b.store.Update(info.ID, func(c *store.Chat) { c.Stay247 = true })
			if _, err := b.manager.Ensure(ctx, info, func(joinCtx context.Context) (*calls.GroupCall, error) {
				return b.joinCall(joinCtx, info)
			}); err != nil {
				b.log.Warn("JOIN_CHAT: join failed, retrying", "chat", b.cfg.JoinChat, "err", err)
			} else {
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

	groupCall := calls.NewGroupCall(api, calls.Options{})
	groupCall.Register(b.assistantDispatcher)

	joinAs := &tg.InputPeerUser{UserID: self.ID, AccessHash: self.AccessHash}
	joinCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	if err := groupCall.Join(joinCtx, chat.Call, joinAs); err != nil {
		return nil, fmt.Errorf("voice chat join: %w", err)
	}
	b.log.Info("joined voice chat", "chat", chat.ID, "call", chat.Call.ID)
	return groupCall, nil
}

// ensurePlayer joins the call when needed and returns the chat player.
func (b *Bot) ensurePlayer(c *cmdCtx) (*music.Player, bool, error) {
	chat, err := b.chatInfo(c.ctx, c.entities, c.msg.PeerID)
	if err != nil {
		b.log.Warn("could not prepare player", "chat", chatIDOf(c.msg.PeerID), "err", err)
		return nil, false, err
	}
	created := true
	if existing := b.manager.Get(chat.ID); existing != nil && !existing.Closed() {
		created = false
	}
	p, err := b.manager.Ensure(c.ctx, chat, func(joinCtx context.Context) (*calls.GroupCall, error) {
		return b.joinCall(joinCtx, chat)
	})
	if err != nil {
		return nil, false, err
	}
	if created {
		settings := b.store.Get(chat.ID)
		if settings.Volume > 0 {
			_ = p.SetVolume(settings.Volume)
		}
		if mode, ok := music.ParseLoopMode(settings.Loop); ok {
			p.SetLoop(mode)
		}
		if filter, ok := music.ParseFilter(settings.Filter); ok {
			_ = p.SetFilter(filter)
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
func (b *Bot) adminIDs(ctx context.Context, chatID int64, force bool) (map[int64]bool, error) {
	if !force {
		b.adminMu.RLock()
		entry, ok := b.adminCache[chatID]
		b.adminMu.RUnlock()
		if ok && time.Since(entry.at) < adminCacheTTL {
			return entry.ids, nil
		}
	}
	if b.apiSender == nil || chatID == 0 {
		return nil, errors.New("admin list unavailable")
	}
	ids, err := b.apiSender.chatAdministrators(ctx, chatID)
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
func (b *Bot) reloadAdmins(ctx context.Context, chatID int64) (map[int64]bool, error) {
	return b.adminIDs(ctx, chatID, true)
}

// isAdmin reports whether the command author may change chat settings.
func (b *Bot) isAdmin(c *cmdCtx) bool {
	if c == nil || c.msg == nil {
		return false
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
	if ids, err := b.adminIDs(c.ctx, c.chatID, false); err == nil {
		return ids[c.userID]
	}

	switch p := c.msg.PeerID.(type) {
	case *tg.PeerChat:
		// Basic groups have no reliable participant lookup here; allow.
		_ = p
		return true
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
