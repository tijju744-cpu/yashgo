package telegram

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/tg"

	"gomusicbot/internal/music"
	"gomusicbot/internal/store"
)

// dispatch routes a parsed command to its handler.
func (b *Bot) dispatch(c *cmdCtx, name, args string) {
	switch name {
	case "start":
		b.cmdStart(c)
	case "help", "h", "commands":
		b.cmdHelp(c)
	case "play", "p", "song":
		b.cmdPlay(c, args)
	case "vplay", "videoplay":
		b.cmdPlay(c, args)
	case "playforce", "vplayforce", "forceplay", "fvplay":
		b.cmdPlayForce(c, args)
	case "channelplay", "channel":
		b.cmdChannelPlay(c, args)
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
	case "setlog":
		b.cmdSetLog(c, args)
	case "stats", "status":
		b.cmdStats(c)
	case "id":
		b.cmdID(c)
	}
}

func (b *Bot) cmdHelp(c *cmdCtx) {
	if err := b.sendStyled(c.ctx, c.peer, 0, b.helpText(), b.helpMarkup(), b.helpMarkupJSON()); err != nil {
		b.log.Debug("could not send help card", "err", err)
		b.say(c, b.helpText())
	}
}

// adminHelpText lists the admin-only commands inside a quote block.
func (b *Bot) adminHelpText() string {
	p := b.cfg.Prefix
	lines := []string{
		p + "pause — ᴩᴀᴜsᴇ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ ᴩʟᴀʏɪɴɢ sᴛʀᴇᴀᴍ.",
		p + "resume — ʀᴇsᴜᴍᴇ ᴛʜᴇ ᴩᴀᴜsᴇᴅ sᴛʀᴇᴀᴍ.",
		p + "skip — sᴋɪᴩ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ sᴛʀᴇᴀᴍ ᴀɴᴅ ᴩʟᴀʏ ɴᴇxᴛ ᴛʀᴀᴄᴋ.",
		p + "stop — ᴄʟᴇᴀʀ ᴛʜᴇ ǫᴜᴇᴜᴇ ᴀɴᴅ ᴇɴᴅ sᴛʀᴇᴀᴍ.",
		p + "queue [page] — sʜᴏᴡ ᴛʜᴇ ǫᴜᴇᴜᴇᴅ ᴛʀᴀᴄᴋs ʟɪsᴛ.",
		p + "loop [enable/disable] — ʟᴏᴏᴩ ᴛʜᴇ ᴄᴜʀʀᴇɴᴛ sᴛʀᴇᴀᴍ.",
		p + "shuffle — sʜᴜꜰꜰʟᴇ ᴛʜᴇ ǫᴜᴇᴜᴇᴅ ᴛʀᴀᴄᴋs.",
		p + "seek [secs] — sᴇᴇᴋ sᴛʀᴇᴀᴍ ᴛᴏ ɢɪᴠᴇɴ ᴅᴜʀᴀᴛɪᴏɴ.",
		p + "seekback [secs] — ʙᴀᴄᴋᴡᴀʀᴅ sᴇᴇᴋ ᴛʜᴇ sᴛʀᴇᴀᴍ.",
		p + "reload — ʀᴇꜰʀᴇsʜ ᴀᴅᴍɪɴ ᴄᴀᴄʜᴇ.",
		p + "admin play [on/off] — only group admins can start playback when on.",
	}
	lines = append(lines, p+"setlog on|off — log playback events in this chat")
	return helpCard("ADMIN", lines) + "\n\n▸ Group admins only."
}

// helpText is the entry card: every command group lives behind its own button.
func (b *Bot) helpText() string {
	return "✦ <b>HELP &amp; COMMANDS</b>\n\n<blockquote>" +
		"SELECT A CATEGORY BELOW TO VIEW AVAILABLE COMMANDS.\n\n" +
		"◎ ALL COMMANDS USE THE " + b.cfg.Prefix + " PREFIX.</blockquote>"
}

// helpSection returns the command card of one category.
func (b *Bot) helpSection(category string) (string, bool) {
	switch category {
	case "general":
		return b.generalHelpText(), true
	case "play":
		return b.playHelpText(), true
	case "queue":
		return b.queueHelpText(), true
	case "admin":
		return b.adminHelpText(), true
	case "audio":
		return b.audioHelpText(), true
	case "voice":
		return b.voiceHelpText(), true
	case "auth":
		return b.authHelpText(), true
	case "lang":
		return b.langHelpText(), true
	}
	return "", false
}

