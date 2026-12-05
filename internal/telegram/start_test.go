package telegram

import (
	"strings"
	"testing"

	"github.com/gotd/td/tg"
	"gomusicbot/internal/config"
)

func TestStartRichMessageMatchesWelcomeLayoutAndIncludesPhoto(t *testing.T) {
	bot := &Bot{selfBot: &tg.User{FirstName: "Music", LastName: "Bot", Username: "music<&"}}
	photoURL := "https://images.example/start.jpg?x=1&y=2"
	richMessage := bot.startRichMessage("<Alice & Bob>", photoURL)
	text, ok := richMessage["html"].(string)
	if !ok {
		t.Fatalf("rich message html = %#v", richMessage["html"])
	}

	for _, want := range []string{
		"<h2><b>Hey <i><b>&lt;Alice &amp; Bob&gt;</b></i> 🪶</b></h2>",
		`<table bordered compact>`,
		`<tr><td align="center"><b>I bring music to your Telegram voice and video chats from YouTube, Spotify, SoundCloud, Apple Music and more — with seamless playback, queue management, autoplay, loop, shuffle, seek and speed controls. ♫</b></td></tr>`,
		`<img src="tg://photo?id=startphoto"/>`,
		`<p><b>✦ To access all my features, tap the buttons below!</b></p>`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rich message HTML does not contain %q", want)
		}
	}

	media, ok := richMessage["media"].([]map[string]any)
	if !ok || len(media) != 1 || media[0]["id"] != "startphoto" {
		t.Fatalf("rich message media = %#v, want startphoto attachment", richMessage["media"])
	}
	photo, ok := media[0]["media"].(map[string]any)
	if !ok || photo["type"] != "photo" || photo["media"] != photoURL {
		t.Errorf("photo media = %#v", media[0]["media"])
	}

	withoutPhoto := bot.startRichMessage("Alice", "")
	if strings.Contains(withoutPhoto["html"].(string), "tg://photo") {
		t.Error("rich message references a photo without attaching one")
	}
	if _, ok := withoutPhoto["media"]; ok {
		t.Error("rich message includes media when no photo is configured")
	}
}

func TestStartDescriptionMatchesRequestedCopy(t *testing.T) {
	bot := &Bot{selfBot: &tg.User{FirstName: "Music", Username: "musicbot"}}
	fallback := bot.startFallbackCardText("Alice")
	for _, text := range []string{
		"I bring music to your Telegram voice and video chats from YouTube, Spotify, SoundCloud, Apple Music and more — with seamless playback, queue management, autoplay, loop, shuffle, seek and speed controls. ♫",
		"✦ To access all my features, tap the buttons below!",
	} {
		if !strings.Contains(fallback, text) {
			t.Errorf("fallback start card does not contain %q", text)
		}
	}
}

func TestStartMarkupMatchesWelcomeButtons(t *testing.T) {
	bot := &Bot{
		cfg:     &config.Config{OwnerURL: "https://t.me/owner", SupportURL: "https://t.me/support"},
		selfBot: &tg.User{Username: "musicbot"},
	}
	keyboard := bot.startMarkupJSON()["inline_keyboard"].([][]map[string]any)
	if len(keyboard) != 3 || len(keyboard[0]) != 1 || len(keyboard[1]) != 2 || len(keyboard[2]) != 1 {
		t.Fatalf("start keyboard shape = %#v", keyboard)
	}
	if keyboard[0][0]["url"] != "https://t.me/musicbot?startgroup=true" ||
		keyboard[0][0]["text"] != addGroupButtonText ||
		keyboard[1][0]["url"] != "https://t.me/owner" ||
		keyboard[1][0]["text"] != ownerButtonText ||
		keyboard[1][1]["url"] != "https://t.me/support" ||
		keyboard[1][1]["text"] != supportButtonText ||
		keyboard[2][0]["callback_data"] != "help" ||
		keyboard[2][0]["text"] != helpButtonText {
		t.Errorf("start keyboard buttons = %#v", keyboard)
	}
}

func TestGroupHelpMarkupLinksToDMHelp(t *testing.T) {
	bot := &Bot{selfBot: &tg.User{Username: "musicbot"}}
	_, markup := bot.groupHelpMarkup()
	keyboard := markup["inline_keyboard"].([][]map[string]any)
	if len(keyboard) != 1 || len(keyboard[0]) != 1 {
		t.Fatalf("group help keyboard = %#v, want one button", keyboard)
	}
	button := keyboard[0][0]
	if button["text"] != helpButtonText || button["url"] != "https://t.me/musicbot?start=help" {
		t.Errorf("group help button = %#v, want a DM help deep link", button)
	}
}

func TestIsGroupPeer(t *testing.T) {
	if !isGroupPeer(&tg.InputPeerChannel{ChannelID: 123}) {
		t.Error("channel peer should be treated as a group")
	}
	if !isGroupPeer(&tg.InputPeerChat{ChatID: 123}) {
		t.Error("chat peer should be treated as a group")
	}
	if isGroupPeer(&tg.InputPeerUser{UserID: 123}) {
		t.Error("user peer should not be treated as a group")
	}
}
