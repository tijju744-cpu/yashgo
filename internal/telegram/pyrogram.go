// Yash Go Music Bot
// File: internal/telegram/pyrogram.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/gotd/td/crypto"
	"github.com/gotd/td/session"
)

// pyrogramSession decodes a Pyrogram v2 string session:
//
//	struct.pack(">BI?256sQ?", dc_id, api_id, test_mode, auth_key, user_id, is_bot)
//
// String session generators used by most music bots emit this format, while
// gotd only ships a Telethon decoder, so we handle it here.
func pyrogramSession(raw string, expectedAppID int) (*session.Data, error) {
	raw = strings.TrimSpace(raw)
	buf, err := decodeSessionBase64(raw)
	if err != nil {
		return nil, err
	}
	if len(buf) != 271 {
		return nil, fmt.Errorf("pyrogram session: unexpected length %d (want 271)", len(buf))
	}

	dcID := int(buf[0])
	apiID := int(binary.BigEndian.Uint32(buf[1:5]))
	testMode := buf[5] != 0
	if dcID < 1 || dcID > 5 {
		return nil, fmt.Errorf("pyrogram session: invalid dc id %d", dcID)
	}
	if testMode {
		return nil, fmt.Errorf("pyrogram session: test DC sessions are not supported")
	}
	if expectedAppID != 0 && apiID != expectedAppID {
		return nil, fmt.Errorf("pyrogram session was created for api_id %d, but TG_APP_ID is %d", apiID, expectedAppID)
	}

	var key crypto.Key
	copy(key[:], buf[6:6+256])
	id := key.WithID().ID

	userID := int64(binary.BigEndian.Uint64(buf[262:270]))
	isBot := buf[270] != 0
	if isBot {
		return nil, fmt.Errorf("pyrogram session belongs to a bot, but the assistant must be a user account")
	}

	return &session.Data{
		DC:        dcID,
		Addr:      dcAddress(dcID),
		AuthKey:   key[:],
		AuthKeyID: id[:],
		UserID:    userID,
		Bot:       false,
	}, nil
}

func decodeSessionBase64(raw string) ([]byte, error) {
	encodings := []*base64.Encoding{
		base64.URLEncoding,
		base64.RawURLEncoding,
		base64.StdEncoding,
		base64.RawStdEncoding,
	}
	var lastErr error
	for _, encoding := range encodings {
		buf, err := encoding.DecodeString(raw)
		if err == nil {
			return buf, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("session string: %w", lastErr)
}

// dcAddress returns the public MTProto endpoint of a production DC, used by
// gotd for logging and as a fallback address.
func dcAddress(dc int) string {
	switch dc {
	case 1:
		return "149.154.175.50:443"
	case 2:
		return "149.154.167.51:443"
	case 3:
		return "149.154.175.100:443"
	case 4:
		return "149.154.167.91:443"
	case 5:
		return "91.108.56.130:443"
	default:
		return ""
	}
}