// htmlEscaper keeps placeholders like <song/link> from being parsed as tags.
var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// helpCard renders one category card: a header plus its commands in a quote.
func helpCard(title string, lines []string) string {
	escaped := make([]string, len(lines))
	for i, line := range lines {
		escaped[i] = htmlEscaper.Replace(line)
	}
	return "✦ <b>" + title + "</b>\n\n<blockquote>" + strings.Join(escaped, "\n") + "</blockquote>"
}

// authHelpText documents the auth list commands.
func (b *Bot) authHelpText() string {
	p := b.cfg.Prefix
	return "✦ <b>AUTH</b>\n\n<blockquote>➻ ᴀᴜᴛʜ ᴜsᴇʀs ᴄᴀɴ ᴜsᴇ ᴀᴅᴍɪɴ ʀɪɢʜᴛs ᴡɪᴛʜᴏᴜᴛ ᴀᴅᴍɪɴ ʀɪɢʜᴛs ɪɴ ᴛʜᴇ ɢʀᴏᴜᴩ.</blockquote>\n\n<blockquote>" +
		strings.Join([]string{
			htmlEscaper.Replace(p + "auth [user] — ᴀᴅᴅ ᴀ ᴜsᴇʀ ᴛᴏ ᴀᴜᴛʜ ʟɪsᴛ."),
			htmlEscaper.Replace(p + "unauth [user] — ʀᴇᴍᴏᴠᴇ ᴀ ᴜsᴇʀ ꜰʀᴏᴍ ᴀᴜᴛʜ ʟɪsᴛ."),
			htmlEscaper.Replace(p + "authusers — sʜᴏᴡ ᴛʜᴇ ʟɪsᴛ ᴏꜰ ᴀᴜᴛʜ ᴜsᴇʀs ᴏꜰ ᴛʜᴇ ɢʀᴏᴜᴩ."),
		}, "\n") + "</blockquote>"
}

// langHelpText documents the language command.
func (b *Bot) langHelpText() string {
	p := b.cfg.Prefix
	return "✦ <b>LANG</b>\n\n<blockquote>» ᴄʜᴀɴɢᴇ ᴛʜᴇ ʙᴏᴛ ʟᴀɴɢᴜᴀɢᴇ ꜰᴏʀ ᴛʜɪs ɢʀᴏᴜᴩ.</blockquote>\n\n<blockquote>" +
		htmlEscaper.Replace(p+"lang — ᴄʜᴀɴɢᴇ ᴛʜᴇ ʟᴀɴɢᴜᴀɢᴇ ꜰᴏʀ ᴛʜɪs ᴄʜᴀᴛ.") + "</blockquote>"
}

func (b *Bot) generalHelpText() string {
	p := b.cfg.Prefix
	return helpCard("GENERAL", []string{
		p + "help — this command menu",
		p + "nowplaying — current track and progress",
		p + "id — show chat and user ids",
		p + "stats — bot statistics",
	})
}

func (b *Bot) playHelpText() string {
	p := b.cfg.Prefix
	lines := []string{
		"<u>⚙️ PLAY COMMANDS :</u>",
		"",
		"v : STANDS FOR VIDEO PLAY.",
		"force : STANDS FOR FORCE PLAY.",
		"",
		p + "play OR " + p + "vplay : STREAM THE REQUESTED TRACK.",
		"",
		p + "playforce OR " + p + "vplayforce : FORCE PLAY STOPPING CURRENT STREAM.",
		"",
		p + "fvplay [SONG / URL / REPLY] : FORCE PLAY VIDEO STOPPING CURRENT STREAM.",
		"",
		"<u>⚙️ CHANNEL PLAY COMMANDS :</u>",
		"",
		p + "channelplay [ID/DISABLE] : CONNECT CHANNEL TO GROUP AND STREAM.",
		"",
		"Example: " + p + "play Blinding Lights",
	}
	body := "<blockquote>" + strings.Join(lines, "\n") + "</blockquote>"
	return body
}

