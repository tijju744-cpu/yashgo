package telegram

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/tg"

	"gomusicbot/internal/music"
	"gomusicbot/internal/ytdl"
)

const (
	profileAudioLimit       = 10
	profileAudioMaxFileSize = 50 * 1024 * 1024
)

type profileAudioCacheEntry struct {
	tracks  []music.Track
	expires time.Time
}

type profileAudioDownloader struct {
	yt     *ytdl.Client
	client *telegram.Client
}

func (d *profileAudioDownloader) Download(ctx context.Context, webpageURL, outputPath string) error {
	return d.yt.Download(ctx, webpageURL, outputPath)
}

func (d *profileAudioDownloader) DownloadPrefetch(ctx context.Context, webpageURL, outputPath string) error {
	return d.yt.DownloadPrefetch(ctx, webpageURL, outputPath)
}

func (d *profileAudioDownloader) DownloadTrack(ctx context.Context, track music.Track, outputPath string) error {
	if track.TelegramDocument == nil {
		return d.Download(ctx, track.URL, outputPath)
	}
	if d.client == nil {
		return errors.New("Telegram client is unavailable for profile audio downloads")
	}
	return d.downloadTelegramDocument(ctx, track, track.TelegramDocument, outputPath)
}

func (d *profileAudioDownloader) DownloadTrackPrefetch(ctx context.Context, track music.Track, outputPath string) error {
	if track.TelegramDocument == nil {
		return d.DownloadPrefetch(ctx, track.URL, outputPath)
	}
	return d.DownloadTrack(ctx, track, outputPath)
}

func (d *profileAudioDownloader) downloadTelegramDocument(ctx context.Context, track music.Track, document *tg.Document, outputPath string) error {
	_, err := d.client.Download(document.AsInputDocumentFileLocation("")).WithSize(document.Size).ToPath(ctx, outputPath)
	if err == nil || ctx.Err() != nil || track.TelegramOwner == nil {
		return err
	}

	refreshed, refreshErr := d.refreshDocument(ctx, track.TelegramOwner, document)
	if refreshErr != nil {
		return fmt.Errorf("download profile audio: %v; refresh file reference: %w", err, refreshErr)
	}
	if refreshed == nil {
		return err
	}
	if _, retryErr := d.client.Download(refreshed.AsInputDocumentFileLocation("")).WithSize(refreshed.Size).ToPath(ctx, outputPath); retryErr != nil {
		return fmt.Errorf("download profile audio after refreshing file reference: %w", retryErr)
	}
	return nil
}

func (d *profileAudioDownloader) refreshDocument(ctx context.Context, owner *tg.InputUser, document *tg.Document) (*tg.Document, error) {
	inputDocument := document.AsInput()
	inputDocument.FileReference = nil
	result, err := d.client.API().UsersGetSavedMusicByID(ctx, &tg.UsersGetSavedMusicByIDRequest{
		ID:        owner,
		Documents: []tg.InputDocumentClass{inputDocument},
	})
	if err != nil {
		return nil, err
	}
	saved, ok := result.(*tg.UsersSavedMusic)
	if !ok {
		return nil, fmt.Errorf("unexpected saved-music response %T", result)
	}
	for _, item := range saved.Documents {
		if refreshed, ok := item.AsNotEmpty(); ok && refreshed.ID == document.ID {
			return refreshed, nil
		}
	}
	return nil, nil
}

func isProfileAudioRequest(args string) bool {
	fields := strings.Fields(args)
	return len(fields) == 1 && strings.HasPrefix(fields[0], "@") && len(fields[0]) > 1
}

func (b *Bot) resolveProfileAudio(ctx context.Context, args string, c *cmdCtx) ([]music.Track, error) {
	api := b.assistantAPIClient()
	if api == nil {
		return nil, errors.New("assistant Telegram client is unavailable")
	}
	username := strings.TrimPrefix(strings.TrimSpace(args), "@")
	if username == "" || strings.ContainsAny(username, " \t\r\n/") {
		return nil, errors.New("use /play @username to play profile audio")
	}
	resolved, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: username})
	if err != nil {
		return nil, fmt.Errorf("resolve profile username: %w", err)
	}
	if resolved == nil {
		return nil, errors.New("Telegram returned an empty username resolution")
	}
	var user *tg.User
	for _, candidate := range resolved.Users {
		if resolvedUser, ok := candidate.(*tg.User); ok {
			user = resolvedUser
			break
		}
	}
	if user == nil {
		return nil, fmt.Errorf("@%s is not a Telegram user", username)
	}
	if user.AccessHash == 0 {
		return nil, errors.New("Telegram did not provide an access hash for that profile")
	}
	if tracks, ok := b.cachedProfileAudio(user.ID); ok {
		return attachProfileRequester(tracks, c), nil
	}

	result, err := api.UsersGetSavedMusic(ctx, &tg.UsersGetSavedMusicRequest{
		ID:    user.AsInput(),
		Limit: profileAudioLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("load profile audio: %w", err)
	}
	saved, ok := result.(*tg.UsersSavedMusic)
	if !ok {
		return nil, fmt.Errorf("unexpected saved-music response %T", result)
	}
	tracks := profileTracksFromDocuments(user, saved.Documents, b.cfg.SongDurationLimit)
	ttl := 5 * time.Minute
	if len(tracks) > 0 {
		ttl = 30 * time.Minute
	}
	b.cacheProfileAudio(user.ID, tracks, ttl)
	return attachProfileRequester(tracks, c), nil
}

