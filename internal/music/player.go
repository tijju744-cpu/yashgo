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
	// readAheadFrames is how much decoded audio is buffered in front of the
	// sender (10 s), so a slow yt-dlp/HTTP read cannot starve the RTP stream.
	readAheadFrames = 500
	// prebufferFrames adds a short lead without delaying the first audible frame.
	prebufferFrames = 10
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
	Volume      int
	MaxQueue    int
	IdleTimeout time.Duration
	FFmpegPath  string
}

// Player streams the queue of one chat into its group call.
type Player struct {
	log   *slog.Logger
	res   Resolver
	hooks Hooks
	opts  Options
	chat  ChatInfo
	gc    *calls.GroupCall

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
	if opts.Volume <= 0 {
		opts.Volume = 80
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Player{
		log:     log,
		res:     res,
		hooks:   hooks,
		opts:    opts,
		chat:    chat,
		gc:      gc,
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
		p.prefetchNextQueuedTrack()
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
		p.prefetchNextQueuedTrack()
	}
	return added, err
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
	prefetcher, ok := p.res.(interface {
		Prefetch(context.Context, string)
	})
	if !ok {
		return
	}
	p.mu.Lock()
	next, ok := p.queue.Peek()
	p.mu.Unlock()
	if !ok {
		return
	}
	go prefetcher.Prefetch(p.ctx, next.URL)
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
	p.volume = v
	p.mu.Unlock()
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
	p.filter = f
	p.mu.Unlock()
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
	if p.current == nil {
		p.mu.Unlock()
		return ErrNothingPlaying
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
	defer p.mu.Unlock()
	return p.queue.RemoveAt(i)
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
	defer p.mu.Unlock()
	return p.queue.Clear()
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
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.trackCancel = nil
		p.mu.Unlock()
	}()

	streamURL, err := p.res.StreamURL(ctx, track.URL)
	if err != nil {
		return fmt.Errorf("resolve stream: %w", err)
	}
	// Warm up the next few tracks while this one streams, so skips are instant.
	if pf, ok := p.res.(interface {
		Prefetch(context.Context, string)
	}); ok {
		for i, item := range p.QueueSnapshot() {
			if i >= 3 {
				break
			}
			go pf.Prefetch(p.ctx, item.URL)
		}
	}

	stream, err := audio.Start(ctx, p.opts.FFmpegPath, streamURL, audio.Options{
		Volume:  volume,
		Offset:  offset,
		Filters: filters,
	})
	if err != nil && offset > 0 && ctx.Err() == nil {
		// A seek can fail on odd streams; never leave the listener with silence.
		p.log.Warn("seek failed, restarting track from the beginning", "chat", p.chat.ID, "offset", offset, "err", err)
		offset = 0
		p.mu.Lock()
		p.baseOffset = 0
		p.sentFrames = 0
		p.mu.Unlock()
		stream, err = audio.Start(ctx, p.opts.FFmpegPath, streamURL, audio.Options{
			Volume:  volume,
			Offset:  0,
			Filters: filters,
		})
	}
	if err != nil {
		return fmt.Errorf("start stream: %w", err)
	}
	defer stream.Close()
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
	go func() {
		defer close(packets)
		for {
			packet, err := stream.NextPacket()
			if err != nil {
				select {
				case packets <- readResult{err: err}:
				case <-ctx.Done():
				}
				return
			}
			select {
			case packets <- readResult{packet: packet}:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Wait for a lead before the first packet goes out.
	prebufferDeadline := time.Now().Add(time.Second)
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
			return fmt.Errorf("read opus packet: %w (%s)", res.err, stream.Diagnostics())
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
