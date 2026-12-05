package telegram

import "testing"

func TestStyledBotTextUsesBrandFontAndPreservesCommandsAndURLs(t *testing.T) {
	got := styledBotText("Your Music. Your Vibe. Your Friends /play https://example.com/Go")
	want := "𝐘ᴏᴜʀ 𝐌ᴜꜱɪᴄ. 𝐘ᴏᴜʀ 𝐕ɪʙᴇ. 𝐘ᴏᴜʀ 𝐅ʀɪᴇɴᴅꜱ /play https://example.com/Go"
	if got != want {
		t.Fatalf("styledBotText() = %q, want %q", got, want)
	}
}

func TestStyledHTMLTextKeepsTagsAndEntities(t *testing.T) {
	got := styledHTMLText("<b>Play &amp; Pause</b> /play")
	want := "<b>𝐏ʟᴀʏ &amp; 𝐏ᴀᴜꜱᴇ</b> /play"
	if got != want {
		t.Fatalf("styledHTMLText() = %q, want %q", got, want)
	}
}

func TestStyledBotTextNormalizesExistingFontStyles(t *testing.T) {
	got := styledBotText("𝗣𝗟𝗔𝗬")
	want := "𝐏ʟᴀʏ"
	if got != want {
		t.Fatalf("styledBotText() = %q, want %q", got, want)
	}
}

func TestStyledBotAPIFieldsStylesButtonsAndKeepsCallbackData(t *testing.T) {
	payload := map[string]any{
		"text": "Play",
		"reply_markup": map[string]any{
			"inline_keyboard": [][]map[string]any{{
				{"text": "PLAY NOW", "callback_data": "queue:play:2"},
			}},
		},
	}
	got := styledBotAPIFields(payload).(map[string]any)
	if got["text"] != "𝐏ʟᴀʏ" {
		t.Errorf("message text = %v, want styled Play", got["text"])
	}
	keyboard := got["reply_markup"].(map[string]any)["inline_keyboard"].([][]map[string]any)
	if keyboard[0][0]["text"] != "𝐏ʟᴀʏ 𝐍ᴏᴡ" {
		t.Errorf("button text = %v, want styled PLAY NOW", keyboard[0][0]["text"])
	}
	if keyboard[0][0]["callback_data"] != "queue:play:2" {
		t.Errorf("callback data = %v, want unchanged queue:play:2", keyboard[0][0]["callback_data"])
	}

	stringMarkup := map[string]any{
		"inline_keyboard": [][]map[string]string{{
			{"text": "PAUSE", "callback_data": "np:toggle"},
		}},
	}
	styledBotAPIFields(stringMarkup)
	stringKeyboard := stringMarkup["inline_keyboard"].([][]map[string]string)
	if stringKeyboard[0][0]["text"] != "𝐏ᴀᴜꜱᴇ" {
		t.Errorf("string-map button text = %q, want styled PAUSE", stringKeyboard[0][0]["text"])
	}
}

func TestStyledBotTextKeepsNumericIDsCopyable(t *testing.T) {
	got := styledBotText("ID: 8488050150")
	want := "𝐈ᴅ: 8488050150"
	if got != want {
		t.Fatalf("styledBotText() = %q, want %q", got, want)
	}
}
