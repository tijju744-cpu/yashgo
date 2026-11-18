// Yash Go Music Bot
// File: internal/telegram/login.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/tg"

	"gomusicbot/internal/config"
)

// authenticator implements auth.UserAuthenticator for the assistant account.
// Values from the environment win; anything missing is asked on stdin, so the
// first start works both interactively and headless (with env vars).
type authenticator struct {
	phone    string
	password string
	code     string
	in       *bufio.Reader
	log      *slog.Logger
}

func newAuthenticator(cfg *config.Config, log *slog.Logger) authenticator {
	return authenticator{
		phone:    strings.TrimSpace(cfg.Phone),
		password: cfg.Password,
		code:     strings.TrimSpace(cfg.AuthCode),
		in:       bufio.NewReader(os.Stdin),
		log:      log,
	}
}

func (a authenticator) Phone(ctx context.Context) (string, error) {
	if a.phone != "" {
		return a.phone, nil
	}
	return a.prompt("Phone number (international format, e.g. +919876543210): ")
}

func (a authenticator) Password(ctx context.Context) (string, error) {
	if a.password != "" {
		return a.password, nil
	}
	return a.prompt("Two-step verification password: ")
}

func (a authenticator) Code(ctx context.Context, sentCode *tg.AuthSentCode) (string, error) {
	if a.code != "" {
		return a.code, nil
	}
	return a.prompt("Login code sent by Telegram: ")
}

func (a authenticator) AcceptTermsOfService(ctx context.Context, tos tg.HelpTermsOfService) error {
	return nil
}

func (a authenticator) SignUp(ctx context.Context) (auth.UserInfo, error) {
	return auth.UserInfo{}, errors.New("this phone number has no Telegram account yet; sign up in an official app first")
}

func (a authenticator) prompt(label string) (string, error) {
	if a.in == nil {
		return "", errors.New("stdin is not available; set TG_PHONE / TG_AUTH_CODE / TG_PASSWORD instead")
	}
	fmt.Print(label)
	line, err := a.in.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("read input: %w", err)
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return "", errors.New("empty input")
	}
	return line, nil
}
