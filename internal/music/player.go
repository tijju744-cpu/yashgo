// Yash Go Music Bot
// File: internal/music/player.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"github.com/gotd/td/telegram/calls"
	"github.com/gotd/td/tg"
	"github.com/pion/rtp"

	"gomusicbot/internal/audio"
)

var (
	// ErrNothingPlaying means there is no track to control.
	ErrNothingPlaying = errors.New("nothing is playing")
	// ErrNotJoined means the assistant is not inside a voice chat.
	ErrNotJoined = errors.New("not connected to a voice chat")
)

// LoopMode is the playback repeat mode.
type LoopMode int

const (
	LoopOff LoopMode = iota
	LoopTrack
	LoopQueue
)

// Audio timing constants: Opus frames are 20 ms = 960 samples at 48 kHz.
const (
	frameDuration   = 20 * time.Millisecond
	framesPerPacket = 960
	// Keep enough decoded audio buffered to absorb short network and scheduling
	// stalls without making the per-player memory footprint significant.
	readAheadFrames = 1500
	// Start playback with about a second of audio already decoded.
	prebufferFrames = 50
)

func (m LoopMode) String() string {
	switch m {
	case LoopTrack:
		return "track"
	case LoopQueue:
		return "queue"
	default:
		return "off"
	}
}

// ParseLoopMode maps user input to a loop mode.
func ParseLoopMode(raw string) (LoopMode, bool) {
	switch raw {
	case "", "off", "none", "0":
		return LoopOff, true
	case "track", "one", "song", "1":
		return LoopTrack, true
	case "queue", "all", "2":
		return LoopQueue, true
	default:
		return LoopOff, false
	}
}

// Resolver turns a track page url into a direct audio url.
type Resolver interface {
	StreamURL(ctx context.Context, webpageURL string) (string, error)
}

// Hooks are the chat facing callbacks of a player.
type Hooks interface {
	OnTrackStart(p *Player, t Track)
	OnTrackReady(p *Player, t Track)
	OnQueueEnd(p *Player)
	OnError(p *Player, err error)
}

type trackLoopHooks interface {
	OnTrackLoop(p *Player, t Track)
}

// ChatInfo describes the Telegram chat and its active group call.
type ChatInfo struct {
	ID    int64
	Title string
	Peer  tg.InputPeerClass
	Call  *tg.InputGroupCall
}

// Options configures playback.
type Options struct {
	Volume       int
	MaxQueue     int
	IdleTimeout  time.Duration
	FFmpegPath   string
	AudioBitrate int
	CacheDir     string
	Downloader   AudioDownloader
	Cache        *DownloadCache
}

// Player streams the queue of one chat into its group call.
type Player struct {
	log   *slog.Logger
	res   Resolver
	hooks Hooks
	opts  Options
	chat  ChatInfo
	gc    *calls.GroupCall
	cache *DownloadCache

	mu           sync.Mutex
	queue        *Queue
	current      *Track
	loop         LoopMode
	volume       int
	filter       Filter
	paused       bool
	playing      bool
	stay247      bool
	baseOffset   time.Duration
	sentFrames   int64
	tracksPlayed int
	trackReady   bool
	closed       bool

	// RTP state is kept for the whole player lifetime so a filter/volume
	// restart continues the same stream instead of jumping to a random
	// timestamp (receivers drop audio on such a discontinuity).
	rtpBase   uint32
	rtpSeq    uint16
	rtpFrames uint64

	ctx         context.Context
	cancel      context.CancelFunc
	wake        chan struct{}
	trackCancel context.CancelFunc
	restart     bool
	forceSkip   bool
	closeOnce   sync.Once
	onClose     func(*Player)
}