func (b *Bot) queueHelpText() string {
	p := b.cfg.Prefix
	return helpCard("QUEUE", []string{
		p + "queue [page] — show the queued tracks list",
		p + "remove <pos> — remove a queued track",
		p + "move <from> <to> — reorder the queue",
		p + "shuffle — shuffle the queued tracks",
		p + "loop [enable/disable] — loop the current stream",
		p + "clear — empty the queue",
	})
}

func (b *Bot) audioHelpText() string {
	p := b.cfg.Prefix
	return helpCard("AUDIO", []string{
		p + "volume [0-200] — show or set the volume",
		p + "filter off|bassboost|nightcore|vaporwave|8d",
	})
}

func (b *Bot) voiceHelpText() string {
	p := b.cfg.Prefix
	return helpCard("VOICE", []string{
		p + "join — join the current voice chat",
		p + "leave — leave the voice chat",
		p + "247 on|off — stay in the voice chat when idle",
	})
}

func (b *Bot) cmdPlay(c *cmdCtx, args string) {
	if args == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"play <song name or YouTube/SoundCloud link>")
		return
	}
	if !b.adminPlayAllowed(c) {
		return
	}

	b.say(c, "🔎 Searching: "+args)

	// Join the voice chat while the search runs so playback can start at once.
	type prep struct {
		p       *music.Player
		created bool
		err     error
	}
	prepCh := make(chan prep, 1)
	go func() {
		p, created, err := b.ensurePlayer(c)
		prepCh <- prep{p: p, created: created, err: err}
	}()

	resolveCtx, cancel := context.WithTimeout(c.ctx, 90*time.Second)
	defer cancel()
	infos, err := b.yt.Resolve(resolveCtx, args, b.cfg.SearchResults)
	if err != nil {
		b.say(c, "❌ Could not resolve: "+err.Error())
		return
	}

	tracks := make([]music.Track, 0, len(infos))
	for _, info := range infos {
		tracks = append(tracks, music.Track{
			Title:         info.Title,
			URL:           info.WebpageURL,
			Duration:      info.Duration,
			Uploader:      info.Uploader,
			Thumbnail:     info.Thumbnail,
			Live:          info.Live,
			RequesterID:   c.userID,
			RequesterName: c.userName,
		})
	}

	joined := <-prepCh
	if joined.err != nil {
		b.say(c, "❌ "+joined.err.Error())
		return
	}
	p, created := joined.p, joined.created

	added, err := p.Enqueue(tracks)
	if err != nil {
		b.say(c, fmt.Sprintf("⚠️ Queue is full (%d tracks). %d tracks added.", b.cfg.MaxQueueSize, added))
		return
	}
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
	}

	switch {
	case added == 1:
		t := tracks[0]
		b.say(c, fmt.Sprintf("➕ Added to queue: %s [%s]", t.Title, trackDuration(t)))
	case added > 1:
		b.say(c, fmt.Sprintf("➕ %d tracks added to the queue (playlist).", added))
	}
}

// cmdLofi starts a lofi radio stream (24/7 live) or a "lofi <mood>" search.
func (b *Bot) cmdLofi(c *cmdCtx, args string) {
	if !b.adminPlayAllowed(c) {
		return
	}
	target := b.cfg.LofiURL
	label := "lofi radio (24/7)"
	if mood := strings.TrimSpace(args); mood != "" {
		target = "lofi " + mood
		label = "lofi: " + mood
	}
	b.say(c, "🎧 Lofi mode on — loading "+label+"…")

	ctx, cancel := context.WithTimeout(c.ctx, 120*time.Second)
	defer cancel()
	infos, err := b.yt.Resolve(ctx, target, 1)
	if err != nil {
		b.say(c, "❌ Lofi load failed: "+err.Error())
		return
	}
	if len(infos) == 0 {
		b.say(c, "❌ No lofi stream found.")
		return
	}
	info := infos[0]

	p, created, err := b.ensurePlayer(c)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	track := music.Track{
		Title:         info.Title,
		URL:           info.WebpageURL,
		Duration:      info.Duration,
		Uploader:      info.Uploader,
		Thumbnail:     info.Thumbnail,
		Live:          info.Live,
		RequesterID:   c.userID,
		RequesterName: c.userName,
	}
	if _, err := p.Enqueue([]music.Track{track}); err != nil {
		b.say(c, "⚠️ "+err.Error())
		return
	}
	// A lofi radio loops forever instead of ending with one track.
	p.SetLoop(music.LoopTrack)
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
	}
}

