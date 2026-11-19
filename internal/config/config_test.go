// Yash Go Music Bot
// File: internal/config/config_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package config

import (
	"reflect"
	"testing"
)

func TestEnvStringListSplitsAndTrimsValues(t *testing.T) {
	t.Setenv("START_IMAGES", " https://one.example/a.jpg, ,https://two.example/b.jpg ")
	got := envStringList("START_IMAGES", []string{"fallback"})
	want := []string{"https://one.example/a.jpg", "https://two.example/b.jpg"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("image URLs = %#v, want %#v", got, want)
	}
}
