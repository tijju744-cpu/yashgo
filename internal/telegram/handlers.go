// Yash Go Music Bot
// File: internal/telegram/handlers.go
// Created by Yash
// Copyright (c) 2026 Yash
// GitHub: https://github.com/yashcodex121/yash-go-bot
// SPDX-License-Identifier: MIT

package telegram

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/gotd/td/tg"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
)

// dispatch routes a parsed command to its handler.
func (b *Bot) dispatch(c *cmdCtx, name, args string) {
	switch name {
	case "ping":
		b.cmdPing(c)
	case "start":
		if strings.EqualFold(args, "help") && !isGroupPeer(c.peer) {
			b.cmdHelp(c)
		} else {
			b.cmdStart(c)
		}
	case "help", "h", "commands":
		b.cmdHelp(c)
	case "play", "p", "song":
		b.cmdPlay(c, args)
	case "vplay", "videoplay":
		b.cmdVPlay(c, args)
	case "playforce", "forceplay":
		b.cmdPlayForce(c, args)
	case "vplayforce", "fvplay":
		b.cmdVPlayForce(c, args)
	case "channelplay", "channel":
		b.cmdChannelPlay(c, args)
	case "autoplay":
		b.cmdAutoplay(c, args)
	case "mood":
		b.cmdMood(c, args)
	case "lofi", "chill", "radio":
		b.cmdLofi(c, args)
	case "search", "find":
		b.cmdSearch(c, args)
	case "pause":
		b.cmdPause(c)
	case "resume", "unpause", "r":
		b.cmdResume(c)
	case "skip", "next", "s":
		b.cmdSkip(c, args)
	case "stop":
		b.cmdStop(c)
	case "queue", "q":
		b.cmdQueue(c, args)
	case "nowplaying", "np", "current":
		b.cmdNowPlaying(c)
	case "loop", "repeat":
		b.cmdLoop(c, args)
	case "shuffle":
		b.cmdShuffle(c)
	case "volume", "vol":
		b.cmdVolume(c, args)
	case "seek", "jump":
		b.cmdSeek(c, args)
	case "seekback", "rewind", "back":
		b.cmdSeekBack(c, args)
	case "remove", "rm":
		b.cmdRemove(c, args)
	case "move":
		b.cmdMove(c, args)
	case "clear":
		b.cmdClear(c)
	case "filter", "filters", "fx":
		b.cmdFilter(c, args)
	case "join", "vjoin":
		b.cmdJoin(c)
	case "leave", "vleave", "disconnect":
		b.cmdLeave(c)
	case "247", "24/7", "stay":
		b.cmdStay(c, args)
	case "auth", "authorize":
		b.cmdAuth(c, args)
	case "unauth", "unauthorize":
		b.cmdUnauth(c, args)
	case "authusers":
		b.cmdAuthUsers(c)
	case "lang", "language":
		b.cmdLang(c, args)
	case "reload", "refresh":
		b.cmdReload(c)
	case "admin", "admins":
		b.cmdAdmin(c, args)
	case "addcookies":
		b.cmdAddCookies(c)
	case "setlog":
		b.cmdSetLog(c, args)
	case "owner":
		b.cmdOwner(c)
	case "sudolist":
		b.cmdSudo(c, "list", args)
	case "addsudo":
		b.cmdSudo(c, "add", args)
	case "rmsudo":
		b.cmdSudo(c, "remove", args)
	case "sudo":
		b.cmdSudo(c, "", args)
	case "broadcast":
		b.cmdBroadcast(c, args)
	case "restart":
		b.cmdRestart(c)
	case "speedtest":
		b.cmdSpeedtest(c)
	case "ac":
		b.cmdActiveCalls(c)
	case "log":
		b.cmdOwnerLog(c, args)
	case "stats", "status":
		b.cmdStats(c)
	case "id":
		b.cmdID(c)
	}
}

func (b *Bot) cmdPing(c *cmdCtx) {
	ping := "unavailable"
	api := b.commandAPI()
	if api == nil {
		api = b.assistantAPIClient()
	}
	if api == nil && (!b.hasBot() || b.apiSender == nil) {
		b.log.Warn("could not measure Telegram ping", "err", "no Telegram API client")
	} else {
		pingCtx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
		start := time.Now()
		var err error
		if b.hasBot() && b.apiSender != nil {
			err = b.apiSender.call(pingCtx, "getMe", map[string]any{}, nil)
		} else {
			_, err = api.UsersGetUsers(pingCtx, []tg.InputUserClass{&tg.InputUserSelf{}})
		}
		cancel()
		if err != nil {
			b.log.Warn("could not measure Telegram ping", "err", err)
		} else {
			ping = fmt.Sprintf("%.3fms", float64(time.Since(start).Microseconds())/1000)
		}
	}

	uptime := "unknown"
	if started := b.startedAt.Load(); started != 0 {
		uptime = time.Since(time.Unix(started, 0)).Round(time.Second).String()
	}
	ram, cpuUsage, diskUsage := b.pingSystemStats(c.ctx)
	text := fmt.Sprintf(
		"• <b>PING :</b> <code>%s</code>\n\n"+
			"<u>Testing STATISTICS :</u>\n\n"+
			"• <b>UPTIME :</b> %s\n"+
			"• <b>RAM USAGE :</b> %s\n"+
			"• <b>CPU USAGE :</b> %s\n"+
			"• <b>DISK USAGE :</b> %s",
		ping, uptime, ram, cpuUsage, diskUsage,
	)
	if err := b.sendStyled(c.ctx, c.peer, c.replyTo, text, b.pingMarkup(), b.pingMarkupJSON()); err != nil {
		b.log.Warn("could not send ping card", "err", err)
		b.say(c, fmt.Sprintf("Ping: %s\nUptime: %s\nRAM: %s\nCPU: %s\nDisk: %s",
			ping, uptime, ram, cpuUsage, diskUsage))
	}
}

func (b *Bot) pingSystemStats(ctx context.Context) (ram, cpuUsage, diskUsage string) {
	ram, cpuUsage, diskUsage = "unavailable", "unavailable", "unavailable"

	if usage, err := mem.VirtualMemoryWithContext(ctx); err != nil {
		b.log.Warn("could not read RAM usage for ping", "err", err)
	} else {
		ram = fmt.Sprintf("%.1f%%", usage.UsedPercent)
	}

	cpuPercent, err := cpu.PercentWithContext(ctx, 100*time.Millisecond, false)
	if err != nil {
		b.log.Warn("could not read CPU usage for ping", "err", err)
	} else if len(cpuPercent) > 0 {
		cpuUsage = fmt.Sprintf("%.1f%%", cpuPercent[0])
	}

	dir, err := os.Getwd()
	if err != nil {
		b.log.Warn("could not determine disk for ping statistics", "err", err)
		return
	}
	usage, err := disk.UsageWithContext(ctx, dir)
	if err != nil {
		b.log.Warn("could not read disk usage for ping", "path", dir, "err", err)
	} else {
		diskUsage = fmt.Sprintf("%.1f%%", usage.UsedPercent)
	}
	return
}

func (b *Bot) pingMarkupJSON() map[string]any {
	_, _, support := b.startLinks()
	return map[string]any{
		"inline_keyboard": [][]map[string]any{
			{{"text": supportButtonText, "url": support}},
		},
	}
}

func (b *Bot) pingMarkup() tg.ReplyMarkupClass {
	_, _, support := b.startLinks()
	return &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{
			{Text: styledBotText(supportButtonText), Type: &tg.InlineButtonTypeURL{URL: support}},
		}},
	}}
}