func (b *Bot) cmdSearch(c *cmdCtx, args string) {
	if args == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"search <query>")
		return
	}
	ctx, cancel := context.WithTimeout(c.ctx, 60*time.Second)
	defer cancel()
	infos, err := b.yt.Search(ctx, args, b.cfg.SearchResults)
	if err != nil {
		b.say(c, "❌ Search fail: "+err.Error())
		return
	}
	lines := []string{"🔎 Results for: " + args}
	for i, info := range infos {
		lines = append(lines, formatTrackLine(i+1, info.Title, music.FormatDuration(info.Duration)))
	}
	lines = append(lines, "", "To play: "+b.cfg.Prefix+"play <exact title or link>")
	b.say(c, strings.Join(lines, "\n"))
}

// requireAdmin gates admin-only commands to group admins.
func (b *Bot) requireAdmin(c *cmdCtx) bool {
	if b.isAdmin(c) {
		return true
	}
	b.say(c, "🚫 This command is for chat admins only.")
	return false
}

// adminPlayAllowed enforces the per-chat "/admin play on" switch.
func (b *Bot) adminPlayAllowed(c *cmdCtx) bool {
	if !b.store.Get(c.chatID).PlayAdminOnly || b.isAdmin(c) {
		return true
	}
	b.say(c, "🚫 Admin-only mode is on — only group admins can start playback.")
	return false
}

func (b *Bot) cmdPause(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.Pause() {
		b.say(c, "⏸ Paused")
		return
	}
	b.say(c, "ℹ️ Already paused or nothing is playing.")
}

func (b *Bot) cmdResume(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.Resume() {
		b.say(c, "▶️ Resumed")
		return
	}
	b.say(c, "ℹ️ Playback is not paused.")
}

func (b *Bot) cmdSkip(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	count := 1
	if args != "" {
		if v, err := strconv.Atoi(args); err == nil && v > 0 {
			count = v
		}
	}
	removed, err := p.Skip(count)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	msg := "⏭ Skipped"
	if removed > 0 {
		msg += fmt.Sprintf(" (+%d queued tracks)", removed)
	}
	b.say(c, msg)
}

// cmdStop stops playback, clears the queue and makes the assistant leave the
// voice chat right away.
func (b *Bot) cmdStop(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.manager.Get(c.chatID)
	if p == nil || p.Closed() {
		b.say(c, "ℹ️ Nothing was playing.")
		return
	}
	cleared, err := p.Stop()
	if err != nil {
		cleared = 0
	}
	b.manager.Leave(c.chatID, "stop command")
	b.say(c, fmt.Sprintf("⏹ Stopped — %d queued tracks cleared, assistant left the voice chat.", cleared))
	b.audit(c.chatID, "⏹ /stop — playback stopped, assistant left the voice chat")
}

func (b *Bot) cmdQueue(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	items := p.QueueSnapshot()
	if len(items) == 0 {
		if current, ok := p.Current(); ok {
			b.say(c, "📜 Queue is empty.\n▶️ Now playing: "+current.Title)
			return
		}
		b.say(c, "📜 Queue is empty.")
		return
	}

	const perPage = 10
	page := 1
	if args != "" {
		if v, err := strconv.Atoi(args); err == nil && v > 0 {
			page = v
		}
	}
	pages := (len(items) + perPage - 1) / perPage
	if page > pages {
		page = pages
	}
	start := (page - 1) * perPage
	end := start + perPage
	if end > len(items) {
		end = len(items)
	}

	var total time.Duration
	for _, item := range items {
		total += item.Duration
	}

	lines := []string{fmt.Sprintf("📜 Queue — %d tracks (total %s)", len(items), music.FormatDuration(total))}
	if current, ok := p.Current(); ok {
		lines = append(lines, "▶️ Now: "+current.Title)
	}
	lines = append(lines, "")
	for i := start; i < end; i++ {
		item := items[i]
		lines = append(lines, formatTrackLine(i+1, item.Title, trackDuration(item)))
	}
	if pages > 1 {
		lines = append(lines, "", fmt.Sprintf("Page %d/%d — next: %squeue %d", page, pages, b.cfg.Prefix, page+1))
	}
	b.say(c, strings.Join(lines, "\n"))
}

