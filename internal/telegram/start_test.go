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
		`<tr><td align="center"><b>This is Music Bot. A music player bot with some awesome and useful features. Click on the help button for more info.</b></td></tr>`,
		`<img src="tg://photo?id=startphoto"/>`,
		`<tr><td align="center"><b><i>𝐔𝐬𝐞 𝐭𝐡𝐞 𝐛𝐮𝐭𝐭𝐨𝐧𝐬 𝐛𝐞𝐥𝐨𝐰 𝐭𝐨 𝐠𝐨 𝐢𝐧𝐬𝐢𝐝𝐞 𝐨𝐫 𝐛𝐚𝐜𝐤.</i></b></td></tr>`,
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