func newPlayer(
	log *slog.Logger,
	res Resolver,
	hooks Hooks,
	opts Options,
	chat ChatInfo,
	gc *calls.GroupCall,
	onClose func(*Player),
) *Player {
	cache := opts.Cache
	if cache == nil && opts.Downloader != nil {
		if created, err := NewDownloadCache(opts.CacheDir, DefaultMaxCacheBytes, DefaultCacheTTL, opts.Downloader); err == nil {
			cache = created
		} else if log != nil {
			log.Warn("download cache unavailable", "err", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Player{
		log:     log,
		res:     res,
		hooks:   hooks,
		opts:    opts,
		chat:    chat,
		gc:      gc,
		cache:   cache,
		queue:   NewQueue(opts.MaxQueue),
		volume:  opts.Volume,
		filter:  FilterOff,
		ctx:     ctx,
		cancel:  cancel,
		wake:    make(chan struct{}, 1),
		onClose: onClose,
		rtpBase: rand.Uint32(), //nolint:gosec // RTP seed, not security relevant
		rtpSeq:  uint16(rand.Uint32()),
	}
}

func (p *Player) start() { go p.run() }

// ChatID returns the Telegram chat id.
func (p *Player) ChatID() int64 { return p.chat.ID }

// Chat returns the chat info of this player.
func (p *Player) Chat() ChatInfo { return p.chat }

// Enqueue appends tracks to the queue and wakes the playback loop.
func (p *Player) Enqueue(tracks []Track) (int, error) {
	added, _, err := p.EnqueueWithStatus(tracks)
	return added, err
}

// EnqueueWithStatus appends tracks and reports whether playback was idle.
func (p *Player) EnqueueWithStatus(tracks []Track) (int, bool, error) {
	p.mu.Lock()
	startsNow := p.current == nil && p.queue.Len() == 0
	added, err := p.enqueueLocked(tracks)
	startsNow = startsNow && added > 0
	p.mu.Unlock()
	if added > 0 {
		p.signal()
		if !startsNow {
			p.prefetchNextQueuedTrack()
		}
	}
	return added, startsNow, err
}

// EnqueueIfIdle queues tracks only if nothing is currently playing or queued.
func (p *Player) EnqueueIfIdle(tracks []Track) (int, error) {
	p.mu.Lock()
	if p.current != nil || p.queue.Len() != 0 {
		p.mu.Unlock()
		return 0, nil
	}
	added, err := p.enqueueLocked(tracks)
	p.mu.Unlock()
	if added > 0 {
		p.signal()
	}
	return added, err
}

// PlayNow replaces the queue and preempts the current track.
func (p *Player) PlayNow(track Track) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrNotJoined
	}
	p.queue.Clear()
	added, err := p.enqueueLocked([]Track{track})
	if err != nil {
		p.mu.Unlock()
		return err
	}
	cancel := context.CancelFunc(nil)
	if p.current != nil && added > 0 {
		p.forceSkip = true
		p.restart = false
		cancel = p.trackCancel
	}
	startsNow := p.current == nil && added > 0
	p.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if startsNow {
		p.signal()
	}
	return nil
}

func (p *Player) enqueueLocked(tracks []Track) (int, error) {
	added := 0
	var err error
	known := make(map[string]struct{}, p.queue.Len()+1)
	if p.current != nil {
		if key := trackKey(*p.current); key != "" {
			known[key] = struct{}{}
		}
	}
	for _, queued := range p.queue.Snapshot() {
		if key := trackKey(queued); key != "" {
			known[key] = struct{}{}
		}
	}
	for _, t := range tracks {
		key := trackKey(t)
		if key != "" {
			if _, exists := known[key]; exists {
				continue
			}
		}
		if pushErr := p.queue.Push(t); pushErr != nil {
			err = pushErr
			break
		}
		added++
		if key != "" {
			known[key] = struct{}{}
		}
	}
	return added, err
}

func (p *Player) prefetchNextQueuedTrack() {
	p.mu.Lock()
	next, ok := p.queue.Peek()
	p.mu.Unlock()
	if !ok {
		return
	}
	if !next.Live {
		if p.cache != nil {
			go func(track Track) {
				_, _ = p.cache.Prefetch(p.ctx, track)
			}(next)
		} else if prefetcher, ok := p.res.(interface {
			Prefetch(context.Context, string)
		}); ok {
			go prefetcher.Prefetch(p.ctx, next.URL)
		}
	}
}

func (p *Player) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Wake signals the playback loop to reevaluate an idle queue.
func (p *Player) Wake() {
	p.signal()
}

// QueueSnapshot returns a copy of the queued tracks.
func (p *Player) QueueSnapshot() []Track {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queue.Snapshot()
}

// QueueLength returns the number of queued tracks.
func (p *Player) QueueLength() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queue.Len()
}

