package telegram

import "gomusicbot/internal/music"

func (b *Bot) restartVideoPresentation(p *music.Player) {
	track, ok := p.Current()
	if !ok || !track.Video || p.Paused() {
		return
	}
	b.startVideoPresentation(p, track, p.Position())
}
