// Yash Go Music Bot
// File: internal/telegram/botapi_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSendTextWithIDReturnsMessageID(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/sendMessage" {
			t.Errorf("request path = %q, want sendMessage", req.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":123}}`)),
			Header:     make(http.Header),
		}, nil
	})}

	id, err := sender.sendTextWithID(context.Background(), -100123, "Loading", 0, "", nil)
	if err != nil {
		t.Fatalf("sendTextWithID returned an error: %v", err)
	}
	if id != 123 {
		t.Fatalf("message id = %d, want 123", id)
	}
}

func TestBotAPITransportErrorsRedactToken(t *testing.T) {
	const token = "secret-token"
	sentinel := errors.New("connection refused")
	sender := &botAPISender{token: token}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, fmt.Errorf("request %s: %w", req.URL, sentinel)
	})}

	err := sender.sendText(context.Background(), -100123, "test", 0, "", nil)
	if err == nil {
		t.Fatal("sendText returned nil error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("transport error exposed bot token: %v", err)
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("redacted error lost its cause: %v", err)
	}
}

func TestDeleteBotMessageUsesBotAPI(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/deleteMessage" {
			t.Errorf("request path = %q, want deleteMessage", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Errorf("decode delete request: %v", err)
		}
		if got := payload["chat_id"]; got != float64(-1000000000123) {
			t.Errorf("chat_id = %v, want -1000000000123", got)
		}
		if got := payload["message_id"]; got != float64(17) {
			t.Errorf("message_id = %v, want 17", got)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":true}`)),
			Header:     make(http.Header),
		}, nil
	})}
	bot := &Bot{apiSender: sender, log: slog.Default()}

	if err := bot.deleteBotMessage(context.Background(), &tg.InputPeerChannel{ChannelID: 123, AccessHash: 456}, 17); err != nil {
		t.Fatalf("deleteBotMessage returned an error: %v", err)
	}
}

func TestLogAPISenderSendHTMLSetsHTMLParseMode(t *testing.T) {
	payloads := make(chan map[string]any, 1)
	sender := &logAPISender{
		token:  "test-token",
		chatID: "-100123",
		log:    slog.Default(),
		client: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Errorf("decode audit request: %v", err)
			}
			payloads <- payload
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`)),
				Header:     make(http.Header),
			}, nil
		})},
	}

	sender.SendHTML(context.Background(), "<b>Song started</b>")
	select {
	case payload := <-payloads:
		if payload["parse_mode"] != "HTML" {
			t.Errorf("parse_mode = %v, want HTML", payload["parse_mode"])
		}
		if payload["text"] != "<b>𝐒ᴏɴɢ 𝐒ᴛᴀʀᴛᴇᴅ</b>" {
			t.Errorf("text = %v, want styled HTML content", payload["text"])
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for audit request")
	}
}

func TestSendRichMessageUsesRichMessagePayload(t *testing.T) {
	markup := map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Help", "callback_data": "help"}}}}
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/sendRichMessage" {
			t.Errorf("request path = %q, want sendRichMessage", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) {
			t.Errorf("chat_id = %v, want -100123", payload["chat_id"])
		}
		richMessage, ok := payload["rich_message"].(map[string]any)
		if !ok || richMessage["html"] != "<h1>𝐖ᴇʟᴄᴏᴍᴇ</h1>" {
			t.Errorf("rich_message = %#v", payload["rich_message"])
		}
		if _, ok := payload["reply_markup"]; !ok {
			t.Error("sendRichMessage payload has no reply markup")
		}
		if _, ok := payload["parse_mode"]; ok {
			t.Error("sendRichMessage should not use parse_mode")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.sendRichMessage(
		context.Background(),
		-100123,
		map[string]any{"html": "<h1>Welcome</h1>"},
		markup,
	); err != nil {
		t.Fatalf("sendRichMessage returned an error: %v", err)
	}
}

func TestEditRichMessageUsesRichMessagePayload(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/editMessageText" {
			t.Errorf("request path = %q, want editMessageText", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) || payload["message_id"] != float64(42) {
			t.Errorf("edit identifiers = chat %v, message %v", payload["chat_id"], payload["message_id"])
		}
		richMessage, ok := payload["rich_message"].(map[string]any)
		if !ok || richMessage["html"] != "<h1>𝐖ᴇʟᴄᴏᴍᴇ</h1>" {
			t.Errorf("rich_message = %#v", payload["rich_message"])
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.editRichMessage(
		context.Background(),
		-100123,
		42,
		map[string]any{"html": "<h1>Welcome</h1>"},
		nil,
	); err != nil {
		t.Fatalf("editRichMessage returned an error: %v", err)
	}
}

func TestLoadingMessageDeletesThroughBotAPI(t *testing.T) {
	var calls []string
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls = append(calls, req.URL.Path)
		switch req.URL.Path {
		case "/bottest-token/sendMessage":
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":123}}`)),
				Header:     make(http.Header),
			}, nil
		case "/bottest-token/deleteMessage":
			var payload map[string]any
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				t.Errorf("decode delete request: %v", err)
			}
			if payload["message_id"] != float64(123) {
				t.Errorf("deleted message id = %v, want 123", payload["message_id"])
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":true}`)),
				Header:     make(http.Header),
			}, nil
		default:
			t.Errorf("unexpected Bot API method %q", req.URL.Path)
			return nil, errors.New("unexpected Bot API method")
		}
	})}

	bot := &Bot{apiSender: sender, log: slog.Default()}
	loading := bot.startLoading(&cmdCtx{
		ctx:  context.Background(),
		peer: &tg.InputPeerChat{ChatID: 456},
	})
	if loading == nil {
		t.Fatal("startLoading returned nil")
	}
	loading.finish()

	if len(calls) != 2 || calls[0] != "/bottest-token/sendMessage" || calls[1] != "/bottest-token/deleteMessage" {
		t.Fatalf("Bot API calls = %#v, want sendMessage then deleteMessage", calls)
	}
}

