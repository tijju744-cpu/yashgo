// Yash Go Music Bot
// File: internal/presentation/publisher_test.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package presentation

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pion/webrtc/v4"
)

func TestMakeJoinPayloadIncludesPresentationSources(t *testing.T) {
	sdp := strings.Join([]string{
		"v=0",
		"a=ice-ufrag:localUfrag",
		"a=ice-pwd:localPassword",
		"a=fingerprint:sha-256 AA:BB:CC",
		"m=video 9 UDP/TLS/RTP/SAVPF 100 101",
		"a=ssrc-group:FID 2222 3333",
		"a=ssrc:2222 cname:video",
		"a=ssrc:3333 cname:video",
		"",
	}, "\r\n")

	payload, err := makeJoinPayload(sdp)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload.SSRCGroups) != 1 || payload.SSRCGroups[0].Semantics != "FID" {
		t.Fatalf("unexpected video source groups: %#v", payload.SSRCGroups)
	}
	if got := payload.SSRCGroups[0].Sources; len(got) != 2 || got[0] != 2222 || got[1] != 3333 {
		t.Fatalf("video sources = %v, want [2222 3333]", got)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"ssrc-groups"`) {
		t.Fatalf("join payload lacks ssrc-groups: %s", encoded)
	}
	if strings.Contains(string(encoded), `"ssrc":`) {
		t.Fatalf("presentation payload should not declare a separate audio SSRC: %s", encoded)
	}
}

func TestMakeAnswerSDPUsesPresentationVideoParameters(t *testing.T) {
	raw := `{
		"transport": {
			"ufrag": "remoteUfrag",
			"pwd": "remotePassword",
			"fingerprints": [{"hash": "sha-256", "fingerprint": "DD:EE:FF"}],
			"candidates": [{
				"foundation": "1", "component": "1", "protocol": "udp",
				"priority": "100", "ip": "192.0.2.1", "port": "9000",
				"type": "host", "generation": "0"
			}]
		},
		"video": {
			"payload-types": [
				{"id": 100, "name": "VP8", "clockrate": 90000},
				{"id": 101, "name": "rtx", "clockrate": 90000, "parameters": {"apt": "100"}},
				{"id": 102, "name": "VP9", "clockrate": 90000}
			],
			"rtp-hdrexts": [{"id": 2, "uri": "urn:abs-send-time"}]
		}
	}`

	answer, err := makeAnswerSDP(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"a=group:BUNDLE 0",
		"a=mid:0",
		"m=video 9000 RTP/SAVPF 100 101",
		"a=rtpmap:100 VP8/90000",
		"a=fmtp:101 apt=100",
		"a=ice-ufrag:remoteUfrag",
	} {
		if !strings.Contains(answer, expected) {
			t.Errorf("answer SDP missing %q:\n%s", expected, answer)
		}
	}
	if strings.Contains(answer, "rtpmap:102") {
		t.Errorf("answer SDP includes a codec the local offer did not support:\n%s", answer)
	}
}

func TestMakeAnswerSDPRejectsMissingVideoCodec(t *testing.T) {
	raw := `{
		"transport": {
			"ufrag": "remoteUfrag", "pwd": "remotePassword",
			"fingerprints": [{"hash": "sha-256", "fingerprint": "DD:EE:FF"}],
			"candidates": [{"ip": "192.0.2.1", "port": "9000"}]
		}
	}`
	if _, err := makeAnswerSDP(raw); err == nil {
		t.Fatal("expected an error when Telegram response has no video codec")
	}
}

func TestLocalPresentationOfferContainsJoinSources(t *testing.T) {
	pc, _, err := newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	local := pc.LocalDescription()
	if local == nil {
		t.Fatal("local presentation offer is missing")
	}
	payload, err := makeJoinPayload(local.SDP)
	if err != nil {
		t.Fatal(err)
	}
	if len(payload.SSRCGroups) != 1 {
		t.Fatalf("local offer did not expose required media sources: %#v", payload)
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"ssrc":`) {
		t.Fatalf("local presentation payload declares an audio SSRC: %s", encoded)
	}
}

func TestPresentationAnswerAppliesToLocalOffer(t *testing.T) {
	pc, _, err := newPeerConnection()
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		t.Fatal(err)
	}
	answer, err := makeAnswerSDP(`{
		"transport": {
			"ufrag": "remoteUfrag", "pwd": "remotePassword",
			"fingerprints": [{"hash": "sha-256", "fingerprint": "DD:EE:FF"}],
			"candidates": [{"foundation":"1","component":"1","protocol":"udp","priority":"100","ip":"192.0.2.1","port":"9000","type":"host","generation":"0"}]
		},
		"video": {
			"payload-types": [
				{"id":100,"name":"VP8","clockrate":90000},
				{"id":101,"name":"rtx","clockrate":90000,"parameters":{"apt":"100"}},
				{"id":102,"name":"VP9","clockrate":90000}
			]
		}
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answer}); err != nil {
		t.Fatalf("apply generated presentation answer: %v\nanswer:\n%s\noffer:\n%s", err, answer, offer.SDP)
	}
}
