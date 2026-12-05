// Yash Go Music Bot
// File: internal/telegram/handlers_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"gomusicbot/internal/config"
	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
)

func TestUpdateVoiceCallSessionResetsPlaybackSettingsOnlyOnCallChange(t *testing.T) {
	settings := &store.Chat{AutoPlay: true, PlayAdminOnly: true}
	if !updateVoiceCallSession(settings, 101) {
		t.Fatal("legacy playback settings should be reset when its call is unknown")
	}
	if settings.AutoPlay || settings.PlayAdminOnly || settings.VoiceCallID != 101 {
		t.Fatalf("legacy settings = %+v, want playback switches disabled and call 101", settings)
	}

	pending := &store.Chat{VoiceCallID: 101, AutoPlay: true, PlayAdminOnly: true, AutoPlayPending: true}
	if !updateVoiceCallSession(pending, 202) {
		t.Fatal("restarting the voice chat should reset playback settings")
	}
	if pending.AutoPlay || pending.PlayAdminOnly || pending.AutoPlayPending || pending.VoiceCallID != 202 {
		t.Fatalf("pending settings = %+v, want playback switches disabled and call 202", pending)
	}

	pending.AutoPlay = true
	pending.PlayAdminOnly = true
	if updateVoiceCallSession(pending, 202) {
		t.Fatal("same voice call should not reset playback settings")
	}
	if !pending.AutoPlay || !pending.PlayAdminOnly {
		t.Fatal("playback settings should remain enabled for the same voice call")
	}

	if !updateVoiceCallSession(pending, 303) {
		t.Fatal("restarted voice call should reset playback settings")
	}
	if pending.AutoPlay || pending.PlayAdminOnly || pending.VoiceCallID != 303 {
		t.Fatalf("restarted voice call settings = %+v, want playback switches disabled and call 303", pending)
	}
}

func TestEndVoiceCallSessionResetsOnlyTheMatchingCall(t *testing.T) {
	current := &store.Chat{VoiceCallID: 101, AutoPlay: true, PlayAdminOnly: true, AutoPlayPending: true}
	if !endVoiceCallSession(current, 101) {
		t.Fatal("ending the current call should reset enabled playback settings")
	}
	if current.VoiceCallID != 0 || current.AutoPlay || current.PlayAdminOnly || current.AutoPlayPending {
		t.Fatalf("ended call settings = %+v, want playback defaults", current)
	}

	newer := &store.Chat{VoiceCallID: 202, AutoPlay: true, PlayAdminOnly: true}
	if endVoiceCallSession(newer, 101) {
		t.Fatal("stale end event reset settings for a newer call")
	}
	if newer.VoiceCallID != 202 || !newer.AutoPlay || !newer.PlayAdminOnly {
		t.Fatalf("newer call settings changed after stale event: %+v", newer)
	}
}

func TestAssistantGroupCallUpdateResetsOnlyItsChat(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, log)
	if err != nil {
		t.Fatal(err)
	}
	for chatID, callID := range map[int64]int64{42: 101, 43: 201} {
		if err := st.Update(chatID, func(chat *store.Chat) {
			chat.VoiceCallID = callID
			chat.AutoPlay = true
			chat.PlayAdminOnly = true
		}); err != nil {
			t.Fatal(err)
		}
	}
	bot := &Bot{
		log:     log,
		store:   st,
		manager: music.NewManager(log, nil, music.Options{}, nil),
	}
	update := &tg.UpdateGroupCall{Call: &tg.GroupCall{ID: 102, AccessHash: 1002}}
	update.SetPeer(&tg.PeerChannel{ChannelID: 42})
	if err := bot.onAssistantGroupCall(context.Background(), tg.Entities{}, update); err != nil {
		t.Fatal(err)
	}

	changed := st.Get(42)
	if changed.VoiceCallID != 102 || changed.AutoPlay || changed.PlayAdminOnly {
		t.Fatalf("updated chat settings = %+v, want new call and playback switches off", changed)
	}
	untouched := st.Get(43)
	if untouched.VoiceCallID != 201 || !untouched.AutoPlay || !untouched.PlayAdminOnly {
		t.Fatalf("other chat settings changed: %+v", untouched)
	}

	if err := st.Update(42, func(chat *store.Chat) {
		chat.AutoPlay = true
		chat.PlayAdminOnly = true
	}); err != nil {
		t.Fatal(err)
	}
	update.Call = &tg.GroupCallDiscarded{ID: 102}
	if err := bot.onAssistantGroupCall(context.Background(), tg.Entities{}, update); err != nil {
		t.Fatal(err)
	}
	ended := st.Get(42)
	if ended.VoiceCallID != 0 || ended.AutoPlay || ended.PlayAdminOnly {
		t.Fatalf("ended chat settings = %+v, want playback defaults", ended)
	}
	untouched = st.Get(43)
	if untouched.VoiceCallID != 201 || !untouched.AutoPlay || !untouched.PlayAdminOnly {
		t.Fatalf("ending chat 42's call changed chat 43: %+v", untouched)
	}
}