func TestSendPhotoUploadsImageAndMarkup(t *testing.T) {
	photoBytes := []byte("png data")
	markup := nowPlayingMarkupJSON(false)
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/sendPhoto" {
			t.Errorf("request path = %q, want sendPhoto", req.URL.Path)
		}
		mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
		if err != nil {
			t.Fatalf("parse Content-Type: %v", err)
		}
		if mediaType != "multipart/form-data" {
			t.Fatalf("Content-Type = %q, want multipart/form-data", mediaType)
		}
		reader := multipart.NewReader(req.Body, params["boundary"])
		fields := make(map[string]string)
		photoSeen := false
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read multipart part: %v", err)
			}
			data, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("read multipart data: %v", err)
			}
			if part.FormName() == "photo" {
				photoSeen = true
				if part.FileName() != "now-playing.jpg" {
					t.Errorf("photo filename = %q", part.FileName())
				}
				if string(data) != string(photoBytes) {
					t.Errorf("photo data = %q, want %q", data, photoBytes)
				}
			} else {
				fields[part.FormName()] = string(data)
			}
		}

		if !photoSeen {
			t.Error("multipart request did not contain a photo")
		}
		if fields["chat_id"] != "-100123" ||
			fields["caption"] != `<a href="https://example.com/song?a=1&amp;b=2">𝐓ᴇꜱᴛ 𝐒ᴏɴɢ</a>` ||
			fields["parse_mode"] != "HTML" {
			t.Errorf("multipart fields = %#v", fields)
		}
		var gotMarkup map[string]any
		if err := json.Unmarshal([]byte(fields["reply_markup"]), &gotMarkup); err != nil {
			t.Errorf("decode reply markup: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":123}}`)),
			Header:     make(http.Header),
		}, nil
	})}

	err := sender.sendPhoto(context.Background(), -100123, photoBytes,
		`<a href="https://example.com/song?a=1&amp;b=2">Test Song</a>`, markup)
	if err != nil {
		t.Fatalf("sendPhoto returned an error: %v", err)
	}
}

func TestSendPhotoWithIDReturnsMessageID(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"message_id":456}}`)),
			Header:     make(http.Header),
		}, nil
	})}

	id, err := sender.sendPhotoWithID(context.Background(), -100123, []byte("photo"), "Queued", nil)
	if err != nil {
		t.Fatalf("sendPhotoWithID returned an error: %v", err)
	}
	if id != 456 {
		t.Fatalf("message id = %d, want 456", id)
	}
}

