package telegram

import (
	"testing"
	"time"

	"github.com/gotd/td/tg"
)

func TestProfileTracksFromDocumentsFiltersAndBuildsMetadata(t *testing.T) {
	user := &tg.User{ID: 42, AccessHash: 99, Username: "musicuser"}
	valid := &tg.Document{
		ID:   10,
		Size: 4096,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 120, Title: "  Track title  ", Performer: "Artist"},
		},
	}
	filenameFallback := &tg.Document{
		ID:   11,
		Size: 4096,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 60},
			&tg.DocumentAttributeFilename{FileName: "fallback.flac"},
		},
	}
	duplicate := &tg.Document{
		ID:   valid.ID,
		Size: valid.Size,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 120, Title: "Duplicate"},
		},
	}
	tooLong := &tg.Document{
		ID:   12,
		Size: 4096,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 181},
		},
	}
	tooLarge := &tg.Document{
		ID:   13,
		Size: profileAudioMaxFileSize + 1,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 30},
		},
	}
	voice := &tg.Document{
		ID:   14,
		Size: 4096,
		Attributes: []tg.DocumentAttributeClass{
			&tg.DocumentAttributeAudio{Duration: 30, Voice: true},
		},
	}

	tracks := profileTracksFromDocuments(user, []tg.DocumentClass{
		valid, duplicate, filenameFallback, tooLong, tooLarge, voice, &tg.DocumentEmpty{ID: 15},
	}, 3*time.Minute)
	if len(tracks) != 2 {
		t.Fatalf("profile tracks = %d, want 2", len(tracks))
	}
	if tracks[0].Title != "Track title" || tracks[0].Artist != "Artist" || tracks[0].Uploader != "@musicuser" {
		t.Fatalf("first track metadata = %+v", tracks[0])
	}
	if tracks[0].URL != "tgprofileaudio://42/10" || tracks[0].TelegramDocument != valid || tracks[0].TelegramOwner.UserID != user.ID {
		t.Fatalf("first track source = %+v", tracks[0])
	}
	if tracks[1].Title != "fallback" {
		t.Fatalf("filename fallback title = %q, want fallback", tracks[1].Title)
	}
}
