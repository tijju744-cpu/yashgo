// Yash Go Music Bot
// File: internal/music/player_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import "testing"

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