func attachProfileRequester(tracks []music.Track, c *cmdCtx) []music.Track {
	out := append([]music.Track(nil), tracks...)
	for i := range out {
		out[i].RequesterID = c.userID
		out[i].RequesterName = c.userName
	}
	return out
}

func (b *Bot) cachedProfileAudio(userID int64) ([]music.Track, bool) {
	b.profileAudioMu.Lock()
	defer b.profileAudioMu.Unlock()
	entry, ok := b.profileAudioCache[userID]
	if !ok {
		return nil, false
	}
	if time.Now().After(entry.expires) {
		delete(b.profileAudioCache, userID)
		return nil, false
	}
	return append([]music.Track(nil), entry.tracks...), true
}

func (b *Bot) cacheProfileAudio(userID int64, tracks []music.Track, ttl time.Duration) {
	b.profileAudioMu.Lock()
	defer b.profileAudioMu.Unlock()
	if b.profileAudioCache == nil {
		b.profileAudioCache = make(map[int64]profileAudioCacheEntry)
	}
	now := time.Now()
	for id, entry := range b.profileAudioCache {
		if now.After(entry.expires) {
			delete(b.profileAudioCache, id)
		}
	}
	if _, exists := b.profileAudioCache[userID]; !exists && len(b.profileAudioCache) >= 256 {
		var oldestID int64
		var oldest time.Time
		for id, entry := range b.profileAudioCache {
			if oldest.IsZero() || entry.expires.Before(oldest) {
				oldestID, oldest = id, entry.expires
			}
		}
		delete(b.profileAudioCache, oldestID)
	}
	b.profileAudioCache[userID] = profileAudioCacheEntry{
		tracks:  append([]music.Track(nil), tracks...),
		expires: now.Add(ttl),
	}
}

func profileTracksFromDocuments(user *tg.User, documents []tg.DocumentClass, maxDuration time.Duration) []music.Track {
	if user == nil {
		return nil
	}
	owner := user.AsInput()
	if owner.AccessHash == 0 {
		return nil
	}
	uploader := strings.TrimSpace(strings.Join([]string{user.FirstName, user.LastName}, " "))
	if user.Username != "" {
		uploader = "@" + user.Username
	}
	seen := make(map[int64]struct{})
	tracks := make([]music.Track, 0, len(documents))
	for _, item := range documents {
		document, ok := item.AsNotEmpty()
		if !ok || document.ID == 0 || document.Size <= 0 || document.Size > profileAudioMaxFileSize {
			continue
		}
		if _, ok := seen[document.ID]; ok {
			continue
		}
		var audio *tg.DocumentAttributeAudio
		filename := ""
		for _, attribute := range document.Attributes {
			switch value := attribute.(type) {
			case *tg.DocumentAttributeAudio:
				audio = value
			case *tg.DocumentAttributeFilename:
				filename = value.FileName
			}
		}
		if audio == nil || audio.Voice || audio.Duration <= 0 {
			continue
		}
		duration := time.Duration(audio.Duration) * time.Second
		if maxDuration > 0 && duration > maxDuration {
			continue
		}
		title := strings.TrimSpace(audio.Title)
		if title == "" {
			title = strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
		}
		if title == "" {
			title = "Profile audio"
		}
		seen[document.ID] = struct{}{}
		tracks = append(tracks, music.Track{
			Title:            title,
			URL:              fmt.Sprintf("tgprofileaudio://%d/%d", user.ID, document.ID),
			Duration:         duration,
			Uploader:         uploader,
			Artist:           strings.TrimSpace(audio.Performer),
			TelegramDocument: document,
			TelegramOwner:    owner,
		})
		if len(tracks) == profileAudioLimit {
			break
		}
	}
	return tracks
}