func TestEditPhotoReplacesQueuedCardMedia(t *testing.T) {
	photoBytes := []byte("now-playing image")
	markup := nowPlayingMarkupJSON(false)
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/editMessageMedia" {
			t.Errorf("request path = %q, want editMessageMedia", req.URL.Path)
		}
		mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
		if err != nil {
			t.Fatalf("parse Content-Type: %v", err)
		}
		if mediaType != "multipart/form-data" {
			t.Fatalf("Content-Type = %q, want multipart/form-data", mediaType)
		}
		reader := multipart.NewReader(req.Body, params["boundary"])
		fields := make(map[string]string)
		photoSeen := false
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read multipart part: %v", err)
			}
			data, err := io.ReadAll(part)
			if err != nil {
				t.Fatalf("read multipart data: %v", err)
			}
			if part.FormName() == "photo" {
				photoSeen = true
				if string(data) != string(photoBytes) {
					t.Errorf("photo data = %q, want %q", data, photoBytes)
				}
			} else {
				fields[part.FormName()] = string(data)
			}
		}
		if fields["chat_id"] != "-100123" || fields["message_id"] != "456" {
			t.Errorf("edit fields = %#v", fields)
		}
		var media map[string]string
		if err := json.Unmarshal([]byte(fields["media"]), &media); err != nil {
			t.Fatalf("decode media: %v", err)
		}
		if media["type"] != "photo" || media["media"] != "attach://photo" ||
			media["caption"] != "𝐍ᴏᴡ 𝐏ʟᴀʏɪɴɢ" || media["parse_mode"] != "HTML" {
			t.Errorf("edited media = %#v", media)
		}
		if !photoSeen {
			t.Error("multipart request did not contain a photo")
		}
		var gotMarkup map[string]any
		if err := json.Unmarshal([]byte(fields["reply_markup"]), &gotMarkup); err != nil {
			t.Errorf("decode reply markup: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{}}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.editPhoto(context.Background(), -100123, 456, photoBytes, "Now playing", markup); err != nil {
		t.Fatalf("editPhoto returned an error: %v", err)
	}
}

func TestEditReplyMarkupUpdatesAutoplayButtonWithoutChangingCardText(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/editMessageReplyMarkup" {
			t.Errorf("request path = %q, want editMessageReplyMarkup", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) || payload["message_id"] != float64(456) {
			t.Errorf("edit identifiers = chat %v, message %v", payload["chat_id"], payload["message_id"])
		}
		keyboard := payload["reply_markup"].(map[string]any)["inline_keyboard"].([]any)
		row := keyboard[1].([]any)
		button := row[0].(map[string]any)
		if button["callback_data"] != "np:autoplay" || button["style"] != "success" {
			t.Errorf("updated autoplay button = %#v", button)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.editReplyMarkup(context.Background(), -100123, 456, nowPlayingMarkupJSON(true)); err != nil {
		t.Fatalf("editReplyMarkup returned an error: %v", err)
	}
}

func TestSendPhotoURLPassesPhotoCaptionAndMarkup(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/sendPhoto" {
			t.Errorf("request path = %q, want sendPhoto", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) ||
			payload["photo"] != "https://files.catbox.moe/mwestf.jpg" ||
			payload["caption"] != "𝐖ᴇʟᴄᴏᴍᴇ" ||
			payload["parse_mode"] != "HTML" {
			t.Errorf("sendPhoto payload = %#v", payload)
		}
		if _, ok := payload["reply_markup"]; !ok {
			t.Error("sendPhoto payload has no reply markup")
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.sendPhotoURL(
		context.Background(),
		-100123,
		"https://files.catbox.moe/mwestf.jpg",
		"Welcome",
		"HTML",
		map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Help", "callback_data": "help"}}}},
	); err != nil {
		t.Fatalf("sendPhotoURL returned an error: %v", err)
	}
}

func TestCreateAssistantInviteUsesSingleUseInvite(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/createChatInviteLink" {
			t.Errorf("request path = %q, want createChatInviteLink", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) || payload["member_limit"] != float64(1) {
			t.Errorf("invite payload = %#v", payload)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true,"result":{"invite_link":"https://t.me/+one-use"}}`)),
			Header:     make(http.Header),
		}, nil
	})}

	link, err := sender.createAssistantInvite(context.Background(), -100123)
	if err != nil {
		t.Fatalf("createAssistantInvite returned an error: %v", err)
	}
	if link != "https://t.me/+one-use" {
		t.Fatalf("invite link = %q", link)
	}
}

func TestCopyMessageTargetsBroadcastChat(t *testing.T) {
	sender := &botAPISender{token: "test-token"}
	sender.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/bottest-token/copyMessage" {
			t.Errorf("request path = %q, want copyMessage", req.URL.Path)
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if payload["chat_id"] != float64(-100123) ||
			payload["from_chat_id"] != float64(456) ||
			payload["message_id"] != float64(78) {
			t.Errorf("copyMessage payload = %#v", payload)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	if err := sender.copyMessage(context.Background(), -100123, 456, 78); err != nil {
		t.Fatalf("copyMessage returned an error: %v", err)
	}
}
