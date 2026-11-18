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
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSendPhotoUploadsImageAndMarkup(t *testing.T) {
	photoBytes := []byte("png data")
	markup := nowPlayingMarkupJSON()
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
				if part.FileName() != "now-playing.png" {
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
		if fields["chat_id"] != "-100123" || fields["caption"] != "Now playing" {
			t.Errorf("multipart fields = %#v", fields)
		}
		var gotMarkup map[string]any
		if err := json.Unmarshal([]byte(fields["reply_markup"]), &gotMarkup); err != nil {
			t.Errorf("decode reply markup: %v", err)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			Header:     make(http.Header),
		}, nil
	})}

	err := sender.sendPhoto(context.Background(), -100123, photoBytes, "Now playing", markup)
	if err != nil {
		t.Fatalf("sendPhoto returned an error: %v", err)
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
