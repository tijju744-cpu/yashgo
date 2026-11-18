package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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
	if s == nil || chatID == 0 {
		return errors.New("bot api: no token or chat id")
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
	return s.post(ctx, "sendMessage", payload)
}

// sendVideo posts a video by URL with a caption and optional inline markup.
// Telegram fetches the URL itself, so nothing is downloaded by the bot.
func (s *botAPISender) sendVideo(ctx context.Context, chatID int64, videoURL, caption string, replyTo int, parseMode string, markup any) error {
	if s == nil || chatID == 0 || strings.TrimSpace(videoURL) == "" {
		return errors.New("bot api: no token, chat id or video url")
	}
	payload := map[string]any{
		"chat_id":            chatID,
		"video":              videoURL,
		"caption":            caption,
		"supports_streaming": true,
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
	return s.post(ctx, "sendVideo", payload)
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

// post calls a Bot API method and returns a non-nil error on failure.
func (s *botAPISender) post(ctx context.Context, method string, payload map[string]any) error {
	return s.call(ctx, method, payload, nil)
}

// call invokes a Bot API method and decodes its result into out when non-nil.
func (s *botAPISender) call(ctx context.Context, method string, payload map[string]any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+s.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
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
	if s == nil {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"chat_id":                  s.chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	if err != nil {
		s.log.Warn("could not encode audit message", "err", err)
		return
	}
	go func() {
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 25*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(sendCtx, http.MethodPost,
			"https://api.telegram.org/bot"+s.token+"/sendMessage", bytes.NewReader(payload))
		if err != nil {
			s.log.Warn("could not build audit request", "err", err)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.client.Do(req)
		if err != nil {
			s.log.Warn("could not send audit log", "err", err)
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
