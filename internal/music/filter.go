// Yash Go Music Bot
// File: internal/music/filter.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package music

import "strings"

// Filter is an ffmpeg audio effect preset.
type Filter string

const (
	FilterOff       Filter = "off"
	FilterBassboost Filter = "bassboost"
	FilterNightcore Filter = "nightcore"
	FilterVaporwave Filter = "vaporwave"
	Filter8D        Filter = "8d"
)

// FilterList returns every supported filter in display order.
func FilterList() []Filter {
	return []Filter{FilterOff, FilterBassboost, FilterNightcore, FilterVaporwave, Filter8D}
}

// ParseFilter maps user input to a filter preset.
func ParseFilter(raw string) (Filter, bool) {
	f := Filter(strings.ToLower(strings.TrimSpace(raw)))
	for _, candidate := range FilterList() {
		if f == candidate {
			return f, true
		}
	}
	if f == "" {
		return FilterOff, true
	}
	return FilterOff, false
}

// Chain returns the ffmpeg audio filters for this preset.
func (f Filter) Chain() []string {
	switch f {
	case FilterBassboost:
		return []string{"bass=g=12:f=110:w=0.6", "dynaudnorm=f=200:g=5"}
	case FilterNightcore:
		return []string{"asetrate=48000*1.25", "aresample=48000", "atempo=1.05"}
	case FilterVaporwave:
		return []string{"asetrate=48000*0.8", "aresample=48000", "atempo=0.95"}
	case Filter8D:
		return []string{"apulsator=hz=0.08:amount=1"}
	default:
		return nil
	}
}

// Label is the human readable name used in embeds.
func (f Filter) Label() string {
	switch f {
	case FilterBassboost:
		return "Bassboost"
	case FilterNightcore:
		return "Nightcore"
	case FilterVaporwave:
		return "Vaporwave"
	case Filter8D:
		return "8D Audio"
	default:
		return "Off"
	}
}