// Current returns the playing track.
func (p *Player) Current() (Track, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil {
		return Track{}, false
	}
	return *p.current, true
}

// Loop returns the loop mode.
func (p *Player) Loop() LoopMode {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loop
}

// SetLoop changes the loop mode.
func (p *Player) SetLoop(m LoopMode) {
	p.mu.Lock()
	p.loop = m
	p.mu.Unlock()
}

// Volume returns the current volume in percent.
func (p *Player) Volume() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volume
}

// SetVolume changes the volume and restarts the stream at the same position.
func (p *Player) SetVolume(v int) error {
	if v < 0 {
		v = 0
	}
	if v > 200 {
		v = 200
	}
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrNotJoined
	}
	p.volume = v
	active := p.current != nil
	p.mu.Unlock()
	if !active {
		return nil
	}
	return p.restartStream()
}

// Filter returns the active audio filter.
func (p *Player) Filter() Filter {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.filter
}

// SetFilter applies an audio filter preset.
func (p *Player) SetFilter(f Filter) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrNotJoined
	}
	p.filter = f
	active := p.current != nil
	p.mu.Unlock()
	if !active {
		return nil
	}
	return p.restartStream()
}

// Paused reports whether playback is paused.
func (p *Player) Paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// Pause pauses playback, returning false when nothing is playing.
func (p *Player) Pause() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil || p.paused {
		return false
	}
	p.paused = true
	return true
}

// Resume resumes playback, returning false when it was not paused.
func (p *Player) Resume() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil || !p.paused {
		return false
	}
	p.paused = false
	return true
}

// TogglePause flips the pause state and reports the new state.
func (p *Player) TogglePause() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil {
		return false
	}
	p.paused = !p.paused
	return p.paused
}

// Position returns the playback position of the current track.
func (p *Player) Position() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.baseOffset + time.Duration(p.sentFrames)*20*time.Millisecond
}

// restartStream cancels the current stream; the loop restarts it from the
// current position with the new settings.
func (p *Player) restartStream() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return ErrNotJoined
	}
	if p.current == nil {
		p.mu.Unlock()
		return nil
	}
	p.baseOffset = p.baseOffset + time.Duration(p.sentFrames)*20*time.Millisecond
	p.sentFrames = 0
	p.restart = true
	p.forceSkip = false
	p.paused = false
	cancel := p.trackCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// Skip advances the queue, dropping count-1 upcoming tracks as well.
func (p *Player) Skip(count int) (int, error) {
	if count < 1 {
		count = 1
	}
	p.mu.Lock()
	if p.current == nil {
		p.mu.Unlock()
		return 0, ErrNothingPlaying
	}
	removed := 0
	for i := 0; i < count-1; i++ {
		if _, err := p.queue.RemoveAt(0); err != nil {
			break
		}
		removed++
	}
	p.forceSkip = true
	p.restart = false
	cancel := p.trackCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return removed, nil
}

// Stop clears the queue and stops playback.
func (p *Player) Stop() (int, error) {
	p.mu.Lock()
	cleared := p.queue.Clear()
	hadTrack := p.current != nil
	p.current = nil
	p.restart = false
	p.forceSkip = true
	cancel := p.trackCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if !hadTrack && cleared == 0 {
		return 0, ErrNothingPlaying
	}
	return cleared, nil
}

