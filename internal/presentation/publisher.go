// Yash Go Music Bot
// File: internal/presentation/publisher.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package presentation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
)

const (
	videoPayloadType = 100
	videoRTXType     = 101
)

type joinPayload struct {
	Ufrag        string        `json:"ufrag"`
	Password     string        `json:"pwd"`
	Fingerprints []fingerprint `json:"fingerprints"`
	SSRCGroups   []ssrcGroup   `json:"ssrc-groups"`
}

type fingerprint struct {
	Hash        string `json:"hash"`
	Setup       string `json:"setup"`
	Fingerprint string `json:"fingerprint"`
}

type ssrcGroup struct {
	Semantics string  `json:"semantics"`
	Sources   []int32 `json:"sources"`
}

type joinResponse struct {
	Transport transport `json:"transport"`
	Audio     *media    `json:"audio"`
	Video     *media    `json:"video"`
}

type transport struct {
	Ufrag        string        `json:"ufrag"`
	Password     string        `json:"pwd"`
	Fingerprints []fingerprint `json:"fingerprints"`
	Candidates   []candidate   `json:"candidates"`
}

type candidate struct {
	Foundation string `json:"foundation"`
	Component  string `json:"component"`
	Protocol   string `json:"protocol"`
	Priority   string `json:"priority"`
	IP         string `json:"ip"`
	Port       string `json:"port"`
	Type       string `json:"type"`
	Generation string `json:"generation"`
}

type media struct {
	PayloadTypes  []payloadType  `json:"payload-types"`
	RTPExtensions []rtpExtension `json:"rtp-hdrexts"`
}

type payloadType struct {
	ID            int               `json:"id"`
	Name          string            `json:"name"`
	ClockRate     int               `json:"clockrate"`
	Channels      int               `json:"channels,omitempty"`
	Parameters    map[string]string `json:"parameters,omitempty"`
	FeedbackTypes []feedback        `json:"rtcp-fbs,omitempty"`
}

type feedback struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype,omitempty"`
}

type rtpExtension struct {
	ID  int    `json:"id"`
	URI string `json:"uri"`
}

// Play joins the Telegram presentation transport and streams a video URL until
// it ends or ctx is canceled. The main group-call connection carries audio.
func Play(ctx context.Context, api *tg.Client, call *tg.InputGroupCall, ffmpegPath, videoURL string, offset time.Duration, currentPosition func() time.Duration) (resultErr error) {
	if api == nil || call == nil {
		return errors.New("video presentation requires an active assistant group call")
	}
	if strings.TrimSpace(videoURL) == "" {
		return errors.New("video presentation URL is empty")
	}

	pc, videoTrack, err := newPeerConnection()
	if err != nil {
		return err
	}
	defer pc.Close()

	connected := make(chan struct{})
	var connectedOnce sync.Once
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateConnected {
			connectedOnce.Do(func() { close(connected) })
		}
	})

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return fmt.Errorf("create presentation offer: %w", err)
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(offer); err != nil {
		return fmt.Errorf("set presentation offer: %w", err)
	}
	select {
	case <-gathered:
	case <-time.After(8 * time.Second):
		return errors.New("timed out gathering presentation network candidates")
	case <-ctx.Done():
		return ctx.Err()
	}

	local := pc.LocalDescription()
	if local == nil {
		return errors.New("presentation offer was not gathered")
	}
	payload, err := makeJoinPayload(local.SDP)
	if err != nil {
		return err
	}
	rawPayload, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode presentation join payload: %w", err)
	}

	updates, err := api.PhoneJoinGroupCallPresentation(ctx, &tg.PhoneJoinGroupCallPresentationRequest{
		Call:   call,
		Params: tg.DataJSON{Data: string(rawPayload)},
	})
	if err != nil {
		return fmt.Errorf("join group-call presentation: %w", err)
	}
	defer func() {
		leaveCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, leaveErr := api.PhoneLeaveGroupCallPresentation(leaveCtx, call); leaveErr != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("leave group-call presentation: %w", leaveErr))
		}
	}()

	params, err := presentationConnectionParams(updates)
	if err != nil {
		return err
	}
	answer, err := makeAnswerSDP(params)
	if err != nil {
		return err
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		return fmt.Errorf("apply presentation answer: %w", err)
	}

	select {
	case <-connected:
	case <-time.After(30 * time.Second):
		return errors.New("timed out connecting the video presentation")
	case <-ctx.Done():
		return ctx.Err()
	}

	if currentPosition != nil {
		offset = currentPosition()
	}
	err = streamRTP(ctx, ffmpegPath, videoURL, offset, videoTrack)
	return err
}

