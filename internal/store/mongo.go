// Yash Go Music Bot
// File: internal/store/mongo.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// mongoDoc is one chat document: "_id" is the Telegram chat id.
type mongoDoc struct {
	ID   int64 `bson:"_id"`
	Chat `bson:",inline"`
}

type mongoStore struct {
	log    *slog.Logger
	client *mongo.Client
	coll   *mongo.Collection

	writeMu sync.Mutex
	mu      sync.RWMutex
	cache   map[int64]Chat
}

func newMongoStore(uri, database string, log *slog.Logger) (*mongoStore, error) {
	if database == "" {
		database = "musicbot"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	client, err := mongo.Connect(ctx, options.Client().
		ApplyURI(uri).
		SetServerSelectionTimeout(15*time.Second).
		SetConnectTimeout(15*time.Second).
		SetAppName("telegram-musicbot"))
	if err != nil {
		return nil, fmt.Errorf("mongo: connect: %w", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, fmt.Errorf("mongo: ping: %w", err)
	}

	s := &mongoStore{
		log:    log,
		client: client,
		coll:   client.Database(database).Collection("chats"),
		cache:  map[int64]Chat{},
	}
	if err := s.load(ctx, database); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}
	log.Info("mongodb connected", "database", database, "collection", "chats", "chats", len(s.cache))
	return s, nil
}

func (s *mongoStore) Name() string { return "mongodb" }

func (s *mongoStore) load(ctx context.Context, database string) error {
	cursor, err := s.coll.Find(ctx, bson.M{})
	if err != nil {
		return fmt.Errorf("mongo: load chats from %q: %w", database, err)
	}
	defer cursor.Close(ctx)

	var docs []mongoDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return fmt.Errorf("mongo: decode chats: %w", err)
	}
	s.mu.Lock()
	for _, doc := range docs {
		s.cache[doc.ID] = doc.Chat
	}
	s.mu.Unlock()
	return nil
}

func (s *mongoStore) Get(chatID int64) Chat {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneChat(s.cache[chatID])
}

func (s *mongoStore) ChatIDs() []int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ids := make([]int64, 0, len(s.cache))
	for id := range s.cache {
		if id != 0 {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (s *mongoStore) RegisterChat(chatID int64) error {
	if chatID == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.Lock()
	if _, exists := s.cache[chatID]; exists {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := s.coll.UpdateOne(ctx,
		bson.M{"_id": chatID},
		bson.M{"$setOnInsert": bson.M{"volume": 0}},
		options.Update().SetUpsert(true),
	)
	if err != nil {
		return fmt.Errorf("mongo: register chat %d: %w", chatID, err)
	}
	s.mu.Lock()
	if _, exists := s.cache[chatID]; !exists {
		s.cache[chatID] = Chat{}
	}
	s.mu.Unlock()
	return nil
}

func (s *mongoStore) SudoIDs() []int64 {
	return append([]int64(nil), s.Get(0).AuthUsers...)
}

func (s *mongoStore) SetSudoIDs(ids []int64) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	copied := append([]int64{}, ids...)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := s.coll.UpdateOne(ctx,
		bson.M{"_id": int64(0)},
		bson.M{"$set": bson.M{"auth_users": copied}},
		options.Update().SetUpsert(true),
	)
	if err != nil {
		return fmt.Errorf("mongo: save sudo users: %w", err)
	}
	s.mu.Lock()
	chat := s.cache[0]
	chat.AuthUsers = copied
	s.cache[0] = chat
	s.mu.Unlock()
	return nil
}

func (s *mongoStore) Update(chatID int64, mutate func(*Chat)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	s.mu.RLock()
	chat := cloneChat(s.cache[chatID])
	s.mu.RUnlock()
	mutate(&chat)

	fields, err := mongoChatUpdateFields(chat)
	if err != nil {
		return fmt.Errorf("mongo: encode chat %d: %w", chatID, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err = s.coll.UpdateOne(ctx,
		bson.M{"_id": chatID},
		bson.M{"$set": fields},
		options.Update().SetUpsert(true),
	)
	if err != nil {
		return fmt.Errorf("mongo: save chat %d: %w", chatID, err)
	}
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[int64]Chat{}
	}
	s.cache[chatID] = cloneChat(chat)
	s.mu.Unlock()
	return nil
}

func mongoChatUpdateFields(chat Chat) (bson.M, error) {
	raw, err := bson.Marshal(chat)
	if err != nil {
		return nil, err
	}
	var fields bson.M
	if err := bson.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	fields["volume"] = chat.Volume
	fields["volume_set"] = chat.VolumeSet
	fields["voice_call_id"] = chat.VoiceCallID
	fields["auth_users"] = append([]int64{}, chat.AuthUsers...)
	fields["lang"] = chat.Lang
	fields["loop"] = chat.Loop
	fields["channel_play"] = chat.ChannelPlay
	fields["filter"] = chat.Filter
	fields["tracks_played"] = chat.TracksPlayed
	fields["stay_247"] = chat.Stay247
	fields["auto_play"] = chat.AutoPlay
	fields["auto_play_pending"] = chat.AutoPlayPending
	fields["mood_enabled"] = chat.MoodEnabled
	fields["log_enabled"] = chat.LogEnabled
	fields["play_admin_only"] = chat.PlayAdminOnly
	return fields, nil
}

func (s *mongoStore) IncPlayed(chatID int64) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, err := s.coll.UpdateOne(ctx,
		bson.M{"_id": chatID},
		bson.M{"$inc": bson.M{"tracks_played": 1}},
		options.Update().SetUpsert(true),
	)
	if err != nil {
		if s.log != nil {
			s.log.Warn("could not persist play counter", "chat", chatID, "err", err)
		}
		return
	}
	s.mu.Lock()
	chat := s.cache[chatID]
	chat.TracksPlayed++
	s.cache[chatID] = chat
	s.mu.Unlock()
}

func (s *mongoStore) Close(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return s.client.Disconnect(closeCtx)
}