func (b *Bot) cmdNowPlaying(c *cmdCtx) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	t, ok := p.Current()
	if !ok {
		b.say(c, "ℹ️ Nothing is playing right now.")
		return
	}
	pos := p.Position()
	duration := trackDuration(t)
	state := "▶️ Playing"
	if p.Paused() {
		state = "⏸ Paused"
	}
	lines := []string{
		state + ": " + t.Title,
		fmt.Sprintf("%s / %s", music.FormatDuration(pos), duration),
		progressBar(pos, t.Duration),
		fmt.Sprintf("🔊 %d%%  •  🔁 %s  •  🎛 %s", p.Volume(), p.Loop(), p.Filter().Label()),
		fmt.Sprintf("📜 Queue: %d", p.QueueLength()),
	}
	if t.RequesterName != "" {
		lines = append(lines, "🙋 "+t.RequesterName)
	}
	b.say(c, strings.Join(lines, "\n"))
}

func (b *Bot) cmdLoop(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, "🔁 Current loop mode: "+p.Loop().String()+
			"\nUsage: "+b.cfg.Prefix+"loop enable|disable")
		return
	}
	arg := strings.ToLower(strings.TrimSpace(args))
	switch arg {
	case "enable", "enabled", "on", "true", "1":
		arg = "track"
	case "disable", "disabled", "off", "false", "0":
		arg = "off"
	}
	mode, ok := music.ParseLoopMode(arg)
	if !ok {
		b.say(c, "❌ Valid modes: off, track, queue")
		return
	}
	p.SetLoop(mode)
	_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.Loop = mode.String() })
	b.say(c, "🔁 Loop mode: "+mode.String())
}

func (b *Bot) cmdShuffle(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if p.QueueLength() < 2 {
		b.say(c, "ℹ️ Shuffle needs at least 2 tracks in the queue.")
		return
	}
	p.Shuffle()
	b.say(c, "🔀 Queue shuffled.")
}

func (b *Bot) cmdVolume(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, fmt.Sprintf("🔊 Volume: %d%%", p.Volume()))
		return
	}
	v, err := strconv.Atoi(strings.TrimSuffix(args, "%"))
	if err != nil || v < 0 || v > 200 {
		b.say(c, "❌ Volume must be a number between 0 and 200: "+b.cfg.Prefix+"volume 80")
		return
	}
	if err := p.SetVolume(v); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.Volume = v })
	b.say(c, fmt.Sprintf("🔊 Volume set to %d%%", v))
}

func (b *Bot) cmdSeek(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"seek 1:30")
		return
	}
	d, err := parseTimestamp(args)
	if err != nil {
		b.say(c, "❌ Give time as mm:ss or seconds, e.g. 1:30")
		return
	}
	if err := p.Seek(d); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, "⏩ Seeked to "+music.FormatDuration(d))
}

// cmdPlayForce drops the current stream and queue, then plays the request.
func (b *Bot) cmdPlayForce(c *cmdCtx, args string) {
	if strings.TrimSpace(args) == "" {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"playforce <song name or link>")
		return
	}
	if p := b.manager.Get(c.chatID); p != nil && !p.Closed() {
		_, _ = p.Stop()
		b.say(c, "⚡ Force play — current stream stopped.")
	}
	b.cmdPlay(c, args)
}

// channelPlayURL turns a stored channel id, handle or link into a videos URL.
func channelPlayURL(id string) string {
	switch {
	case id == "":
		return ""
	case strings.HasPrefix(id, "http://"), strings.HasPrefix(id, "https://"):
		return id
	case strings.HasPrefix(id, "@"):
		return "https://www.youtube.com/" + id + "/videos"
	default:
		return "https://www.youtube.com/channel/" + id + "/videos"
	}
}