func newPeerConnection() (*webrtc.PeerConnection, *webrtc.TrackLocalStaticRTP, error) {
	engine := &webrtc.MediaEngine{}
	codecs := []struct {
		codec webrtc.RTPCodecParameters
		kind  webrtc.RTPCodecType
	}{
		{
			codec: webrtc.RTPCodecParameters{
				RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000},
				PayloadType:        videoPayloadType,
			},
			kind: webrtc.RTPCodecTypeVideo,
		},
		{
			codec: webrtc.RTPCodecParameters{
				RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeRTX, ClockRate: 90000, SDPFmtpLine: "apt=100"},
				PayloadType:        videoRTXType,
			},
			kind: webrtc.RTPCodecTypeVideo,
		},
	}
	for _, entry := range codecs {
		if err := engine.RegisterCodec(entry.codec, entry.kind); err != nil {
			return nil, nil, fmt.Errorf("register presentation codec: %w", err)
		}
	}
	extensions := []struct {
		uri  string
		kind webrtc.RTPCodecType
	}{
		{"http://www.webrtc.org/experiments/rtp-hdrext/abs-send-time", webrtc.RTPCodecTypeVideo},
		{"http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01", webrtc.RTPCodecTypeVideo},
	}
	for _, extension := range extensions {
		if err := engine.RegisterHeaderExtension(webrtc.RTPHeaderExtensionCapability{URI: extension.uri}, extension.kind); err != nil {
			return nil, nil, fmt.Errorf("register presentation RTP extension: %w", err)
		}
	}

	interceptors := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(engine, interceptors); err != nil {
		return nil, nil, fmt.Errorf("register presentation interceptors: %w", err)
	}
	api := webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithInterceptorRegistry(interceptors))
	pc, err := api.NewPeerConnection(webrtc.Configuration{
		ICEServers: []webrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
			{URLs: []string{"stun:stun1.l.google.com:19302"}},
		},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("create presentation peer connection: %w", err)
	}
	videoTrack, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeVP8, ClockRate: 90000},
		"video", "presentation-video",
	)
	if err != nil {
		_ = pc.Close()
		return nil, nil, fmt.Errorf("create presentation video track: %w", err)
	}
	if _, err := pc.AddTransceiverFromTrack(videoTrack, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionSendonly}); err != nil {
		_ = pc.Close()
		return nil, nil, fmt.Errorf("add presentation video track: %w", err)
	}
	return pc, videoTrack, nil
}

func makeJoinPayload(sdp string) (joinPayload, error) {
	ufrag, password, hash, digest := extractLocalICE(sdp)
	if ufrag == "" || password == "" || digest == "" {
		return joinPayload{}, errors.New("presentation SDP is missing ICE or DTLS credentials")
	}

	videoSSRC, videoRTXSSRC, err := ssrcsFromSDP(sdp)
	if err != nil {
		return joinPayload{}, err
	}
	if videoRTXSSRC == 0 {
		return joinPayload{}, errors.New("presentation SDP is missing the VP8 retransmission SSRC")
	}
	return joinPayload{
		Ufrag:        ufrag,
		Password:     password,
		Fingerprints: []fingerprint{{Hash: hash, Setup: "passive", Fingerprint: digest}},
		SSRCGroups: []ssrcGroup{{
			Semantics: "FID",
			Sources:   []int32{int32(videoSSRC), int32(videoRTXSSRC)},
		}},
	}, nil
}

func extractLocalICE(sdp string) (ufrag, password, hash, digest string) {
	for _, line := range strings.Split(sdp, "\r\n") {
		switch {
		case strings.HasPrefix(line, "a=ice-ufrag:"):
			ufrag = strings.TrimPrefix(line, "a=ice-ufrag:")
		case strings.HasPrefix(line, "a=ice-pwd:"):
			password = strings.TrimPrefix(line, "a=ice-pwd:")
		case strings.HasPrefix(line, "a=fingerprint:"):
			parts := strings.SplitN(strings.TrimPrefix(line, "a=fingerprint:"), " ", 2)
			if len(parts) == 2 {
				hash, digest = parts[0], parts[1]
			}
		}
	}
	return
}

