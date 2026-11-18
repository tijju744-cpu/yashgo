// Yash Go Music Bot
// File: internal/audio/ogg.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

// Package audio turns a remote stream into Opus packets ready for the
// Telegram group call: ffmpeg downloads/decodes/encodes, the Ogg reader pulls
// the packets out.
package audio

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
)

// oggReader walks Ogg pages and reassembles packets. ffmpeg is asked for 20 ms
// Opus frames in an Ogg container, so every packet it yields is one 20 ms
// audio frame. A single Ogg page usually carries many packets, so completed
// packets are queued and handed out one by one.
type oggReader struct {
	r     *bufio.Reader
	queue [][]byte
	cur   []byte
}

func newOggReader(r io.Reader) *oggReader {
	return &oggReader{r: bufio.NewReaderSize(r, 128*1024)}
}

var errBadOggPage = errors.New("audio: corrupt ogg stream")

// nextPacket returns the next complete packet of the stream.
func (o *oggReader) nextPacket() ([]byte, error) {
	for len(o.queue) == 0 {
		if err := o.readPage(); err != nil {
			return nil, err
		}
	}
	packet := o.queue[0]
	o.queue = o.queue[1:]
	return packet, nil
}

// readPage reads one Ogg page and appends the packets it completes.
func (o *oggReader) readPage() error {
	header := make([]byte, 27)
	if _, err := io.ReadFull(o.r, header); err != nil {
		return err
	}
	if !bytes.Equal(header[0:4], []byte("OggS")) {
		return fmt.Errorf("%w: bad capture pattern", errBadOggPage)
	}

	segments := int(header[26])
	table := make([]byte, segments)
	if _, err := io.ReadFull(o.r, table); err != nil {
		return err
	}

	total := 0
	for _, n := range table {
		total += int(n)
	}
	data := make([]byte, total)
	if _, err := io.ReadFull(o.r, data); err != nil {
		return err
	}

	offset := 0
	for _, n := range table {
		o.cur = append(o.cur, data[offset:offset+int(n)]...)
		offset += int(n)
		// A lacing value below 255 terminates the current packet.
		if n < 255 {
			if len(o.cur) > 0 {
				o.queue = append(o.queue, o.cur)
			}
			o.cur = nil
		}
	}
	return nil
}

func isCodecHeader(packet []byte) bool {
	return bytes.HasPrefix(packet, []byte("OpusHead")) || bytes.HasPrefix(packet, []byte("OpusTags"))
}

// boundedBuffer keeps the tail of ffmpeg's stderr for diagnostics without
// letting a chatty process grow memory.
type boundedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func newBoundedBuffer(limit int) *boundedBuffer {
	return &boundedBuffer{limit: limit}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.buf.Write(p)
	if b.buf.Len() > b.limit {
		trimmed := b.buf.Bytes()[b.buf.Len()-b.limit:]
		kept := make([]byte, len(trimmed))
		copy(kept, trimmed)
		b.buf.Reset()
		b.buf.Write(kept)
	}
	return len(p), nil
}

func (b *boundedBuffer) String() string {
	return string(bytes.TrimSpace(b.buf.Bytes()))
}
