# 🎵 Telegram Music Assistant (Go)

Ek **Telegram music bot / assistant** jo aapke supergroup ke **voice chat me join** karke
gaane stream karta hai — Go + MTProto (gotd) + ffmpeg + yt-dlp se.

> Ye pure Telegram ke liye hai. Telegram **Bot API** bots voice chat join nahi
> kar sakte, isliye assistant ek **user account** (MTProto session) hota hai.
> Wahi account group me "assistant" ki tarah dikhta hai, VC me baithta hai aur
> audio stream karta hai.

---

## ✨ Features

- 🤖 **Do modes**: **bot token** (`BOT_TOKEN`) commands ka jawab deta hai aur
  **assistant account** (`ASSISTANT_SESSION` / phone login) voice chat me join
  karke stream karta hai. Bot token na ho to assistant khud hi commands handle
  karta hai (userbot mode).
- 🗄 **MongoDB** (`MONGODB_URI`) me per-chat settings + play counters; URI na ho
  to JSON file fallback.

- 🔊 **Voice chat streaming** — assistant group ke active voice chat me join karke
  20 ms Opus RTP frames bhejta hai (pure Go WebRTC via `gotd/td/telegram/calls`).
- 🔎 **Search + play** — YouTube search, koi bhi yt-dlp supported link
  (YouTube, SoundCloud, Bandcamp, direct audio URL) aur **playlists** (max 50 tracks).
- 🎛 **Full controls** — play, pause, resume, skip [n], stop, seek, volume 0–200,
  loop off/track/queue, shuffle, remove, move, clear, now playing + progress bar.
- 🎚 **Audio filters** — bassboost, nightcore, vaporwave, 8D (ffmpeg filter chain).
- 📜 **Queue** — paginated queue, per-chat volume/loop/filter persist karte hain.
- ♾ **24/7 mode** — queue khatam hone par bhi VC me rehna, warna idle timeout par
  apne aap leave.
- 🧵 **Multi-chat** — ek hi assistant kai groups me parallel stream kar sakta hai
  (har chat ka apna WebRTC connection + player).
- 📝 **Logs** — structured `slog` logs (text on stdout + JSON file), optional
  Telegram audit log (`LOG_CHAT`) aur per-chat `/setlog on|off`.
- 🔐 **Admin commands** — `/setlog` sirf chat admins ya `ADMINS` env wale users ke liye.
- 🐳 **Docker** ready (ffmpeg + yt-dlp image ke andar).

---

## 📦 Requirements

| Cheez | Version | Note |
|---|---|---|
| Go | **1.25+** | gotd/td v0.166 requires Go 1.25 |
| ffmpeg | koi bhi recent, **libopus** ke saath | audio transcode |
| yt-dlp | latest | search + stream URL |
| Telegram app credentials | `api_id`, `api_hash` | https://my.telegram.org/apps |
| Assistant account | ek **alag/secondary** account | phone number ya string session |
| Bot account | `BOT_TOKEN` | optional, @BotFather se |
| MongoDB | `MONGODB_URI` | optional, warna JSON file |

ffmpeg install (Windows / Linux / macOS):

```bash
# Windows (winget)
winget install Gyan.FFmpeg
pip install -U yt-dlp

# Debian/Ubuntu
sudo apt install ffmpeg python3-pip && pip install -U yt-dlp

# macOS
brew install ffmpeg yt-dlp
```

---

## 🚀 Setup

1. **API credentials** — https://my.telegram.org/apps → *API development tools* →
   `api_id` + `api_hash` copy karo.

2. **Config** — `.env.example` ko `.env` banao aur bharo:

   ```bash
   cp .env.example .env
   ```

   ```dotenv
   TG_APP_ID=123456
   TG_APP_HASH=0123456789abcdef0123456789abcdef

   # commands ke liye bot (optional)
   BOT_TOKEN=123456:ABC-DEF...

   # streaming ke liye assistant account
   ASSISTANT_SESSION=1BVtsOK...     # ya TG_PHONE=+9198...

   # per-chat settings ke liye MongoDB (optional)
   MONGODB_URI=mongodb+srv://user:pass@cluster.mongodb.net/
   MONGODB_DB=musicbot

   LOG_CHAT=@my_logs                # optional audit log channel
   ```

3. **Dependencies + run**

   ```bash
   go mod download
   go run ./cmd/musicbot
   ```

   Pehli baar Telegram login code maangega (agar `TG_AUTH_CODE` set nahi hai).
   Login ke baad `session.json` ban jaata hai — **isko kabhi commit/ share mat karo**.

4. **Group me add karo** — supergroup hona chahiye (basic group me voice chat nahi
   hota). Assistant account **aur** bot account (`BOT_TOKEN`) dono ko group me
   add karo.    Group me **voice chat start** karo, phir:

   ```
   /join
   /play lofi hip hop
   ```

   > **Bot privacy:** bot token wale bot ko group ke saare commands padhne honge,
   > isliye @BotFather → `/setprivacy` → **Disable** karo (warna users ko
   > `/play@your_bot ...` likhna padega). Assistant account ko bhi group me
   > hona chahiye, kyunki voice chat wahi join karta hai.