func ssrcsFromSDP(sdp string) (video, videoRTX uint32, err error) {
	mediaKind := ""
	for _, line := range strings.Split(sdp, "\r\n") {
		if strings.HasPrefix(line, "m=") {
			fields := strings.Fields(strings.TrimPrefix(line, "m="))
			if len(fields) > 0 {
				mediaKind = fields[0]
			}
			continue
		}
		if strings.HasPrefix(line, "a=ssrc-group:FID ") && mediaKind == "video" {
			fields := strings.Fields(strings.TrimPrefix(line, "a=ssrc-group:FID "))
			if len(fields) == 2 {
				parsedVideo, parseErr := strconv.ParseUint(fields[0], 10, 32)
				if parseErr != nil {
					return 0, 0, fmt.Errorf("parse presentation video SSRC: %w", parseErr)
				}
				parsedRTX, parseErr := strconv.ParseUint(fields[1], 10, 32)
				if parseErr != nil {
					return 0, 0, fmt.Errorf("parse presentation RTX SSRC: %w", parseErr)
				}
				video, videoRTX = uint32(parsedVideo), uint32(parsedRTX)
				continue
			}
		}
		if strings.HasPrefix(line, "a=ssrc:") {
			fields := strings.Fields(strings.TrimPrefix(line, "a=ssrc:"))
			if len(fields) == 0 {
				continue
			}
			value, parseErr := strconv.ParseUint(fields[0], 10, 32)
			if parseErr != nil {
				return 0, 0, fmt.Errorf("parse presentation SSRC: %w", parseErr)
			}
			if mediaKind == "video" && video == 0 {
				video = uint32(value)
			}
		}
	}
	if video == 0 {
		return 0, 0, errors.New("presentation SDP is missing video SSRC")
	}
	return
}

func presentationConnectionParams(updates tg.UpdatesClass) (string, error) {
	var list []tg.UpdateClass
	switch result := updates.(type) {
	case *tg.Updates:
		list = result.Updates
	case *tg.UpdatesCombined:
		list = result.Updates
	case *tg.UpdateShort:
		list = []tg.UpdateClass{result.Update}
	}
	for _, update := range list {
		if connection, ok := update.(*tg.UpdateGroupCallConnection); ok && connection.Presentation {
			return connection.Params.Data, nil
		}
	}
	return "", errors.New("Telegram returned no presentation connection parameters")
}

func makeAnswerSDP(raw string) (string, error) {
	var response joinResponse
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		return "", fmt.Errorf("decode Telegram presentation parameters: %w", err)
	}
	port, ok := remotePort(response.Transport.Candidates)
	if !ok {
		return "", errors.New("Telegram presentation parameters have no usable ICE candidate")
	}
	address := remoteAddress(response.Transport.Candidates)
	if len(response.Transport.Fingerprints) == 0 {
		return "", errors.New("Telegram presentation parameters have no DTLS fingerprint")
	}
	if response.Video == nil || len(response.Video.PayloadTypes) == 0 {
		return "", errors.New("Telegram presentation parameters have no video codec")
	}
	videoCodecs, err := offeredVideoCodecs(response.Video)
	if err != nil {
		return "", err
	}
	videoPayloads := make([]string, 0, len(videoCodecs))
	for _, codec := range videoCodecs {
		videoPayloads = append(videoPayloads, strconv.Itoa(codec.ID))
	}
	lines := []string{
		"v=0",
		"o=- 1 2 IN IP4 0.0.0.0",
		"s=-",
		"t=0 0",
		"a=group:BUNDLE 0",
		"a=ice-lite",
		"m=video " + strconv.Itoa(port) + " RTP/SAVPF " + strings.Join(videoPayloads, " "),
		"c=" + address,
		"a=mid:0",
		"a=ice-ufrag:" + response.Transport.Ufrag,
		"a=ice-pwd:" + response.Transport.Password,
		"a=fingerprint:" + response.Transport.Fingerprints[0].Hash + " " + response.Transport.Fingerprints[0].Fingerprint,
		"a=setup:active",
	}
	for _, candidate := range response.Transport.Candidates {
		if net.ParseIP(candidate.IP) == nil {
			continue
		}
		lines = append(lines, strings.Join([]string{
			"a=candidate:" + candidate.Foundation, candidate.Component, candidate.Protocol, candidate.Priority,
			candidate.IP, candidate.Port, "typ", candidate.Type, "generation", candidate.Generation,
		}, " "))
	}
	for _, codec := range videoCodecs {
		lines = append(lines, fmt.Sprintf("a=rtpmap:%d %s/%d", codec.ID, codec.Name, codec.ClockRate))
		if len(codec.Parameters) > 0 {
			parameters := make([]string, 0, len(codec.Parameters))
			for key, value := range codec.Parameters {
				parameters = append(parameters, key+"="+value)
			}
			lines = append(lines, fmt.Sprintf("a=fmtp:%d %s", codec.ID, strings.Join(parameters, ";")))
		}
		for _, fb := range codec.FeedbackTypes {
			line := fmt.Sprintf("a=rtcp-fb:%d %s", codec.ID, fb.Type)
			if fb.Subtype != "" {
				line += " " + fb.Subtype
			}
			lines = append(lines, line)
		}
	}
	seen := map[int]bool{}
	for _, extension := range response.Video.RTPExtensions {
		if extension.ID > 0 && !seen[extension.ID] {
			seen[extension.ID] = true
			lines = append(lines, fmt.Sprintf("a=extmap:%d %s", extension.ID, extension.URI))
		}
	}
	lines = append(lines, "a=rtcp-mux", "a=sendrecv", "")
	return strings.Join(lines, "\r\n"), nil
}

