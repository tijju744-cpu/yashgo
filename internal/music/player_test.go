// Yash Go Music Bot
// File: internal/music/player_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

type playbackErrorHooks struct {
	err      chan error
	queueEnd chan struct{}
	started  chan struct{}
}

func (h playbackErrorHooks) OnTrackStart(*Player, Track) {
	h.started <- struct{}{}
}
func (h playbackErrorHooks) OnTrackReady(*Player, Track) {}
func (h playbackErrorHooks) OnQueueEnd(*Player) {
	select {
	case h.queueEnd <- struct{}{}:
	default:
	}
}
func (h playbackErrorHooks) OnError(_ *Player, err error) {
	h.err <- err
}

type prefetchTestResolver struct {
	prefetched chan string
}

func (r *prefetchTestResolver) StreamURL(_ context.Context, webpageURL string) (string, error) {
	return webpageURL, nil
}

func (r *prefetchTestResolver) Prefetch(ctx context.Context, webpageURL string) {
	select {
	case r.prefetched <- webpageURL:
	case <-ctx.Done():
	}
}

func TestEnqueuePrefetchesNextTrack(t *testing.T) {
	resolver := &prefetchTestResolver{prefetched: make(chan string, 1)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	player := newPlayer(log, resolver, nil, Options{}, ChatInfo{}, nil, nil)
	player.current = &Track{URL: "https://youtu.be/current-song"}
	t.Cleanup(func() { player.Close("test cleanup") })

	if _, err := player.Enqueue([]Track{
		{URL: "https://youtu.be/next-song"},
		{URL: "https://youtu.be/later-song"},
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-resolver.prefetched:
		if got != "https://youtu.be/next-song" {
			t.Fatalf("prefetched %q, want next queued track", got)
		}
	case <-time.After(time.Second):
		t.Fatal("next queued track was not prefetched")
	}
}

func TestRemoveQueuedURLsAndFindPosition(t *testing.T) {
	player := newPlayer(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, nil, Options{}, ChatInfo{}, nil, nil)
	t.Cleanup(func() { player.Close("test cleanup") })
	tracks := []Track{
		{URL: "https://youtu.be/one"},
		{URL: "https://youtu.be/two"},
		{URL: "https://youtu.be/three"},
	}
	if _, err := player.Enqueue(tracks); err != nil {
		t.Fatal(err)
	}

	if position, ok := player.QueuePositionByURL(tracks[2].URL); !ok || position != 2 {
		t.Fatalf("position = %d, found = %t; want 2, true", position, ok)
	}
	removed := player.RemoveQueuedURLs([]string{tracks[0].URL, tracks[2].URL, "https://youtu.be/missing"})
	if removed != 2 {
		t.Fatalf("removed %d tracks, want 2", removed)
	}
	got := player.QueueSnapshot()
	if len(got) != 1 || got[0].URL != tracks[1].URL {
		t.Fatalf("remaining queue = %#v, want only %q", got, tracks[1].URL)
	}
	if _, ok := player.QueuePositionByURL(tracks[2].URL); ok {
		t.Fatal("removed track still has a queue position")
	}
}

func TestNextFrameDeadlineRebasesLatePackets(t *testing.T) {
	now := time.Unix(100, 0)
	deadline := nextFrameDeadline(now.Add(-100*time.Millisecond), now)
	if !deadline.Equal(now) {
		t.Fatalf("late packet deadline = %v, want %v", deadline, now)
	}
	if next := nextFrameDeadline(deadline, now); !next.Equal(now.Add(frameDuration)) {
		t.Fatalf("following packet deadline = %v, want %v", next, now.Add(frameDuration))
	}
}

func TestPlaybackErrorDoesNotTriggerAutoplayQueueEnd(t *testing.T) {
	hooks := playbackErrorHooks{
		err:      make(chan error, 1),
		queueEnd: make(chan struct{}, 1),
		started:  make(chan struct{}, 1),
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	player := newPlayer(log, nil, hooks, Options{IdleTimeout: time.Hour}, ChatInfo{ID: 42}, nil, nil)
	t.Cleanup(func() { player.Close("test cleanup") })

	if _, err := player.Enqueue([]Track{{URL: "https://youtu.be/failing-track"}}); err != nil {
		t.Fatal(err)
	}
	player.start()

	select {
	case <-hooks.started:
	case <-time.After(2 * time.Second):
		t.Fatal("track did not start")
	}

	select {
	case err := <-hooks.err:
		if err == nil {
			t.Fatal("playback error hook received nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("playback error was not reported")
	}

	select {
	case <-hooks.queueEnd:
		t.Fatal("queue end hook ran after a playback error")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestEnqueueSkipsTracksAlreadyPlayingOrQueued(t *testing.T) {
	player := &Player{
		current: &Track{URL: "https://www.youtube.com/watch?v=current-song&si=first"},
		queue:   NewQueue(10),
		wake:    make(chan struct{}, 1),
	}
	if err := player.queue.Push(Track{URL: "https://youtu.be/queued-song"}); err != nil {
		t.Fatal(err)
	}

	added, startsNow, err := player.EnqueueWithStatus([]Track{
		{URL: "https://youtu.be/current-song?feature=shared"},
		{URL: "https://youtube.com/watch?v=queued-song"},
		{URL: "https://youtu.be/new-song"},
		{URL: "https://www.youtube.com/watch?v=new-song&si=another"},
	})
	if err != nil {
		t.Fatalf("Enqueue returned an error: %v", err)
	}
	if added != 1 {
		t.Fatalf("Enqueue added %d tracks, want 1", added)
	}
	if startsNow {
		t.Fatal("tracks should not start immediately while another track is playing")
	}
	if got := player.QueueLength(); got != 2 {
		t.Fatalf("queue length = %d, want 2", got)
	}
}

func TestEnqueueWithStatusStartsIdlePlayer(t *testing.T) {
	player := &Player{
		queue: NewQueue(10),
		wake:  make(chan struct{}, 1),
	}

	added, startsNow, err := player.EnqueueWithStatus([]Track{{URL: "https://youtu.be/requested-song"}})
	if err != nil {
		t.Fatalf("EnqueueWithStatus returned an error: %v", err)
	}
	if added != 1 {
		t.Fatalf("EnqueueWithStatus added %d tracks, want 1", added)
	}
	if !startsNow {
		t.Fatal("track should start immediately when the player is idle")
	}
}

func TestAudioSettingsCanBeChangedWhilePlayerIsIdle(t *testing.T) {
	player := &Player{queue: NewQueue(10)}
	if err := player.SetVolume(0); err != nil {
		t.Fatalf("SetVolume while idle: %v", err)
	}
	if got := player.Volume(); got != 0 {
		t.Fatalf("idle volume = %d, want 0", got)
	}
	if err := player.SetFilter(FilterBassboost); err != nil {
		t.Fatalf("SetFilter while idle: %v", err)
	}
	if got := player.Filter(); got != FilterBassboost {
		t.Fatalf("idle filter = %q, want %q", got, FilterBassboost)
	}
}

func TestPlayNowReplacesQueueAndRequestsCurrentTrackSkip(t *testing.T) {
	player := &Player{
		current: &Track{URL: "https://youtu.be/current"},
		queue:   NewQueue(10),
		wake:    make(chan struct{}, 1),
	}
	if err := player.queue.Push(Track{URL: "https://youtu.be/old-queued"}); err != nil {
		t.Fatal(err)
	}
	if err := player.PlayNow(Track{URL: "https://youtu.be/lofi"}); err != nil {
		t.Fatalf("PlayNow: %v", err)
	}
	items := player.QueueSnapshot()
	if len(items) != 1 || trackKey(items[0]) != trackKey(Track{URL: "https://youtu.be/lofi"}) {
		t.Fatalf("queue after PlayNow = %#v, want only lofi", items)
	}
	if !player.forceSkip {
		t.Fatal("PlayNow did not request preemption of the current track")
	}
}

func TestEnqueueIfIdleDoesNotJumpAheadOfQueuedTracks(t *testing.T) {
	player := &Player{
		queue: NewQueue(10),
		wake:  make(chan struct{}, 1),
	}
	if _, err := player.Enqueue([]Track{{URL: "https://youtu.be/requested-song"}}); err != nil {
		t.Fatal(err)
	}

	added, err := player.EnqueueIfIdle([]Track{{URL: "https://youtu.be/channel-song"}})
	if err != nil {
		t.Fatalf("EnqueueIfIdle returned an error: %v", err)
	}
	if added != 0 {
		t.Fatalf("EnqueueIfIdle added %d tracks, want 0", added)
	}
	items := player.QueueSnapshot()
	if len(items) != 1 || trackKey(items[0]) != trackKey(Track{URL: "https://youtu.be/requested-song"}) {
		t.Fatalf("queue = %#v, want only the requested track", items)
	}
}