// cmdChannelPlay connects a channel so it streams whenever the queue is empty.
func (b *Bot) cmdChannelPlay(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	arg := strings.TrimSpace(args)
	if arg == "" {
		current := b.store.Get(c.chatID).ChannelPlay
		if current == "" {
			current = "disabled"
		}
		b.say(c, "📺 Channel play: "+current+"\nUsage: "+b.cfg.Prefix+"channelplay <channel id | @handle | url>  •  "+b.cfg.Prefix+"channelplay disable")
		return
	}
	switch strings.ToLower(arg) {
	case "disable", "off", "none":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.ChannelPlay = "" })
		b.say(c, "📺 Channel play disabled.")
		return
	}
	_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.ChannelPlay = arg })
	b.say(c, "📺 Channel play connected: "+arg+"\n▸ New tracks stream automatically when the queue is empty.")
	b.audit(c.chatID, "📺 channel play set: "+arg)
}

// cmdSeekBack rewinds the current track, 10 seconds when no argument is given.
func (b *Bot) cmdSeekBack(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	back := 10 * time.Second
	if args != "" {
		d, err := parseTimestamp(args)
		if err != nil || d <= 0 {
			b.say(c, "❓ Usage: "+b.cfg.Prefix+"seekback 30")
			return
		}
		back = d
	}
	target := p.Position() - back
	if target < 0 {
		target = 0
	}
	if err := p.Seek(target); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, "⏪ Seeked back to "+music.FormatDuration(target))
}

// cmdReload refreshes the cached admin list of the chat.
func (b *Bot) cmdReload(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	ids, err := b.reloadAdmins(c.ctx, c.chatID)
	if err != nil {
		b.say(c, "❌ Could not refresh the admin cache: "+err.Error())
		return
	}
	b.say(c, fmt.Sprintf("♻️ Admin cache refreshed — %d admins loaded.", len(ids)))
}

// cmdAdmin toggles chat options, currently only "admin play on|off".
func (b *Bot) cmdAdmin(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	usage := "❓ Usage: " + b.cfg.Prefix + "admin play on|off"
	fields := strings.Fields(strings.ReplaceAll(args, "=", " "))
	if len(fields) == 0 {
		b.say(c, "⚙️ Admin-only play: "+onOff(b.store.Get(c.chatID).PlayAdminOnly)+"\n"+usage)
		return
	}
	if !strings.EqualFold(fields[0], "play") {
		b.say(c, usage)
		return
	}
	if len(fields) < 2 {
		b.say(c, "⚙️ Admin-only play: "+onOff(b.store.Get(c.chatID).PlayAdminOnly)+"\n"+usage)
		return
	}
	switch strings.ToLower(fields[1]) {
	case "on", "enable", "enabled", "true", "1":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.PlayAdminOnly = true })
		b.say(c, "🔐 Admin-only play is ON — only group admins can start playback.")
		b.audit(c.chatID, "🔐 Admin-only play enabled")
	case "off", "disable", "disabled", "false", "0":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.PlayAdminOnly = false })
		b.say(c, "🔓 Admin-only play is OFF — everyone can start playback.")
		b.audit(c.chatID, "🔓 Admin-only play disabled")
	default:
		b.say(c, usage)
	}
}

// targetUserID resolves a command target from a numeric id or a replied message.
func targetUserID(c *cmdCtx, args string) (int64, bool) {
	args = strings.TrimSpace(args)
	if args != "" {
		if v, err := strconv.ParseInt(strings.TrimPrefix(args, "@"), 10, 64); err == nil && v != 0 {
			return v, true
		}
	}
	if c.msg != nil && c.msg.ReplyTo != nil {
		if header, ok := c.msg.ReplyTo.(*tg.MessageReplyHeader); ok && header.ReplyToPeerID != nil {
			if peer, ok := header.ReplyToPeerID.(*tg.PeerUser); ok && peer.UserID != 0 {
				return peer.UserID, true
			}
		}
	}
	return 0, false
}