func offeredVideoCodecs(description *media) ([]payloadType, error) {
	var vp8 *payloadType
	for _, payload := range description.PayloadTypes {
		if strings.EqualFold(payload.Name, "VP8") && payload.ID == videoPayloadType {
			codec := payload
			vp8 = &codec
			break
		}
	}
	if vp8 == nil {
		return nil, errors.New("Telegram presentation did not negotiate the offered VP8 codec")
	}
	codecs := []payloadType{*vp8}
	for _, payload := range description.PayloadTypes {
		if !strings.EqualFold(payload.Name, "rtx") || payload.ID != videoRTXType {
			continue
		}
		if payload.Parameters["apt"] == strconv.Itoa(videoPayloadType) {
			codecs = append(codecs, payload)
			break
		}
	}
	return codecs, nil
}

func remoteAddress(candidates []candidate) string {
	for _, candidate := range candidates {
		if ip := net.ParseIP(candidate.IP); ip != nil {
			if ip.To4() != nil {
				return "IN IP4 " + ip.String()
			}
			return "IN IP6 " + ip.String()
		}
	}
	return "IN IP4 0.0.0.0"
}

func remotePort(candidates []candidate) (int, bool) {
	for _, candidate := range candidates {
		if net.ParseIP(candidate.IP) == nil {
			continue
		}
		port, err := strconv.Atoi(candidate.Port)
		if err == nil && port > 0 {
			return port, true
		}
	}
	return 0, false
}

func streamRTP(ctx context.Context, ffmpegPath, sourceURL string, offset time.Duration, track *webrtc.TrackLocalStaticRTP) error {
	if strings.TrimSpace(ffmpegPath) == "" {
		ffmpegPath = "ffmpeg"
	}
	streamCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	packetConn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("open local video RTP socket: %w", err)
	}
	defer packetConn.Close()
	port := packetConn.LocalAddr().(*net.UDPAddr).Port

	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if offset > 0 {
		args = append(args, "-ss", strconv.FormatFloat(offset.Seconds(), 'f', 3, 64))
	}
	args = append(args,
		"-re", "-i", sourceURL, "-an", "-sn", "-dn",
		"-vf", "fps=25,scale=640:360:force_original_aspect_ratio=decrease,pad=640:360:(ow-iw)/2:(oh-ih)/2",
		"-c:v", "libvpx", "-deadline", "realtime", "-cpu-used", "8",
		"-b:v", "800k", "-g", "50", "-payload_type", strconv.Itoa(videoPayloadType),
		"-f", "rtp", fmt.Sprintf("rtp://127.0.0.1:%d?pkt_size=1200", port),
	)
	cmd := exec.CommandContext(streamCtx, ffmpegPath, args...)
	var stderr limitedBuffer
	stderr.limit = 8 << 10
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg video encoder: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	buffer := make([]byte, 1500)
	for {
		_ = packetConn.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, _, readErr := packetConn.ReadFrom(buffer)
		if readErr != nil {
			if timeout, ok := readErr.(net.Error); ok && timeout.Timeout() {
				select {
				case processErr := <-done:
					if processErr != nil {
						return fmt.Errorf("ffmpeg video encoder: %w (%s)", processErr, strings.TrimSpace(strings.ReplaceAll(stderr.String(), sourceURL, "[source]")))
					}
					return nil
				case <-ctx.Done():
					return ctx.Err()
				default:
					continue
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("read ffmpeg video RTP: %w", readErr)
		}
		packet := &rtp.Packet{}
		if err := packet.Unmarshal(buffer[:n]); err != nil {
			return fmt.Errorf("decode ffmpeg video RTP packet: %w", err)
		}
		if err := track.WriteRTP(packet); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("send video RTP packet: %w", err)
		}
	}
}

type limitedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len() < b.limit {
		_, _ = b.Buffer.Write(p[:min(len(p), b.limit-b.Len())])
	}
	return n, nil
}