// Seek jumps to d inside the current track.
func (p *Player) Seek(d time.Duration) error {
	if d < 0 {
		d = 0
	}
	p.mu.Lock()
	if p.current == nil {
		p.mu.Unlock()
		return ErrNothingPlaying
	}
	if p.current.Duration > 0 && d >= p.current.Duration {
		p.mu.Unlock()
		return fmt.Errorf("seek beyond the end of the track")
	}
	p.baseOffset = d
	p.sentFrames = 0
	p.restart = true
	p.forceSkip = false
	p.paused = false
	cancel := p.trackCancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// RemoveAt deletes a queued track (zero based index).
func (p *Player) RemoveAt(i int) (Track, error) {
	p.mu.Lock()
	track, err := p.queue.RemoveAt(i)
	p.mu.Unlock()
	return track, err
}

// RemoveQueuedURLs removes matching tracks from the queue and returns how many
// were removed.
func (p *Player) RemoveQueuedURLs(urls []string) int {
	targets := make(map[string]struct{}, len(urls))
	for _, rawURL := range urls {
		if rawURL != "" {
			targets[rawURL] = struct{}{}
		}
	}
	if len(targets) == 0 {
		return 0
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	kept := p.queue.items[:0]
	removed := 0
	for _, track := range p.queue.items {
		if _, ok := targets[track.URL]; ok {
			removed++
			continue
		}
		kept = append(kept, track)
	}
	p.queue.items = kept
	return removed
}

// QueuePositionByURL returns the current zero-based position of a queued track.
func (p *Player) QueuePositionByURL(rawURL string) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, track := range p.queue.items {
		if track.URL == rawURL {
			return i, true
		}
	}
	return 0, false
}

// Move reorders the queue.
func (p *Player) Move(from, to int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.queue.Move(from, to)
}

// Shuffle randomises the queue.
func (p *Player) Shuffle() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queue.Shuffle()
	return p.queue.Len()
}

// Clear empties the queue and returns how many tracks were dropped.
func (p *Player) Clear() int {
	p.mu.Lock()
	cleared := p.queue.Clear()
	p.mu.Unlock()
	return cleared
}

// Stay247 reports whether the assistant stays in the voice chat when idle.
func (p *Player) Stay247() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stay247
}

// SetStay247 toggles 24/7 mode.
func (p *Player) SetStay247(v bool) {
	p.mu.Lock()
	p.stay247 = v
	p.mu.Unlock()
	p.signal()
}

// TracksPlayed returns how many tracks this session completed.
func (p *Player) TracksPlayed() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tracksPlayed
}

// Closed reports whether the player has been shut down.
func (p *Player) Closed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Close leaves the group call and releases the player.
func (p *Player) Close(reason string) {
	p.closeOnce.Do(func() {
		p.log.Info("closing player", "chat", p.chat.ID, "reason", reason)

		p.mu.Lock()
		p.closed = true
		gc := p.gc
		p.gc = nil
		p.current = nil
		p.trackReady = false
		p.queue.Clear()
		cancel := p.trackCancel
		p.mu.Unlock()

		if cancel != nil {
			cancel()
		}
		p.cancel()

		if gc != nil {
			leaveCtx, leaveCancel := context.WithTimeout(context.Background(), 15*time.Second)
			go func() {
				defer leaveCancel()
				if err := gc.Leave(leaveCtx); err != nil {
					p.log.Warn("could not leave group call", "chat", p.chat.ID, "err", err)
				}
			}()
		}
		if p.onClose != nil {
			p.onClose(p)
		}
	})
}

