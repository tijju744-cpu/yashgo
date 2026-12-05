// Yash Go Music Bot
// File: internal/telegram/startup.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"errors"
	"fmt"
	"gomusicbot/internal/config"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
	"gomusicbot/internal/ytdl"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"
)

var ErrRestartRequested = errors.New("bot restart requested")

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
	yt := ytdl.New(cfg.YTDLPPath, cfg.SearchResults, log.With("module", "ytdl"))
	if err := yt.SetCookiesFile(cfg.YTDLPCookiesFile); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg, log.With("module", "store"))
	if err != nil {
		return nil, err
	}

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
	assistantDispatcher.OnGroupCall(b.onAssistantGroupCall)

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

	downloader := &profileAudioDownloader{yt: yt, client: b.assistantClient}
	cache, err := music.NewDownloadCache(cfg.DownloadsDir, music.DefaultMaxCacheBytes, music.DefaultCacheTTL, downloader)
	if err != nil {
		return nil, err
	}
	cache.SetLogger(func(msg string, args ...any) {
		log.Warn(msg, args...)
	})

	b.manager = music.NewManager(log.With("module", "player"), yt, music.Options{
		Volume:       cfg.DefaultVolume,
		MaxQueue:     cfg.MaxQueueSize,
		IdleTimeout:  cfg.IdleTimeout,
		FFmpegPath:   cfg.FFmpegPath,
		AudioBitrate: cfg.AudioBitrate,
		Cache:        cache,
		Downloader:   downloader,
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
	data, err := session.TelethonSession(raw)
	if err != nil {
		// Most session generators emit Pyrogram's format instead.
		data, err = pyrogramSession(raw)
		if err != nil {
			return nil, fmt.Errorf("ASSISTANT_SESSION is not a valid Telethon/Pyrogram string session: %w", err)
		}
	}
	if b.cfg.AppID == 0 {
		return nil, fmt.Errorf("API_ID is required to use an assistant session")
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
	runCtx, cancel := context.WithCancel(ctx)
	b.runMu.Lock()
	b.runCancel = cancel
	b.runMu.Unlock()
	defer func() {
		cancel()
		b.runMu.Lock()
		b.runCancel = nil
		b.runMu.Unlock()
	}()

	errCh := make(chan error, 2)
	var workers sync.WaitGroup

	workers.Add(1)
	go func() {
		defer workers.Done()
		errCh <- b.runAssistant(runCtx)
	}()

	if b.hasBot() {
		workers.Add(1)
		go func() {
			defer workers.Done()
			b.keepBotOnline(runCtx)
		}()
	}
	workersDone := make(chan struct{})
	go func() {
		workers.Wait()
		close(workersDone)
	}()

	select {
	case <-runCtx.Done():
		b.shutdown()
		b.waitForWorkers(workersDone)
		if b.restartRequested.Load() {
			return ErrRestartRequested
		}
		return nil
	case err := <-errCh:
		wasCanceled := runCtx.Err() != nil
		if b.restartRequested.Load() {
			cancel()
		}
		b.shutdown()
		cancel()
		b.waitForWorkers(workersDone)
		if b.restartRequested.Load() {
			return ErrRestartRequested
		}
		if wasCanceled {
			return nil
		}
		return err
	}
}

func (b *Bot) waitForWorkers(done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		b.log.Warn("timed out waiting for Telegram clients to stop")
	}
}

func (b *Bot) shutdown() {
	b.closeOnce.Do(func() {
		b.log.Info("shutting down, leaving all voice chats")
		b.broadcastMu.Lock()
		if b.broadcastCancel != nil {
			b.broadcastCancel()
			b.broadcastCancel = nil
		}
		b.broadcasting = false
		b.broadcastMu.Unlock()
		b.manager.Shutdown()
		b.stopAllVideoPresentations()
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