5. **Admin banao** — group me `/id` bhejo, apna user ID copy karke `.env` me
   `ADMINS=123456789` daal do (ya chat admin ho to already allowed hai).

---

## 🎮 Commands

| Command | Kaam |
|---|---|
| `/play <query \| link>` | track/playlist queue karo (search bhi karta hai) |
| `/lofi [mood]` | 24/7 lofi radio (default `LOFI_URL`) ya `lofi <mood>` search |
| `/search <query>` | top results dikhata hai |
| `/pause`, `/resume` | pause / continue |
| `/skip [n]` | current track skip (+ agle n-1 tracks hatao) |
| `/stop` | playback band + queue clear + assistant VC se leave |
| `/seek <mm:ss>` | current track me jump |
| `/nowplaying` (`/np`) | current track, position, progress bar |
| `/queue [page]` | queue 10 tracks per page |
| `/remove <pos>` | queue se track hatao (1-based) |
| `/move <from> <to>` | queue reorder |
| `/shuffle`, `/clear` | queue shuffle / empty |
| `/loop off\|track\|queue` | repeat mode |
| `/volume [0-200]` | volume dekho/set karo |
| `/filter off\|bassboost\|nightcore\|vaporwave\|8d` | audio effect |
| `/join`, `/leave` | voice chat join / leave |
| `/247 on\|off` | idle hone par bhi VC me rehna |
| `/setlog on\|off` | is chat me playback audit log (admin only) |
| `/stats` | uptime, active calls, queue, memory, goroutines |
| `/id` | chat ID + aapka user ID |
| `/help` | poori list |

Command prefix `.env` ke `COMMAND_PREFIX` se badal sakte ho (default `/`).
Group me `/play@assistant_username` bhi chalta hai.

---

## 🧠 Kaise kaam karta hai

```
/play query
   │
   ├─ yt-dlp Resolve      → title, duration, webpage url (playlist support)
   ├─ chatInfo()          → ChannelsGetFullChannel → *tg.InputGroupCall
   ├─ calls.GroupCall.Join(joinAs = assistant user)
   ▼
Player goroutine (per chat)
   ├─ yt-dlp -g -f bestaudio/best  → direct audio url
   ├─ ffmpeg -i url -ac 2 -ar 48000 -c:a libopus -frame_duration 20 -f ogg
   ├─ Ogg page demuxer → 20 ms Opus packets
   └─ RTP (PT 111, ts += 960 / 20 ms) → GroupCall.WriteAudio
```

Loop, seek, volume aur filters stream ko current position se restart karte hain,
isliye effect turant lagta hai. Pause par RTP frames bhejna band hota hai.

### Project layout

```
cmd/musicbot/          entrypoint (config → logger → bot.Run)
internal/audio/        ffmpeg pipeline + Ogg Opus packet demuxer
internal/music/        Track, Queue, filters, Player (RTP streaming), Manager
internal/telegram/     gotd client, login, update handlers, commands, logs
internal/ytdl/         yt-dlp wrapper (search / resolve / stream url)
internal/config/       .env + env parsing
internal/logger/       slog text + JSON file
internal/store/        per-chat settings (MongoDB ya data/chats.json)
```

---

## 📝 Logs

- **Console** — readable text lines.
- **File** — `LOG_FILE` (default `logs/bot.log`), JSON lines.
- **Telegram** — `LOG_CHAT` (`@channel` ya `me` = Saved Messages) me har event
  (join, track start, errors, queue end) jaata hai; per-chat `/setlog on` se us
  chat me bhi logs aate hain.

```bash
LOG_LEVEL=debug go run ./cmd/musicbot
```

---

## 🐳 Docker

```bash
cp .env.example .env      # values bharo
mkdir -p data
docker compose up -d --build
docker compose logs -f
```

Session aur settings `./data` me mount hote hain, isliye restart par login
dobara nahi maangta. Voice chat ke liye `network_mode: host` rakha gaya hai.

---

## ⚠️ Limitations / dhyan rakhne wali baatein

- **Assistant ek real account hai.** Telegram user accounts ko automate karna
  ToS ke against ho sakta hai — apna main account use na karo, secondary account
  rakho aur apni zimmedari par chalao.
- Voice chat sirf **supergroup** me hota hai; basic group / DM me `/play` kaam
  nahi karega.
- Voice chat pehle **start** honi chahiye (assistant khud call start nahi karta).
- Ek session file ek hi process me chalao (do jagah login karoge to session
  invalid ho sakta hai).
- Spotify/Apple Music streaming support nahi hai (DRM); unke links yt-dlp se
  resolve karne ki koshish hoti hai, warna search use karo.
- Seek/volume/filter change par ffmpeg restart hota hai — chhota sa gap aata hai.
- Ek assistant = ek IP/bandwidth; bahut saare parallel voice chats CPU aur
  network khaate hain.
- Playlist 50 tracks tak limit hai (`internal/ytdl` me `maxPlaylistTracks`).
- `/queue` positions 1 se shuru hoti hain.

---

## 🛠 Development

```bash
go fmt ./...
go vet ./...
go build -o bin/musicbot ./cmd/musicbot
```

Made with ❤️ in Go.