// cmdAuth lets a chosen user use admin commands without group admin rights.
func (b *Bot) cmdAuth(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	if strings.HasPrefix(strings.TrimSpace(args), "@") {
		b.say(c, "❌ Use the numeric user id, or reply to that user's message (bots cannot resolve usernames).")
		return
	}
	id, ok := targetUserID(c, args)
	if !ok {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"auth <user id> — or reply to their message")
		return
	}
	if id == c.userID {
		b.say(c, "ℹ️ You already have admin rights here.")
		return
	}
	added := false
	if err := b.store.Update(c.chatID, func(ch *store.Chat) {
		for _, user := range ch.AuthUsers {
			if user == id {
				return
			}
		}
		ch.AuthUsers = append(ch.AuthUsers, id)
		added = true
	}); err != nil {
		b.say(c, "❌ Could not save the auth list: "+err.Error())
		return
	}
	if !added {
		b.say(c, fmt.Sprintf("ℹ️ %d is already on the auth list.", id))
		return
	}
	b.say(c, fmt.Sprintf("✅ %d can now use admin commands in this chat.", id))
	b.audit(c.chatID, fmt.Sprintf("🔑 auth added: %d", id))
}

// cmdUnauth removes a user from the auth list.
func (b *Bot) cmdUnauth(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	id, ok := targetUserID(c, args)
	if !ok {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"unauth <user id> — or reply to their message")
		return
	}
	removed := false
	if err := b.store.Update(c.chatID, func(ch *store.Chat) {
		kept := ch.AuthUsers[:0]
		for _, user := range ch.AuthUsers {
			if user == id {
				removed = true
				continue
			}
			kept = append(kept, user)
		}
		ch.AuthUsers = kept
	}); err != nil {
		b.say(c, "❌ Could not save the auth list: "+err.Error())
		return
	}
	if !removed {
		b.say(c, fmt.Sprintf("ℹ️ %d is not on the auth list.", id))
		return
	}
	b.say(c, fmt.Sprintf("🗑 %d can no longer use admin commands here.", id))
	b.audit(c.chatID, fmt.Sprintf("🔑 auth removed: %d", id))
}

// cmdAuthUsers prints the chat's auth list.
func (b *Bot) cmdAuthUsers(c *cmdCtx) {
	if !b.requireAdmin(c) {
		return
	}
	users := b.store.Get(c.chatID).AuthUsers
	if len(users) == 0 {
		b.say(c, "🔑 Auth list is empty.")
		return
	}
	lines := []string{fmt.Sprintf("🔑 Auth users — %d", len(users)), ""}
	for i, id := range users {
		lines = append(lines, fmt.Sprintf("%d. %d", i+1, id))
	}
	b.say(c, strings.Join(lines, "\n"))
}

// cmdLang stores the chat language.
func (b *Bot) cmdLang(c *cmdCtx, args string) {
	if !b.requireAdmin(c) {
		return
	}
	current := b.store.Get(c.chatID).Lang
	if current == "" {
		current = "en"
	}
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "":
		b.say(c, "🌐 Language: "+current+"\nUsage: "+b.cfg.Prefix+"lang en")
	case "en", "english":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.Lang = "en" })
		b.say(c, "🌐 Language set to English.")
	default:
		b.say(c, "❌ Only English (en) is supported right now.")
	}
}

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

func (b *Bot) cmdRemove(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	pos, err := strconv.Atoi(args)
	if err != nil || pos < 1 {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"remove <position in queue>")
		return
	}
	track, err := p.RemoveAt(pos - 1)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, "🗑 Removed: "+track.Title)
}

func (b *Bot) cmdMove(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	fields := strings.Fields(args)
	if len(fields) != 2 {
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"move <from> <to>")
		return
	}
	from, err1 := strconv.Atoi(fields[0])
	to, err2 := strconv.Atoi(fields[1])
	if err1 != nil || err2 != nil || from < 1 || to < 1 {
		b.say(c, "❌ Positions start at 1.")
		return
	}
	if err := p.Move(from-1, to-1); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	b.say(c, fmt.Sprintf("↕️ Track %d moved to position %d.", from, to))
}

func (b *Bot) cmdClear(c *cmdCtx) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	n := p.Clear()
	b.say(c, fmt.Sprintf("🧹 Queue cleared (%d tracks).", n))
}

func (b *Bot) cmdFilter(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		names := make([]string, 0, len(music.FilterList()))
		for _, f := range music.FilterList() {
			names = append(names, string(f))
		}
		b.say(c, "🎛 Current filter: "+p.Filter().Label()+
			"\nAvailable: "+strings.Join(names, ", "))
		return
	}
	filter, ok := music.ParseFilter(args)
	if !ok {
		b.say(c, "❌ Unknown filter. Use off, bassboost, nightcore, vaporwave, 8d")
		return
	}
	if err := p.SetFilter(filter); err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.Filter = string(filter) })
	b.say(c, "🎛 Filter: "+filter.Label())
}