// run is the playback loop: it plays tracks back to back until the player is
// closed.
func (p *Player) run() {
	suppressQueueEnd := false
	for {
		if p.ctx.Err() != nil {
			return
		}

		p.mu.Lock()
		if p.current == nil {
			track, ok := p.queue.Pop()
			if !ok {
				p.playing = false
				if suppressQueueEnd {
					suppressQueueEnd = false
					p.mu.Unlock()
					if p.idleWait() {
						return
					}
					continue
				}
				p.mu.Unlock()
				p.hooks.OnQueueEnd(p)
				if p.idleWait() {
					return
				}
				continue
			}
			p.current = &track
			p.forceSkip = false
			select {
			case <-p.wake:
			default:
			}
			p.trackReady = false
			p.baseOffset = 0
			p.sentFrames = 0
			p.paused = false
			p.playing = true
			suppressQueueEnd = false
			p.mu.Unlock()
			p.hooks.OnTrackStart(p, track)
			continue
		}
		if p.forceSkip && p.trackCancel == nil {
			p.forceSkip = false
			p.current = nil
			p.playing = false
			p.mu.Unlock()
			continue
		}
		current := *p.current
		p.mu.Unlock()

		err := p.streamTrack(current)
		completed := err == nil

		p.mu.Lock()
		if p.restart {
			p.restart = false
			p.forceSkip = false
			p.mu.Unlock()
			continue
		}
		forceSkip := p.forceSkip
		p.forceSkip = false
		looped := false
		if completed {
			p.tracksPlayed++
		}
		switch {
		case forceSkip, !completed:
			p.current = nil
		case p.loop == LoopTrack:
			// keep current so it is played again
			looped = true
		case p.loop == LoopQueue:
			if p.current != nil {
				_ = p.queue.Push(*p.current)
			}
			p.current = nil
		default:
			p.current = nil
		}
		p.playing = p.current != nil
		p.mu.Unlock()

		if looped {
			if hook, ok := p.hooks.(trackLoopHooks); ok {
				hook.OnTrackLoop(p, current)
			}
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			p.log.Warn("stream failed", "chat", p.chat.ID, "title", current.Title, "err", err)
			p.hooks.OnError(p, err)
			if !forceSkip {
				suppressQueueEnd = true
			}
		}
	}
}

// idleWait blocks while the queue is empty. It returns true when the player
// has been closed.
func (p *Player) idleWait() bool {
	p.mu.Lock()
	stay := p.stay247
	timeout := p.opts.IdleTimeout
	p.mu.Unlock()

	var timeoutCh <-chan time.Time
	if !stay && timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		timeoutCh = timer.C
	}

	select {
	case <-p.ctx.Done():
		return true
	case <-p.wake:
		return false
	case <-timeoutCh:
		p.mu.Lock()
		idle := p.current == nil && p.queue.Len() == 0 && !p.stay247
		p.mu.Unlock()
		if !idle {
			return false
		}
		p.log.Info("leaving voice chat after idle timeout", "chat", p.chat.ID)
		p.Close("idle timeout")
		return true
	}
}

