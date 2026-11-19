package telegram

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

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
		cfg:   &config.Config{Prefix: "/", Admins: []int64{42}},
		store: st,
		log:   log,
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