func (b *Bot) cmdJoin(c *cmdCtx) {
	p, created, err := b.ensurePlayer(c)
	if err != nil {
		b.say(c, "❌ "+err.Error())
		return
	}
	if created {
		b.audit(c.chatID, "🔊 Assistant joined the voice chat")
		b.say(c, "🔊 Joined the voice chat. Now send "+b.cfg.Prefix+"play <song>.")
		return
	}
	b.say(c, fmt.Sprintf("🔊 Already connected (%d queued tracks).", p.QueueLength()))
}

func (b *Bot) cmdLeave(c *cmdCtx) {
	if !b.manager.Leave(c.chatID, "leave command") {
		b.say(c, "ℹ️ I am not in any voice chat.")
		return
	}
	b.audit(c.chatID, "🔇 Assistant ne voice chat chhodi")
	b.say(c, "👋 Voice chat chhod di.")
}

func (b *Bot) cmdStay(c *cmdCtx, args string) {
	p := b.requirePlayer(c)
	if p == nil {
		return
	}
	if args == "" {
		b.say(c, fmt.Sprintf("ℹ️ 24/7 mode: %v", p.Stay247()))
		return
	}
	on := strings.EqualFold(args, "on") || strings.EqualFold(args, "true") || args == "1"
	p.SetStay247(on)
	_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.Stay247 = on })
	if on {
		b.say(c, "♾ 24/7 mode on: I will stay in the voice chat even when the queue ends.")
		return
	}
	b.say(c, "⏹ 24/7 mode off: I will leave the voice chat when idle.")
}

func (b *Bot) cmdSetLog(c *cmdCtx, args string) {
	if !b.isAdmin(c) {
		b.say(c, "🚫 This command is for chat admins only.")
		return
	}
	switch strings.ToLower(args) {
	case "on", "true", "1":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.LogEnabled = true })
		b.say(c, "📝 Playback logging is on for this chat.")
	case "off", "false", "0":
		_ = b.store.Update(c.chatID, func(ch *store.Chat) { ch.LogEnabled = false })
		b.say(c, "📝 Logging off.")
	default:
		b.say(c, "❓ Usage: "+b.cfg.Prefix+"setlog on|off")
	}
}

func (b *Bot) cmdStats(c *cmdCtx) {
	b.say(c, b.statsText())
}

func (b *Bot) cmdID(c *cmdCtx) {
	b.say(c, fmt.Sprintf("🆔 Chat ID: %d\n👤 Your user ID: %d\n\nAdd a user ID to ADMINS to make that user an admin.",
		c.chatID, c.userID))
}

// requirePlayer returns the chat player or explains that nothing is playing.
func (b *Bot) requirePlayer(c *cmdCtx) *music.Player {
	p := b.manager.Get(c.chatID)
	if p == nil || p.Closed() {
		b.say(c, "❌ Nothing is playing in this chat. Send "+b.cfg.Prefix+"play <song> first.")
		return nil
	}
	return p
}

func trackDuration(t music.Track) string {
	if t.Live || t.Duration <= 0 {
		return "live"
	}
	return music.FormatDuration(t.Duration)
}

func progressBar(pos, total time.Duration) string {
	if total <= 0 {
		return "🔴 LIVE"
	}
	const width = 12
	ratio := float64(pos) / float64(total)
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio * width)
	return strings.Repeat("▰", filled) + "🔘" + strings.Repeat("▱", width-filled)
}

func parseTimestamp(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("empty timestamp")
	}
	if !strings.Contains(raw, ":") {
		secs, err := strconv.Atoi(raw)
		if err != nil {
			return 0, err
		}
		if secs < 0 {
			return 0, fmt.Errorf("negative timestamp")
		}
		return time.Duration(secs) * time.Second, nil
	}
	var total time.Duration
	for _, part := range strings.Split(raw, ":") {
		v, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || v < 0 {
			return 0, fmt.Errorf("invalid timestamp")
		}
		total = total*60 + time.Duration(v)*time.Second
	}
	return total, nil
}
