// Yash Go Music Bot
// File: internal/music/track.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import (
	"net/url"
	"strings"
	"time"

	"github.com/gotd/td/tg"
)

// Track is one queue entry.
type Track struct {
	Title            string
	URL              string
	Duration         time.Duration
	Uploader         string
	Artist           string
	Thumbnail        string
	Live             bool
	Video            bool
	TelegramDocument *tg.Document
	TelegramOwner    *tg.InputUser
	RequesterID      int64
	RequesterName    string
}

func trackKey(t Track) string {
	rawURL := strings.TrimSpace(t.URL)
	if rawURL != "" {
		if parsed, err := url.Parse(rawURL); err == nil && parsed.Host != "" {
			host := strings.ToLower(parsed.Hostname())
			if host == "youtu.be" {
				if id := strings.Trim(parsed.Path, "/"); id != "" {
					return "youtube:" + id
				}
			}
			if host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") {
				if id := parsed.Query().Get("v"); id != "" {
					return "youtube:" + id
				}
				parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
				if len(parts) == 2 && (parts[0] == "shorts" || parts[0] == "embed" || parts[0] == "live") {
					return "youtube:" + parts[1]
				}
			}

			parsed.Scheme = strings.ToLower(parsed.Scheme)
			parsed.Host = strings.ToLower(parsed.Host)
			parsed.Fragment = ""
			query := parsed.Query()
			query.Del("si")
			query.Del("feature")
			for key := range query {
				if strings.HasPrefix(strings.ToLower(key), "utm_") {
					query.Del(key)
				}
			}
			parsed.RawQuery = query.Encode()
			parsed.Path = strings.TrimSuffix(parsed.Path, "/")
			return parsed.String()
		}
		return rawURL
	}

	title := strings.ToLower(strings.Join(strings.Fields(t.Title), " "))
	if title == "" {
		return ""
	}
	return "title:" + title
}

// FormatDuration renders a duration as m:ss or h:mm:ss.
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "live"
	}
	d = d.Round(time.Second)
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	s := int((d % time.Minute) / time.Second)
	if h > 0 {
		return pad(h) + ":" + pad(m) + ":" + pad(s)
	}
	return pad(m) + ":" + pad(s)
}

func pad(v int) string {
	if v < 10 {
		return "0" + itoa(v)
	}
	return itoa(v)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
