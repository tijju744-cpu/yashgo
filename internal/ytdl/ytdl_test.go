// Yash Go Music Bot
// File: internal/ytdl/ytdl_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package ytdl

import "testing"

func TestRawInfoMapsArtistMetadata(t *testing.T) {
	tests := []struct {
		name string
		raw  rawInfo
		want string
	}{
		{name: "artist", raw: rawInfo{Artist: "Arijit Singh", Creator: "Creator"}, want: "Arijit Singh"},
		{name: "creator fallback", raw: rawInfo{Creator: "Shreya Ghoshal"}, want: "Shreya Ghoshal"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.raw.toInfo().Artist; got != tt.want {
				t.Fatalf("Artist = %q, want %q", got, tt.want)
			}
		})
	}
}
