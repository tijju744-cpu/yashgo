// Yash Go Music Bot
// File: cmd/musicbot/main.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Command musicbot runs the Telegram music assistant.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gomusicbot/internal/config"
	"gomusicbot/internal/logger"
	"gomusicbot/internal/telegram"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log, closeLog, err := logger.New(cfg.LogLevel, cfg.LogFile)
	if err != nil {
		return fmt.Errorf("logger: %w", err)
	}
	defer closeLog()

	log.Info("starting telegram music assistant",
		"prefix", cfg.Prefix,
		"session", cfg.SessionFile,
		"data", cfg.DataFile,
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for {
		bot, err := telegram.New(cfg, log)
		if err != nil {
			return err
		}
		err = bot.Run(ctx)
		if !errors.Is(err, telegram.ErrRestartRequested) {
			if err != nil {
				return err
			}
			break
		}
		log.Info("restarting bot after graceful shutdown")
		timer := time.NewTimer(750 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	log.Info("stopped")
	return nil
}
