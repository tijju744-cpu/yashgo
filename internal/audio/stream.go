// Yash Go Music Bot
// File: internal/audio/stream.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package audio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options controls the ffmpeg pipeline.
type Options struct {
	// Volume in percent (100 = untouched).
	Volume int
	// Offset seeks into the track before decoding.
	Offset time.Duration
	// Filters is an ffmpeg audio filter chain applied after the volume.
	Filters []string
	// Bitrate is the Opus encoder bitrate in bits per second.
	Bitrate int
}

// Stream is a running ffmpeg process yielding 20 ms Opus packets.
type Stream struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	reader *oggReader
	stderr *boundedBuffer

	waitOnce  sync.Once
	waitErr   error
	closeOnce sync.Once
}

// Start spawns ffmpeg for url. The caller must call Close.
func Start(ctx context.Context, ffmpegPath, url string, opts Options) (*Stream, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, errors.New("audio: empty stream url")
	}
	if strings.TrimSpace(ffmpegPath) == "" {
		ffmpegPath = "ffmpeg"
	}

	cmd := exec.CommandContext(ctx, ffmpegPath, buildArgs(url, opts)...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("audio: stdout pipe: %w", err)
	}
	stderr := newBoundedBuffer(8 << 10)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("audio: start ffmpeg: %w", err)
	}
	return &Stream{
		cmd:    cmd,
		stdout: stdout,
		reader: newOggReader(stdout),
		stderr: stderr,
	}, nil
}

func buildArgs(url string, opts Options) []string {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin",
		"-probesize", "262144",
		"-analyzeduration", "250000",
	}
	// Connection resilience options only exist for HTTP(S) inputs; ffmpeg
	// refuses to start when they are passed for a local file.
	if isHTTP(url) {
		args = append(args,
			"-reconnect", "1",
			"-reconnect_streamed", "1",
			"-reconnect_delay_max", "2",
		)
	}
	if opts.Offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(opts.Offset.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", url, "-vn", "-sn", "-dn")

	filters := make([]string, 0, len(opts.Filters)+1)
	if opts.Volume < 0 {
		opts.Volume = 0
	}
	if opts.Volume > 200 {
		opts.Volume = 200
	}
	if opts.Volume != 100 {
		filters = append(filters, fmt.Sprintf("volume=%.2f", float64(opts.Volume)/100))
	}
	filters = append(filters, opts.Filters...)
	if len(filters) > 0 {
		args = append(args, "-af", strings.Join(filters, ","))
	}

	args = append(args,
		"-ac", "2",
		"-ar", "48000",
		"-c:a", "libopus",
		"-b:a", audioBitrate(opts.Bitrate),
		"-vbr", "on",
		"-compression_level", "5",
		"-frame_duration", "20",
		"-application", "audio",
		"-flush_packets", "1",
		"-f", "ogg",
		"pipe:1",
	)
	return args
}

func audioBitrate(bitrate int) string {
	if bitrate < 16000 || bitrate > 512000 {
		bitrate = 128000
	}
	return strconv.Itoa(bitrate)
}

func isHTTP(url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

// NextPacket returns the next Opus frame (20 ms of audio).
func (s *Stream) NextPacket() ([]byte, error) {
	for {
		packet, err := s.reader.nextPacket()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				if waitErr := s.wait(); waitErr != nil {
					details := s.Diagnostics()
					if details != "" {
						return nil, fmt.Errorf("audio: ffmpeg exited: %w: %s", waitErr, details)
					}
					return nil, fmt.Errorf("audio: ffmpeg exited: %w", waitErr)
				}
			}
			return nil, err
		}
		if isCodecHeader(packet) {
			continue
		}
		return packet, nil
	}
}

// Diagnostics returns the tail of ffmpeg's stderr, useful in error messages.
func (s *Stream) Diagnostics() string {
	if s.stderr == nil {
		return ""
	}
	return s.stderr.String()
}

// Close kills ffmpeg and releases the pipe.
func (s *Stream) Close() {
	s.closeOnce.Do(func() {
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.stdout.Close()
		_ = s.wait()
	})
}

func (s *Stream) wait() error {
	s.waitOnce.Do(func() {
		s.waitErr = s.cmd.Wait()
	})
	return s.waitErr
}
