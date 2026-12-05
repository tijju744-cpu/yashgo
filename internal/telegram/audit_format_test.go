// Yash Go Music Bot
// File: internal/telegram/audit_format_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"strings"
	"testing"

	"github.com/gotd/td/tg"
)

func TestGroupAddActorOnlyMatchesBot(t *testing.T) {
	msg := &tg.MessageService{
		FromID: &tg.PeerUser{UserID: 7},
		Action: &tg.MessageActionChatAddUser{Users: []int64{42}},
	}
	if actorID, ok := groupAddActor(msg, 42); !ok || actorID != 7 {
		t.Fatalf("groupAddActor() = (%d, %t), want (7, true)", actorID, ok)
	}
	if _, ok := groupAddActor(msg, 99); ok {
		t.Fatal("groupAddActor() matched a different bot")
	}
}

func TestGroupAddActorUsesInviteLinkInviter(t *testing.T) {
	msg := &tg.MessageService{
		FromID: &tg.PeerUser{UserID: 42},
		Action: &tg.MessageActionChatJoinedByLink{InviterID: 7},
	}
	if actorID, ok := groupAddActor(msg, 42); !ok || actorID != 7 {
		t.Fatalf("groupAddActor() = (%d, %t), want inviter (7, true)", actorID, ok)
	}
}

func TestFormattedAuditMessagesEscapeDynamicValues(t *testing.T) {
	added := formatBotAddedLog("Music <Bot>", "Group <One>", 100, "Alice & Bob", 7)
	for _, want := range []string{
		"♫ <b>Bot Started Successfully!</b>",
		`<a href="tg://user?id=7">Alice &amp; Bob</a>`,
		"Group &lt;One&gt;",
		"Music &lt;Bot&gt;",
	} {
		if !strings.Contains(added, want) {
			t.Errorf("bot-added log does not contain %q: %s", want, added)
		}
	}

	played := formatSongStartedLog("Music Bot", "Group", 100, "Song <Title>", "Alice & Bob", 7)
	for _, want := range []string{
		"♫ <b>Song Started Successfully!</b>",
		"Song &lt;Title&gt;",
		`<a href="tg://user?id=7">Alice &amp; Bob</a>`,
		"<code>100</code>",
	} {
		if !strings.Contains(played, want) {
			t.Errorf("song-started log does not contain %q: %s", want, played)
		}
	}
}