func TestRetryableGroupCallJoinError(t *testing.T) {
	transient := fmt.Errorf("join group call: %w", tgerr.New(500, "INTERDC_CALL_ERROR_5"))
	if !retryableGroupCallJoinError(transient) {
		t.Fatal("expected INTERDC_CALL_ERROR 500 to be retried")
	}
	connectionTimeout := fmt.Errorf("voice chat join: %s", "timed out waiting for group call to connect")
	if !retryableGroupCallJoinError(connectionTimeout) {
		t.Fatal("expected a group-call connection timeout to be retried")
	}

	for _, err := range []error{
		tgerr.New(500, "PARTICIPANT_JOIN_MISSING"),
		tgerr.New(400, "INTERDC_CALL_ERROR_5"),
	} {
		if retryableGroupCallJoinError(err) {
			t.Fatalf("unexpected retry for %v", err)
		}
	}
}

func TestPingMarkupIncludesConfiguredSupportButton(t *testing.T) {
	bot := &Bot{cfg: &config.Config{SupportURL: "https://t.me/supportgroup"}}
	markup, ok := bot.pingMarkupJSON()["inline_keyboard"].([][]map[string]any)
	if !ok {
		t.Fatal("ping markup does not contain an inline keyboard")
	}
	if len(markup) != 1 || len(markup[0]) != 1 {
		t.Fatalf("ping keyboard = %#v, want one button row", markup)
	}
	button := markup[0][0]
	if button["text"] != supportButtonText || button["url"] != "https://t.me/supportgroup" {
		t.Fatalf("support button = %#v", button)
	}
}

func TestQueuedCardCallbacksTrackPlayAndCloseActions(t *testing.T) {
	markup := queuedCardMarkup(3)
	keyboard, ok := markup["inline_keyboard"].([][]map[string]any)
	if !ok || len(keyboard) != 1 || len(keyboard[0]) != 2 {
		t.Fatalf("queued card keyboard = %#v", markup["inline_keyboard"])
	}
	if got := keyboard[0][0]["callback_data"]; got != "queue:play:3" {
		t.Errorf("play callback = %v, want queue:play:3", got)
	}
	if got := keyboard[0][0]["text"]; got != fancyText("play now") {
		t.Errorf("play button text = %v, want styled PLAY NOW", got)
	}
	if got := keyboard[0][0]["style"]; got != "success" {
		t.Errorf("play button style = %v, want success", got)
	}
	if got := keyboard[0][1]["callback_data"]; got != "queue:close:3" {
		t.Errorf("close callback = %v, want queue:close:3", got)
	}
	if got := keyboard[0][1]["text"]; got != fancyText("close") {
		t.Errorf("close button text = %v, want styled CLOSE", got)
	}
	if got := keyboard[0][1]["style"]; got != "danger" {
		t.Errorf("close button style = %v, want danger", got)
	}
}

