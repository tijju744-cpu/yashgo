package telegram

import (
	"encoding/base64"
	"encoding/binary"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"gomusicbot/internal/config"
)

func TestPyrogramSessionDoesNotOverrideConfiguredAPIID(t *testing.T) {
	sessionBytes := make([]byte, 271)
	sessionBytes[0] = 2
	binary.BigEndian.PutUint32(sessionBytes[1:5], 24168862)
	binary.BigEndian.PutUint64(sessionBytes[262:270], 12345)

	encoded := base64.StdEncoding.EncodeToString(sessionBytes)
	data, err := pyrogramSession(encoded)
	if err != nil {
		t.Fatalf("pyrogramSession rejected a valid session: %v", err)
	}
	if data.UserID != 12345 {
		t.Fatalf("session user id = %d, want 12345", data.UserID)
	}

	cfg := &config.Config{
		AppID:            34380336,
		AppHash:          "configured-app-hash",
		AssistantSession: encoded,
		SessionFile:      filepath.Join(t.TempDir(), "session.json"),
	}
	bot := &Bot{
		cfg: cfg,
		log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if _, err := bot.assistantSessionStorage(); err != nil {
		t.Fatalf("assistantSessionStorage rejected the Pyrogram session: %v", err)
	}
	if bot.cfg.AppID != 34380336 {
		t.Fatalf("configured API ID = %d, want configured API ID 34380336", bot.cfg.AppID)
	}
}