// streamTrack resolves, transcodes and streams one track as 20 ms Opus RTP
// frames. It returns nil when the track finished normally.
func (p *Player) streamTrack(track Track) error {
	p.mu.Lock()
	gc := p.gc
	volume := p.volume
	filters := p.filter.Chain()
	offset := p.baseOffset
	p.sentFrames = 0
	p.mu.Unlock()

	if gc == nil {
		return ErrNotJoined
	}

	ctx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	p.mu.Lock()
	p.trackCancel = cancel
	preempt := p.forceSkip || p.closed || p.current == nil || trackKey(*p.current) != trackKey(track)
	p.mu.Unlock()
	if preempt {
		cancel()
		return context.Canceled
	}
	defer func() {
		p.mu.Lock()
		p.trackCancel = nil
		p.mu.Unlock()
	}()
	p.prefetchNextQueuedTrack()

	sourceURL := ""
	localPlayback := false
	cacheAcquired := false
	cacheFallbackAllowed := true
	if p.cache != nil && !track.Live {
		if path, ok := p.cache.Acquire(track); ok {
			sourceURL = path
			localPlayback = true
			cacheAcquired = true
			p.log.Info("adaptive playback selected cached download", "chat", p.chat.ID, "title", track.Title)
		}
	}
	releaseCached := func() {
		if cacheAcquired {
			p.cache.Release(track)
			cacheAcquired = false
		}
	}
	defer releaseCached()

	if track.TelegramDocument != nil && !localPlayback {
		if p.cache == nil {
			return errors.New("Telegram profile audio cache is unavailable")
		}
		if _, downloadErr := p.cache.Download(ctx, track); downloadErr != nil {
			return fmt.Errorf("download Telegram profile audio: %w", downloadErr)
		}
		if path, ok := p.cache.Acquire(track); ok {
			sourceURL = path
			localPlayback = true
			cacheAcquired = true
		} else {
			return errors.New("Telegram profile audio was evicted before playback")
		}
	}

	var streamURL string
	var err error
	if localPlayback {
		streamURL = sourceURL
	} else if track.TelegramDocument != nil {
		err = errors.New("Telegram profile audio is not cached")
	} else {
		streamURL, err = p.res.StreamURL(ctx, track.URL)
		if err != nil {
			p.log.Warn("direct stream resolution failed", "chat", p.chat.ID, "title", track.Title, "err", err)
		} else {
			p.log.Info("adaptive playback selected direct stream", "chat", p.chat.ID, "title", track.Title)
		}
	}
	// Cached next tracks are downloaded by prefetchNextQueuedTrack. Stream URL
	// prefetch is intentionally omitted here: it would compete with the
	// cache download and add duplicate yt-dlp work.

	startAudio := func(input string, seek time.Duration) (*audio.Stream, error) {
		return audio.Start(ctx, p.opts.FFmpegPath, input, audio.Options{
			Volume:  volume,
			Offset:  seek,
			Filters: filters,
			Bitrate: p.opts.AudioBitrate,
		})
	}
	startAtOffset := func(input string) (*audio.Stream, error) {
		started, startErr := startAudio(input, offset)
		if startErr != nil && offset > 0 && ctx.Err() == nil {
			p.log.Warn("seek failed, restarting track from the beginning", "chat", p.chat.ID, "offset", offset, "err", startErr)
			offset = 0
			p.mu.Lock()
			p.baseOffset = 0
			p.sentFrames = 0
			p.mu.Unlock()
			started, startErr = startAudio(input, 0)
		}
		return started, startErr
	}

	var stream *audio.Stream
	if streamURL != "" {
		stream, err = startAtOffset(streamURL)
	} else {
		err = fmt.Errorf("resolve stream: %w", err)
	}
	if err != nil && localPlayback && ctx.Err() == nil {
		releaseCached()
		if invalidateErr := p.cache.Invalidate(track); invalidateErr != nil {
			cacheFallbackAllowed = false
			p.log.Warn("could not invalidate failed cached audio", "chat", p.chat.ID, "title", track.Title, "err", invalidateErr)
		}
		localPlayback = false
		if track.TelegramDocument != nil {
			if cacheFallbackAllowed {
				if _, downloadErr := p.cache.Download(ctx, track); downloadErr == nil {
					if downloaded, ok := p.cache.Acquire(track); ok {
						cacheAcquired = true
						localPlayback = true
						stream, err = startAtOffset(downloaded)
					} else {
						err = errors.New("redownloaded profile audio was evicted before playback")
					}
				} else {
					err = fmt.Errorf("redownload Telegram profile audio: %w", downloadErr)
				}
			}
		} else {
			streamURL, err = p.res.StreamURL(ctx, track.URL)
			if err == nil {
				stream, err = startAtOffset(streamURL)
			}
		}
		if err != nil {
			p.log.Warn("cached audio failed; attempting recovery", "chat", p.chat.ID, "title", track.Title, "err", err)
		}
	}
	if err != nil && !localPlayback && track.TelegramDocument == nil && !track.Live && p.cache != nil && ctx.Err() == nil {
		// Direct resolution or FFmpeg startup failed. Refresh once, then use
		// the complete-download fallback; no user-facing mode switch is needed.
		if invalidator, ok := p.res.(interface{ InvalidateStreamURL(string) }); ok {
			invalidator.InvalidateStreamURL(track.URL)
		}
		refreshed, refreshErr := p.res.StreamURL(ctx, track.URL)
		if refreshErr == nil {
			stream, err = startAtOffset(refreshed)
		}
		if err != nil && cacheFallbackAllowed {
			p.log.Warn("direct streaming unavailable; switching to download fallback", "chat", p.chat.ID, "title", track.Title)
			_, downloadErr := p.cache.Download(ctx, track)
			if downloadErr == nil {
				if downloaded, ok := p.cache.Acquire(track); ok {
					cacheAcquired = true
					localPlayback = true
					stream, err = startAtOffset(downloaded)
					if err == nil {
						p.log.Info("adaptive playback selected download fallback", "chat", p.chat.ID, "title", track.Title)
					} else {
						releaseCached()
						if invalidateErr := p.cache.Invalidate(track); invalidateErr != nil {
							cacheFallbackAllowed = false
							p.log.Warn("could not invalidate failed downloaded audio", "chat", p.chat.ID, "title", track.Title, "err", invalidateErr)
						}
						localPlayback = false
						if refreshed, refreshErr := p.res.StreamURL(ctx, track.URL); refreshErr == nil {
							stream, err = startAtOffset(refreshed)
						}
					}
				} else {
					err = errors.New("downloaded audio was evicted before playback")
				}
			} else {
				err = fmt.Errorf("direct streaming and download fallback failed: %w", downloadErr)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("start stream: %w", err)
	}
	defer func() {
		if stream != nil {
			stream.Close()
		}
	}()
	if offset > 0 {
		p.log.Info("stream restarted at offset", "chat", p.chat.ID, "offset", offset.Round(time.Second))
	}

	// Decode ahead of playback: a slow HTTP read then no longer starves the
	// RTP sender, which is what made the audio stutter and lag.
	type readResult struct {
		packet []byte
		err    error
	}
	packets := make(chan readResult, readAheadFrames)
	packetCh := packets
	initialPacketCh := packetCh
	go func() {
		defer close(initialPacketCh)
		for {
			packet, err := stream.NextPacket()
			if err != nil {
				select {
				case initialPacketCh <- readResult{err: err}:
				case <-ctx.Done():
				}
				return
			}
			select {
			case initialPacketCh <- readResult{packet: packet}:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Wait for a lead before the first packet goes out.
	prebufferDeadline := time.Now().Add(2 * time.Second)
	for len(packets) < prebufferFrames && time.Now().Before(prebufferDeadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(frameDuration):
		}
	}

	marker := true
	nextSend := time.Now()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		var res readResult
		var ok bool
		select {
		case <-ctx.Done():
			return ctx.Err()
		case res, ok = <-packets:
			if !ok {
				return nil
			}
		}
		if res.err != nil {
			if errors.Is(res.err, io.EOF) {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			recoverOffset := p.Position()
			stream.Close()
			if localPlayback {
				cacheFallbackAllowed = track.TelegramDocument != nil
				releaseCached()
				if invalidateErr := p.cache.Invalidate(track); invalidateErr != nil {
					cacheFallbackAllowed = false
					p.log.Warn("could not invalidate failed cached audio", "chat", p.chat.ID, "title", track.Title, "err", invalidateErr)
				}
				localPlayback = false
			}
			p.log.Warn("mid-playback stream failure; attempting position-preserving recovery",
				"chat", p.chat.ID, "title", track.Title, "position", recoverOffset.Round(time.Second), "err", res.err)

			recovered := false
			if !localPlayback && track.TelegramDocument == nil && p.res != nil {
				if invalidator, ok := p.res.(interface{ InvalidateStreamURL(string) }); ok {
					invalidator.InvalidateStreamURL(track.URL)
				}
				if refreshed, refreshErr := p.res.StreamURL(ctx, track.URL); refreshErr == nil {
					if replacement, startErr := startAudio(refreshed, recoverOffset); startErr == nil {
						stream = replacement
						recovered = true
						p.log.Info("mid-playback direct stream refreshed", "chat", p.chat.ID, "position", recoverOffset.Round(time.Second))
					}
				}
			}
			if !recovered && !track.Live && p.cache != nil && cacheFallbackAllowed {
				if _, downloadErr := p.cache.Download(ctx, track); downloadErr == nil {
					if downloaded, ok := p.cache.Acquire(track); ok {
						cacheAcquired = true
						localPlayback = true
						if replacement, startErr := startAudio(downloaded, recoverOffset); startErr == nil {
							stream = replacement
							recovered = true
							p.log.Info("mid-playback recovered from download cache", "chat", p.chat.ID, "position", recoverOffset.Round(time.Second))
						} else {
							releaseCached()
							if invalidateErr := p.cache.Invalidate(track); invalidateErr != nil {
								cacheFallbackAllowed = false
								p.log.Warn("could not invalidate failed download cache", "chat", p.chat.ID, "title", track.Title, "err", invalidateErr)
							}
							localPlayback = false
						}
					}
				}
			}
			if !recovered {
				return fmt.Errorf("read opus packet and recovery failed: %w (%s)", res.err, stream.Diagnostics())
			}

			packets = make(chan readResult, readAheadFrames)
			packetCh = packets
			recoveryPacketCh := packetCh
			go func() {
				defer close(recoveryPacketCh)
				for {
					packet, packetErr := stream.NextPacket()
					if packetErr != nil {
						select {
						case recoveryPacketCh <- readResult{err: packetErr}:
						case <-ctx.Done():
						}
						return
					}
					select {
					case recoveryPacketCh <- readResult{packet: packet}:
					case <-ctx.Done():
						return
					}
				}
			}()
			continue
		}
		if err := p.waitWhilePaused(ctx); err != nil {
			return err
		}

		// Pace on absolute deadlines and rebase when late. Catching up by
		// sending several packets back-to-back causes audible glitches.
		nextSend = nextFrameDeadline(nextSend, time.Now())
		if wait := time.Until(nextSend); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		// One frame is always 960 samples at 48 kHz and the counters continue
		// across restarts, so the receiver never sees a timestamp jump.
		timestamp := p.rtpBase + uint32(p.rtpFrames*framesPerPacket)
		p.rtpFrames++
		p.rtpSeq++
		sequence := p.rtpSeq
		err := gc.WriteAudio(&rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				Marker:         marker,
				PayloadType:    111,
				SequenceNumber: sequence,
				Timestamp:      timestamp,
			},
			Payload: res.packet,
		})
		if err != nil {
			if errors.Is(err, io.ErrClosedPipe) {
				return nil
			}
			return fmt.Errorf("write audio: %w", err)
		}
		marker = false

		p.mu.Lock()
		p.sentFrames++
		trackReady := !p.trackReady
		p.trackReady = true
		p.mu.Unlock()
		if trackReady {
			p.hooks.OnTrackReady(p, track)
		}
	}
}

func nextFrameDeadline(previous, now time.Time) time.Time {
	next := previous.Add(frameDuration)
	if next.Before(now) {
		return now
	}
	return next
}

func (p *Player) waitWhilePaused(ctx context.Context) error {
	for {
		p.mu.Lock()
		paused := p.paused && !p.closed
		p.mu.Unlock()
		if !paused {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
