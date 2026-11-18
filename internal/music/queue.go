// Yash Go Music Bot
// File: internal/music/queue.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"errors"
	"math/rand"
	"time"
)

var (
	// ErrQueueFull is returned when the queue reached its size limit.
	ErrQueueFull = errors.New("queue is full")
	// ErrNoSuchItem is returned for out of range queue indexes.
	ErrNoSuchItem = errors.New("no such queue item")
)

// Queue is a plain FIFO of tracks. It is not safe for concurrent use on its
// own: the owning Player guards it with its mutex.
type Queue struct {
	items []Track
	max   int
}

// NewQueue creates a queue that holds at most max tracks.
func NewQueue(max int) *Queue {
	if max <= 0 {
		max = 1000
	}
	return &Queue{max: max}
}

// Len returns the number of queued tracks.
func (q *Queue) Len() int { return len(q.items) }

// Max returns the configured queue limit.
func (q *Queue) Max() int { return q.max }

// Push appends a track at the end of the queue.
func (q *Queue) Push(t Track) error {
	if len(q.items) >= q.max {
		return ErrQueueFull
	}
	q.items = append(q.items, t)
	return nil
}

// PushFront inserts a track right after the current one.
func (q *Queue) PushFront(t Track) error {
	if len(q.items) >= q.max {
		return ErrQueueFull
	}
	q.items = append([]Track{t}, q.items...)
	return nil
}

// Pop removes and returns the first track.
func (q *Queue) Pop() (Track, bool) {
	if len(q.items) == 0 {
		return Track{}, false
	}
	t := q.items[0]
	q.items = q.items[1:]
	return t, true
}

// Peek returns the first track without removing it.
func (q *Queue) Peek() (Track, bool) {
	if len(q.items) == 0 {
		return Track{}, false
	}
	return q.items[0], true
}

// At returns the track at a zero based index.
func (q *Queue) At(i int) (Track, error) {
	if i < 0 || i >= len(q.items) {
		return Track{}, ErrNoSuchItem
	}
	return q.items[i], nil
}

// Snapshot returns a copy of the queued tracks.
func (q *Queue) Snapshot() []Track {
	out := make([]Track, len(q.items))
	copy(out, q.items)
	return out
}

// RemoveAt deletes the track at a zero based index.
func (q *Queue) RemoveAt(i int) (Track, error) {
	if i < 0 || i >= len(q.items) {
		return Track{}, ErrNoSuchItem
	}
	t := q.items[i]
	q.items = append(q.items[:i], q.items[i+1:]...)
	return t, nil
}

// Move repositions a track inside the queue.
func (q *Queue) Move(from, to int) error {
	if from < 0 || from >= len(q.items) || to < 0 || to >= len(q.items) {
		return ErrNoSuchItem
	}
	if from == to {
		return nil
	}
	t := q.items[from]
	q.items = append(q.items[:from], q.items[from+1:]...)
	q.items = append(q.items[:to], append([]Track{t}, q.items[to:]...)...)
	return nil
}

// Shuffle randomises the queue order.
func (q *Queue) Shuffle() {
	rand.Shuffle(len(q.items), func(i, j int) {
		q.items[i], q.items[j] = q.items[j], q.items[i]
	})
}

// Clear empties the queue and returns the old length.
func (q *Queue) Clear() int {
	n := len(q.items)
	q.items = nil
	return n
}

// Duration sums the duration of every known track.
func (q *Queue) Duration() time.Duration {
	var total time.Duration
	for _, t := range q.items {
		total += t.Duration
	}
	return total
}
