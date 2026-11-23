// Yash Go Music Bot
// File: internal/audio/pipeline_smoke_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package audio

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBuildArgsCanMuteAudio(t *testing.T) {
	args := buildArgs("https://audio.example/stream", Options{Volume: 0})
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-af" && args[i+1] == "volume=0.00" {
			return
		}
	}
	t.Fatalf("ffmpeg args do not mute at volume zero: %v", args)
}

// TestPipelineSmoke checks that ffmpeg output is demuxed into 20 ms Opus
// packets. It is skipped when ffmpeg is not available.
func TestPipelineSmoke(t *testing.T) {
	ffmpeg := os.Getenv("FFMPEG_PATH")
	if ffmpeg == "" {
		ffmpeg = "ffmpeg"
	}
	if _, err := exec.LookPath(ffmpeg); err != nil {
		t.Skip("ffmpeg not available:", err)
	}

	dir := t.TempDir()
	src := filepath.Join(dir, "tone.mp3")
	gen := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:a", "libmp3lame", src)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate tone: %v: %s", err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	stream, err := Start(ctx, ffmpeg, src, Options{Volume: 80})
	if err != nil {
		t.Fatalf("start stream: %v", err)
	}
	defer stream.Close()

	packets := 0
	total := 0
	for {
		packet, err := stream.NextPacket()
		if err != nil {
			break
		}
		if len(packet) == 0 {
			t.Fatalf("empty opus packet")
		}
		packets++
		total += len(packet)
	}
	if packets < 40 {
		t.Fatalf("expected ~50 packets for 1s of audio, got %d (%d bytes)", packets, total)
	}
	t.Logf("demuxed %d opus packets (%d bytes)", packets, total)
}
