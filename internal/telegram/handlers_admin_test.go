package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
	"gomusicbot/internal/config"
	"gomusicbot/internal/store"
)

func TestAdminPlayCanBeTurnedOffAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chats.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(&config.Config{DataFile: path}, log)
	if err != nil {
		t.Fatal(err)
	}

	bot := &Bot{
		cfg:        &config.Config{Prefix: "/", Admins: []int64{42}},
		store:      st,
		log:        log,
		adminCache: map[int64]adminCacheEntry{1: {ids: map[int64]bool{42: true}, at: time.Now()}},
	}
	command := &cmdCtx{
		ctx:    context.Background(),
		msg:    &tg.Message{PeerID: &tg.PeerChannel{ChannelID: 1}},
		chatID: 1,
		userID: 42,
	}

	bot.cmdAdmin(command, "play on")
	if !st.Get(1).PlayAdminOnly {
		t.Fatal("admin-only play was not enabled")
	}
	bot.cmdAdmin(command, "play off")
	if st.Get(1).PlayAdminOnly {
		t.Fatal("admin-only play was not disabled")
	}

	reloaded, err := store.Open(&config.Config{DataFile: path}, log)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Get(1).PlayAdminOnly {
		t.Fatal("admin-only play remained enabled after reloading")
	}
}

func TestBasicGroupMemberIsNotTreatedAsAdmin(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	bot := &Bot{
		cfg:   &config.Config{OwnerID: 1},
		store: st,
		log:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	command := &cmdCtx{
		ctx:    context.Background(),
		msg:    &tg.Message{PeerID: &tg.PeerChat{ChatID: 42}},
		chatID: 42,
		userID: 99,
	}
	if bot.isAdmin(command) {
		t.Fatal("ordinary basic-group member was authorized as an admin")
	}
}

func TestGroupAdminCheckDoesNotTrustAuthorizedUsersOrGlobalAdmins(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(42, func(ch *store.Chat) { ch.AuthUsers = []int64{99} }); err != nil {
		t.Fatal(err)
	}
	bot := &Bot{
		cfg:   &config.Config{OwnerID: 77, Admins: []int64{88}},
		store: st,
		adminCache: map[int64]adminCacheEntry{
			42: {ids: map[int64]bool{100: true}, at: time.Now()},
		},
	}
	for _, userID := range []int64{77, 88, 99} {
		command := &cmdCtx{
			ctx:    context.Background(),
			msg:    &tg.Message{PeerID: &tg.PeerChannel{ChannelID: 42}},
			chatID: 42,
			userID: userID,
		}
		if ok, err := bot.isGroupAdmin(command); err != nil || ok {
			t.Errorf("user %d group-admin result = %t, %v; want false, nil", userID, ok, err)
		}
	}

	command := &cmdCtx{
		ctx:    context.Background(),
		msg:    &tg.Message{PeerID: &tg.PeerChannel{ChannelID: 42}},
		chatID: 42,
		userID: 100,
	}
	if ok, err := bot.isGroupAdmin(command); err != nil || !ok {
		t.Fatalf("listed group admin result = %t, %v; want true, nil", ok, err)
	}
}

func TestGroupAdminCheckFailsClosedWhenAdminListUnavailable(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	bot := &Bot{cfg: &config.Config{}, store: st}
	command := &cmdCtx{
		ctx:    context.Background(),
		msg:    &tg.Message{PeerID: &tg.PeerChannel{ChannelID: 42}},
		chatID: 42,
		userID: 100,
	}
	if ok, err := bot.isGroupAdmin(command); err == nil || ok {
		t.Fatalf("missing admin list result = %t, %v; want false and an error", ok, err)
	}
}

func TestGroupAdminCheckUsesBotAPIChatIDForSupergroup(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode admin request: %v", err)
		}
		if got, want := payload["chat_id"], float64(-1000000000042); got != want {
			t.Errorf("Bot API chat_id = %v, want %v", got, want)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":[{"status":"administrator","user":{"id":100}}]}`)),
			Header:     make(http.Header),
		}, nil
	})}
	bot := &Bot{apiSender: sender}
	command := &cmdCtx{
		ctx:    context.Background(),
		msg:    &tg.Message{PeerID: &tg.PeerChannel{ChannelID: 42}},
		peer:   &tg.InputPeerChannel{ChannelID: 42},
		chatID: 42,
		userID: 100,
	}
	if ok, err := bot.isGroupAdmin(command); err != nil || !ok {
		t.Fatalf("group-admin check = %t, %v; want true, nil", ok, err)
	}
}

func TestPlaybackIsOpenWhenAdminOnlyModeIsOff(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	bot := &Bot{store: st}
	command := &cmdCtx{chatID: 42, userID: 99}
	if !bot.adminPlayAllowed(command) {
		t.Fatal("member playback was rejected while admin-only mode is off")
	}
}