func TestQueuedTrackMessageUsesFormattedHTMLAndEscapesUserText(t *testing.T) {
	got := queuedTrackMessage(music.Track{
		Title:         "<Song & title>",
		Duration:      3*time.Minute + 24*time.Second,
		RequesterName: "Listener",
	}, 0)
	want := "<blockquote>✦ ♫ " + fancyText("Added to queue") + "</blockquote>\n" +
		"<blockquote>🎧 " + fancyText("Title") + " : &lt;Song &amp; title&gt;\n" +
		"◷ " + fancyText("Duration") + " : 03:24\n" +
		"♙ " + fancyText("Loaded by") + " : Listener</blockquote>"
	if got != want {
		t.Fatalf("queuedTrackMessage() = %q, want %q", got, want)
	}
}

func TestQueuedPlaylistCardIncludesPlaylistCount(t *testing.T) {
	got := queuedCardText(music.Track{Title: "Playlist track", Duration: 2 * time.Minute}, 4)
	if !strings.Contains(got, "▣ "+fancyText("Playlist")+" : 4 "+fancyText("tracks")) {
		t.Fatalf("queued playlist card missing playlist count: %q", got)
	}
}

func TestQueueCardIsConsumedForMatchingTrack(t *testing.T) {
	bot := &Bot{}
	track := music.Track{URL: "https://youtu.be/queued"}
	bot.rememberQueueCard(42, 17, []music.Track{track})

	state, ok := bot.queuedCard(42, 17)
	if !ok || len(state.tracks) != 1 || state.tracks[0].URL != track.URL {
		t.Fatalf("queued card = %#v, found = %t", state, ok)
	}
	messageID, ok := bot.takeQueueCardForTrack(42, track.URL)
	if !ok || messageID != 17 {
		t.Fatalf("taken card message id = %d, found = %t; want 17, true", messageID, ok)
	}
	if _, ok := bot.queuedCard(42, 17); ok {
		t.Fatal("queue card was not consumed")
	}
}

func TestRandomStartImageReturnsConfiguredURL(t *testing.T) {
	if got := randomStartImage(nil, ""); got != "" {
		t.Fatalf("randomStartImage(nil) = %q, want empty", got)
	}
	images := []string{"https://one.example/a.jpg", "https://two.example/b.jpg"}
	previous := ""
	for range 20 {
		got := randomStartImage(images, previous)
		if got != images[0] && got != images[1] {
			t.Fatalf("randomStartImage returned unconfigured URL %q", got)
		}
		if got == previous {
			t.Fatalf("image repeated consecutively: %q", got)
		}
		previous = got
	}
	if got := randomStartImage(images[:1], images[0]); got != images[0] {
		t.Fatalf("single configured image = %q, want %q", got, images[0])
	}
}

func TestStartImageCandidatesIncludeFallbacksWithoutRepeatingLastImage(t *testing.T) {
	images := []string{"https://one.example/a.jpg", "https://two.example/b.jpg", "https://three.example/c.jpg"}
	for range 20 {
		candidates := startImageCandidates(images, images[0])
		if len(candidates) != len(images) {
			t.Fatalf("candidate count = %d, want %d", len(candidates), len(images))
		}
		if candidates[0] == images[0] {
			t.Fatalf("last image %q was selected first again", images[0])
		}
		seen := make(map[string]bool, len(images))
		for _, candidate := range candidates {
			seen[candidate] = true
		}
		for _, image := range images {
			if !seen[image] {
				t.Errorf("fallback candidates omitted %q", image)
			}
		}
	}
}

func TestOwnerButtonIsInHelpMenuNotStartCard(t *testing.T) {
	bot := &Bot{cfg: &config.Config{OwnerURL: "https://t.me/owner"}}
	helpKeyboard := bot.helpMarkupJSON()["inline_keyboard"].([][]map[string]any)
	foundOwnerCallback := false
	for _, row := range helpKeyboard {
		for _, button := range row {
			if button["callback_data"] == "owner" {
				foundOwnerCallback = true
			}
		}
	}
	if !foundOwnerCallback {
		t.Fatal("help keyboard has no owner callback button")
	}

	startKeyboard := bot.startMarkupJSON()["inline_keyboard"].([][]map[string]any)
	for _, row := range startKeyboard {
		for _, button := range row {
			if button["callback_data"] == "owner" {
				t.Fatal("start card should not contain the owner commands button")
			}
		}
	}
}
