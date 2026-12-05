// Yash Go Music Bot
// File: internal/telegram/botapi.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// logAPISender posts audit lines through the HTTP Bot API. MTProto needs a
// channel access hash, and a bot cannot fetch one for a channel it never
// received an update from, but the Bot API only needs the numeric chat id.
type logAPISender struct {
	token  string
	chatID string
	log    *slog.Logger
	client *http.Client
}

// botAPISender posts chat messages through the HTTP Bot API. It is the fallback
// when an MTProto access hash is stale (CHANNEL_INVALID), which happens for
// chats where the bot's cached hash is missing or outdated.
type botAPISender struct {
	token  string
	log    *slog.Logger
	client *http.Client
}

type redactedError struct {
	message string
	cause   error
}

func (e *redactedError) Error() string { return e.message }
func (e *redactedError) Unwrap() error { return e.cause }

func redactBotToken(err error, token string) error {
	if err == nil || token == "" {
		return err
	}
	message := strings.ReplaceAll(err.Error(), token, "[REDACTED]")
	if message == err.Error() {
		return err
	}
	return &redactedError{message: message, cause: err}
}

func newBotAPISender(token string, log *slog.Logger) *botAPISender {
	if strings.TrimSpace(token) == "" {
		return nil
	}
	return &botAPISender{
		token:  token,
		log:    log.With("module", "botapi"),
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

// sendText posts text (optionally HTML with inline markup) to a chat id.
func (s *botAPISender) sendText(ctx context.Context, chatID int64, text string, replyTo int, parseMode string, markup any) error {
	_, err := s.sendTextWithID(ctx, chatID, text, replyTo, parseMode, markup)
	return err
}

func (s *botAPISender) sendTextWithID(ctx context.Context, chatID int64, text string, replyTo int, parseMode string, markup any) (int, error) {
	if s == nil || chatID == 0 {
		return 0, errors.New("bot api: no token or chat id")
	}
	payload := map[string]any{
		"chat_id":                  chatID,
		"text":                     text,
		"disable_web_page_preview": false,
	}
	if replyTo != 0 {
		payload["reply_parameters"] = map[string]any{"message_id": replyTo}
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	var result struct {
		MessageID int `json:"message_id"`
	}
	if err := s.call(ctx, "sendMessage", payload, &result); err != nil {
		return 0, err
	}
	return result.MessageID, nil
}

// sendRichMessage posts a Telegram rich message with optional reply markup.
func (s *botAPISender) sendRichMessage(ctx context.Context, chatID int64, richMessage map[string]any, markup any) error {
	if s == nil || chatID == 0 || len(richMessage) == 0 {
		return errors.New("bot api: missing token, chat id or rich message")
	}
	payload := map[string]any{
		"chat_id":      chatID,
		"rich_message": richMessage,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return s.post(ctx, "sendRichMessage", payload)
}

func (s *botAPISender) copyMessage(ctx context.Context, chatID, fromChatID int64, messageID int) error {
	if s == nil || chatID == 0 || fromChatID == 0 || messageID == 0 {
		return errors.New("bot api: missing token or message identifiers")
	}
	return s.post(ctx, "copyMessage", map[string]any{
		"chat_id":      chatID,
		"from_chat_id": fromChatID,
		"message_id":   messageID,
	})
}

// sendPhotoURL asks Telegram to fetch the photo URL and posts it with a caption.
func (s *botAPISender) sendPhotoURL(ctx context.Context, chatID int64, photoURL, caption, parseMode string, markup any) error {
	if s == nil || chatID == 0 || strings.TrimSpace(photoURL) == "" {
		return errors.New("bot api: no token, chat id or photo url")
	}
	payload := map[string]any{
		"chat_id": chatID,
		"photo":   photoURL,
		"caption": caption,
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return s.post(ctx, "sendPhoto", payload)
}

func (s *botAPISender) sendPhoto(ctx context.Context, chatID int64, photo []byte, caption string, markup any) error {
	_, err := s.sendPhotoWithID(ctx, chatID, photo, caption, markup)
	return err
}

func (s *botAPISender) sendPhotoWithID(ctx context.Context, chatID int64, photo []byte, caption string, markup any) (int, error) {
	if s == nil || chatID == 0 || len(photo) == 0 {
		return 0, errors.New("bot api: no token, chat id or photo")
	}
	caption = styledHTMLText(caption)
	markup = styledBotAPIFields(markup)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"chat_id":    strconv.FormatInt(chatID, 10),
		"caption":    caption,
		"parse_mode": "HTML",
	}
	if markup != nil {
		encoded, err := json.Marshal(markup)
		if err != nil {
			return 0, fmt.Errorf("bot api: encode photo markup: %w", err)
		}
		fields["reply_markup"] = string(encoded)
	}
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return 0, fmt.Errorf("bot api: write photo field %s: %w", name, err)
		}
	}
	part, err := writer.CreateFormFile("photo", "now-playing.jpg")
	if err != nil {
		return 0, fmt.Errorf("bot api: create photo upload: %w", err)
	}
	if _, err := part.Write(photo); err != nil {
		return 0, fmt.Errorf("bot api: write photo upload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return 0, fmt.Errorf("bot api: finish photo upload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+s.token+"/sendPhoto", &body)
	if err != nil {
		return 0, redactBotToken(err, s.token)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, redactBotToken(err, s.token)
	}
	defer resp.Body.Close()
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Result      struct {
			MessageID int `json:"message_id"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, err
	}
	if !result.OK {
		return 0, fmt.Errorf("bot api: %s (status %d)", result.Description, resp.StatusCode)
	}
	if result.Result.MessageID == 0 {
		return 0, errors.New("bot api: sendPhoto returned no message id")
	}
	return result.Result.MessageID, nil
}

func (s *botAPISender) editPhoto(ctx context.Context, chatID int64, messageID int, photo []byte, caption string, markup any) error {
	if s == nil || chatID == 0 || messageID == 0 || len(photo) == 0 {
		return errors.New("bot api: no token, chat id, message id or photo")
	}
	caption = styledHTMLText(caption)
	markup = styledBotAPIFields(markup)
	media, err := json.Marshal(map[string]string{
		"type":       "photo",
		"media":      "attach://photo",
		"caption":    caption,
		"parse_mode": "HTML",
	})
	if err != nil {
		return fmt.Errorf("bot api: encode edited photo: %w", err)
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	fields := map[string]string{
		"chat_id":    strconv.FormatInt(chatID, 10),
		"message_id": strconv.Itoa(messageID),
		"media":      string(media),
	}
	if markup != nil {
		encoded, err := json.Marshal(markup)
		if err != nil {
			return fmt.Errorf("bot api: encode edited photo markup: %w", err)
		}
		fields["reply_markup"] = string(encoded)
	}
	for name, value := range fields {
		if err := writer.WriteField(name, value); err != nil {
			return fmt.Errorf("bot api: write edited photo field %s: %w", name, err)
		}
	}
	part, err := writer.CreateFormFile("photo", "now-playing.jpg")
	if err != nil {
		return fmt.Errorf("bot api: create edited photo upload: %w", err)
	}
	if _, err := part.Write(photo); err != nil {
		return fmt.Errorf("bot api: write edited photo upload: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("bot api: finish edited photo upload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+s.token+"/editMessageMedia", &body)
	if err != nil {
		return redactBotToken(err, s.token)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := s.client.Do(req)
	if err != nil {
		return redactBotToken(err, s.token)
	}
	defer resp.Body.Close()
	var result struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.OK {
		return ignoreUnmodified(fmt.Errorf("bot api: %s (status %d)", result.Description, resp.StatusCode))
	}
	return nil
}

// editText rewrites a text message in place, keeping it where it is.
func (s *botAPISender) editText(ctx context.Context, chatID int64, messageID int, text, parseMode string, markup any) error {
	if s == nil || chatID == 0 || messageID == 0 {
		return errors.New("bot api: no token, chat id or message id")
	}
	payload := map[string]any{
		"chat_id":                  chatID,
		"message_id":               messageID,
		"text":                     text,
		"disable_web_page_preview": false,
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return ignoreUnmodified(s.post(ctx, "editMessageText", payload))
}

func (s *botAPISender) editReplyMarkup(ctx context.Context, chatID int64, messageID int, markup any) error {
	if s == nil || chatID == 0 || messageID == 0 {
		return errors.New("bot api: no token, chat id or message id")
	}
	if markup != nil {
		markup = styledBotAPIFields(markup)
	}
	return ignoreUnmodified(s.post(ctx, "editMessageReplyMarkup", map[string]any{
		"chat_id":      chatID,
		"message_id":   messageID,
		"reply_markup": markup,
	}))
}

// editRichMessage replaces a message's content with Telegram rich HTML.
func (s *botAPISender) editRichMessage(ctx context.Context, chatID int64, messageID int, richMessage map[string]any, markup any) error {
	if s == nil || chatID == 0 || messageID == 0 || len(richMessage) == 0 {
		return errors.New("bot api: missing token, chat id, message id or rich message")
	}
	payload := map[string]any{
		"chat_id":      chatID,
		"message_id":   messageID,
		"rich_message": richMessage,
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return ignoreUnmodified(s.post(ctx, "editMessageText", payload))
}

// editCaption rewrites a media message's caption in place.
func (s *botAPISender) editCaption(ctx context.Context, chatID int64, messageID int, caption, parseMode string, markup any) error {
	if s == nil || chatID == 0 || messageID == 0 {
		return errors.New("bot api: no token, chat id or message id")
	}
	payload := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"caption":    caption,
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	if markup != nil {
		payload["reply_markup"] = markup
	}
	return ignoreUnmodified(s.post(ctx, "editMessageCaption", payload))
}

// ignoreUnmodified treats an unchanged edit as success: tapping the same button
// twice must not fall through to sending a duplicate message.
func ignoreUnmodified(err error) error {
	if err != nil && strings.Contains(err.Error(), "message is not modified") {
		return nil
	}
	return err
}

// deleteMessage removes one message from a chat.
func (s *botAPISender) deleteMessage(ctx context.Context, chatID int64, messageID int) error {
	if s == nil || chatID == 0 || messageID == 0 {
		return errors.New("bot api: no token, chat id or message id")
	}
	return s.post(ctx, "deleteMessage", map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
	})
}

// botChatMember is the part of getChatAdministrators we need.
type botChatMember struct {
	Status string `json:"status"`
	User   struct {
		ID int64 `json:"id"`
	} `json:"user"`
}

// chatAdministrators returns the admin user ids of a chat.
func (s *botAPISender) chatAdministrators(ctx context.Context, chatID int64) (map[int64]bool, error) {
	if s == nil || chatID == 0 {
		return nil, errors.New("bot api: no token or chat id")
	}
	var members []botChatMember
	if err := s.call(ctx, "getChatAdministrators", map[string]any{"chat_id": chatID}, &members); err != nil {
		return nil, err
	}
	ids := make(map[int64]bool, len(members))
	for _, member := range members {
		if member.User.ID != 0 {
			ids[member.User.ID] = true
		}
	}
	return ids, nil
}

func (s *botAPISender) createAssistantInvite(ctx context.Context, chatID int64) (string, error) {
	if s == nil || chatID == 0 {
		return "", errors.New("bot api: no token or chat id for assistant invite")
	}
	var result struct {
		InviteLink string `json:"invite_link"`
	}
	err := s.call(ctx, "createChatInviteLink", map[string]any{
		"chat_id":      chatID,
		"name":         "assistant auto-join",
		"expire_date":  time.Now().Add(5 * time.Minute).Unix(),
		"member_limit": 1,
	}, &result)
	if err != nil {
		return "", fmt.Errorf("bot api: create assistant invite: %w", err)
	}
	if strings.TrimSpace(result.InviteLink) == "" {
		return "", errors.New("bot api: create assistant invite returned an empty link")
	}
	return result.InviteLink, nil
}

func (s *botAPISender) revokeAssistantInvite(ctx context.Context, chatID int64, inviteLink string) error {
	if s == nil || chatID == 0 || strings.TrimSpace(inviteLink) == "" {
		return errors.New("bot api: no token, chat id or invite link to revoke")
	}
	return s.post(ctx, "revokeChatInviteLink", map[string]any{
		"chat_id":     chatID,
		"invite_link": inviteLink,
	})
}

// post calls a Bot API method and returns a non-nil error on failure.
func (s *botAPISender) post(ctx context.Context, method string, payload map[string]any) error {
	return s.call(ctx, method, payload, nil)
}

// call invokes a Bot API method and decodes its result into out when non-nil.
func (s *botAPISender) call(ctx context.Context, method string, payload map[string]any, out any) error {
	payload = styledBotAPIFields(payload).(map[string]any)
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+s.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return redactBotToken(err, s.token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return redactBotToken(err, s.token)
	}
	defer resp.Body.Close()
	var result struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	if !result.OK {
		return fmt.Errorf("bot api: %s (status %d)", result.Description, resp.StatusCode)
	}
	if out != nil && len(result.Result) > 0 {
		return json.Unmarshal(result.Result, out)
	}
	return nil
}

func newLogAPISender(token, chatID string, log *slog.Logger) *logAPISender {
	token = strings.TrimSpace(token)
	chatID = strings.TrimSpace(chatID)
	if token == "" || chatID == "" {
		return nil
	}
	// Usernames and Saved Messages go through MTProto, which resolves them.
	if strings.HasPrefix(chatID, "@") || strings.EqualFold(chatID, "me") || strings.EqualFold(chatID, "self") {
		return nil
	}
	if !strings.HasPrefix(chatID, "-") {
		return nil
	}
	return &logAPISender{
		token:  token,
		chatID: chatID,
		log:    log.With("module", "audit"),
		client: &http.Client{Timeout: 20 * time.Second},
	}
}

// Send delivers text to the log chat without blocking the caller.
func (s *logAPISender) Send(ctx context.Context, text string) {
	s.send(ctx, styledBotText(text), "")
}

func (s *logAPISender) SendHTML(ctx context.Context, text string) {
	s.send(ctx, styledHTMLText(text), "HTML")
}

func (s *logAPISender) send(ctx context.Context, text, parseMode string) {
	if s == nil {
		return
	}
	payload := map[string]any{
		"chat_id":                  s.chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	}
	if parseMode != "" {
		payload["parse_mode"] = parseMode
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		s.log.Warn("could not encode audit message", "err", err)
		return
	}
	go func() {
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(sendCtx, http.MethodPost,
			"https://api.telegram.org/bot"+s.token+"/sendMessage", bytes.NewReader(encoded))
		if err != nil {
			s.log.Warn("could not build audit request", "err", redactBotToken(err, s.token))
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			s.log.Warn("could not send audit log", "err", redactBotToken(err, s.token))
			return
		}
		defer resp.Body.Close()
		var result struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
		}
		err = json.NewDecoder(resp.Body).Decode(&result)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.log.Warn("could not read audit response", "err", err)
			return
		}
		if !result.OK {
			s.log.Warn("telegram rejected the audit message", "status", resp.StatusCode, "description", result.Description)
			return
		}
		s.log.Info("audit log delivered", "chat", s.chatID)
	}()
}
