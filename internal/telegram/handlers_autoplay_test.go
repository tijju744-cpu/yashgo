package telegram

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"gomusicbot/internal/config"
	"gomusicbot/internal/store"
)

func TestAutoplayButtonTogglesPersistedState(t *testing.T) {
	st, err := store.Open(&config.Config{DataFile: filepath.Join(t.TempDir(), "chats.json")}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Update(42, func(chat *store.Chat) { chat.AutoPlayPending = true }); err != nil {
		t.Fatal(err)
	}
	bot := &Bot{store: st}

	enabled, err := bot.toggleAutoplay(42, 123)
	if err != nil {
		t.Fatal(err)
	}
	if !enabled {
		t.Fatal("first toggle did not enable autoplay")
	}
	settings := st.Get(42)
	if !settings.AutoPlay || settings.AutoPlayPending || settings.VoiceCallID != 123 {
		t.Fatalf("enabled settings = %+v, want autoplay enabled, not pending, and call 123", settings)
	}

	enabled, err = bot.toggleAutoplay(42, 123)
	if err != nil {
		t.Fatal(err)
	}
	if enabled || st.Get(42).AutoPlay {
		t.Fatal("second toggle did not disable autoplay")
	}
}

func TestAutoplayControlButtonShowsStateAndToggleAction(t *testing.T) {
	for _, test := range []struct {
		enabled bool
		text    string
		style   string
	}{
		{enabled: false, text: styledBotText("♾ AUTO: OFF ❌"), style: "danger"},
		{enabled: true, text: styledBotText("♾ AUTO: ON ✅"), style: "success"},
	} {
		markup, ok := autoplayMarkupJSON(test.enabled)["inline_keyboard"].([][]map[string]any)
		if !ok || len(markup) != 1 || len(markup[0]) != 1 {
			t.Fatalf("autoplay keyboard = %#v; want one toggle button", markup)
		}
		if markup[0][0]["text"] != test.text ||
			markup[0][0]["callback_data"] != autoplayToggleCallback ||
			markup[0][0]["style"] != test.style {
			t.Errorf("autoplay button = %#v; want text %q, callback %q, and style %q", markup[0][0], test.text, autoplayToggleCallback, test.style)
		}
	}
}

func TestAutoplayControlTextMatchesRequestedRichCopy(t *testing.T) {
	want := "<b>" + fancyText("Never Stop The Music") + "</b>\n" +
		fancyText(autoplayDescription()) + "\n\n" +
		"♫ <b>" + fancyText("Smart Music Discovery") + "</b>\n" +
		fancyText("Finds Similar Songs And Adds The Next Track Automatically, So You Can Keep Listening Without Managing The Queue.")
	if got := autoplayControlText(); got != want {
		t.Fatalf("autoplayControlText() = %q, want %q", got, want)
	}
}
