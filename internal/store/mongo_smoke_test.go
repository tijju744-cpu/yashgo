// Yash Go Music Bot
// File: internal/store/mongo_smoke_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
)

func TestMongoRoundTrip(t *testing.T) {
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		t.Skip("MONGODB_URI is not set")
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	s, err := newMongoStore(uri, "musicbot_selftest", log)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() {
		_ = s.client.Database("musicbot_selftest").Drop(context.Background())
		_ = s.Close(context.Background())
	}()

	if err := s.Update(42, func(c *Chat) {
		c.Volume = 55
		c.Stay247 = true
		c.Loop = "queue"
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	s.IncPlayed(42)
	s.IncPlayed(42)

	if got := s.Get(42); got.Volume != 55 || !got.Stay247 || got.Loop != "queue" || got.TracksPlayed != 2 {
		t.Fatalf("cache round trip mismatch: %+v", got)
	}

	fresh, err := newMongoStore(uri, "musicbot_selftest", log)
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	defer fresh.Close(context.Background())

	got := fresh.Get(42)
	if got.Volume != 55 || !got.Stay247 || got.Loop != "queue" {
		t.Fatalf("persisted round trip mismatch: %+v", got)
	}
	t.Logf("mongo persisted: %+v", got)
}
