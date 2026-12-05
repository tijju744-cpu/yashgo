# Yash Go Music Bot

[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg?logo=go)](go.mod)
[![GitHub repository](https://img.shields.io/badge/GitHub-yashcodex121%2Fyash--go--bot-181717.svg?logo=github)](https://github.com/yashcodex121/yash-go-bot)

**Created by Yash** · [GitHub repository](https://github.com/yashcodex121/yash-go-bot)

## Telegram Music Assistant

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
- 🖼 **Now-playing image card** — blurred thumbnail background, cover art, title,
  duration and requester; bot-token mode also has pause/resume, queue and skip buttons.
- 🎚 **Audio filters** — bassboost, nightcore, vaporwave, 8D (ffmpeg filter chain).
- 📜 **Queue** — paginated queue, per-chat volume/loop/filter persist karte hain.
- ♾ **24/7 mode** — queue khatam hone par bhi VC me rehna, warna idle timeout par
  apne aap leave.
- 🧵 **Multi-chat** — ek hi assistant kai groups me parallel stream kar sakta hai
  (har chat ka apna WebRTC connection + player).
- 📝 **Logs** — structured `slog` logs (text on stdout + JSON file), optional
  Telegram audit log (`LOG_CHAT`) aur per-chat `/setlog on|off`.
- 🔐 **Admin commands** — `/setlog` sirf chat admins ya `ADMINS` env wale users ke liye.
- 🐳 **Docker, Heroku worker aur Linux VPS** deployment configs included.

---

## 📦 Requirements

| Cheez | Version | Note |
|---|---|---|
| Go | **1.25+** | gotd/td v0.166 requires Go 1.25 |
| ffmpeg | koi bhi recent, **libopus + libvpx** ke saath | audio/video transcode |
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
   API_ID=123456
   API_HASH=0123456789abcdef0123456789abcdef
   TOKEN=123456:ABC-DEF...
   STRING1=1BVtsOK...               # ek assistant session; phone/OTP ki zaroorat nahi
   MONGO_URI=mongodb+srv://user:pass@cluster.mongodb.net/
   DB_NAME=musicbot
   OWNER_ID=8488050150
   LOGGER_ID=-1001234567890
   DOWNLOADS_DIR=data/cache/downloads
   DEVS=123456789
   ENABLE_VPLAY=false
   ```

   Cookie files contain account session secrets. Keep this file local, do not
   upload it to the bot through Telegram, and never commit it.

3. **Dependencies + run**

   ```bash
   go mod download
   go run ./cmd/musicbot
   ```

   `STRING1`–`STRING10` mein pehli non-empty session assistant login ke liye
   use hoti hai; Go bot ek assistant account chalata hai. `API_ID` aur
   `API_HASH` Telegram MTProto client ke liye phir bhi zaroori hain. Session
   string na ho tabhi phone/OTP login chahiye. Login ke baad session file
   ban jaati hai — **isko kabhi commit/share mat karo**.

   `.env.example` mein `API_URL`, `API_KEY`, `DEFAULT_SERVICE`, aur
   `COOKIES_URL` compatibility placeholders hain, lekin is Go implementation
   mein use nahi hote. `API_ID` aur `API_HASH` hamesha manually set karein;
   Pyrogram session string ka embedded API ID ignore hota hai. Session account
   alag ho sakta hai, lekin `API_ID` aur `API_HASH` ek hi Telegram app ke pair
   hone chahiye. Cookies ke liye local
   `YTDLP_COOKIES_FILE` environment variable set karein; cookies URL fetch nahi
   kiya jata.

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
   `OWNER_ID` global owner commands ko control karta hai; sudo users ko owner
   inline menu se add/remove kiya ja sakta hai.

---

## 🎮 Commands

| Command | Kaam |
|---|---|
| `/ping` | bot online hai ya nahi check karo |
| `/play <query \| link>` | audio track/playlist queue karo (search bhi karta hai) |
| `/vplay <query \| link>` | audio ke saath video ko active, non-RTMP voice chat me presentation ke roop me stream karo |
| `/autoplay on\|off` | queue khali hone par last track se related Hindi song queue karo; voice chat restart par autoplay off ho jayega |
| `/mood on\|off` | Sad/Happy/Study/Party/Sleep/Workout/Focus mood buttons; har selection 30–40 min target karta hai, kam unique songs mile toh short playlist queue hoti hai |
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
| `/join`, `/leave` | voice chat join / leave (leave admin-only) |
| `/247 on\|off` | idle hone par bhi VC me rehna (admin-only) |
| `/setlog on\|off` | is chat me playback audit log (admin only) |
| `/stats` | uptime, active calls, queue, memory, goroutines |
| `/id` | chat ID + aapka user ID |
| `/help` | poori list |
| `/owner` | owner-only command list |
| `/sudolist`, `/addsudo <id>`, `/rmsudo <id>` | owner sudo access manage kare |
| `/broadcast <message>` | BOT_TOKEN se pehle se dekhe gaye private chats aur groups ko message bheje; reply karke media bhi copy ho sakta hai |
| `/restart` | graceful shutdown ke baad bot clients ko in-process dobara start kare |
| `/speedtest`, `/ac`, `/log [lines]` | download speed, active voice players, recent logs |

Command prefix `.env` ke `COMMAND_PREFIX` se badal sakte ho (default `/`).
Group me `/play@assistant_username` bhi chalta hai.
Inline callback buttons aur broadcast ke liye `BOT_TOKEN` configured hona chahiye;
users ko broadcast receive karne ke liye bot ko pehle start kiya hona chahiye.

If the assistant account is not a member yet, a group admin can use `/join` or
`/play` to invite it automatically. The bot account must be a group admin with
Invite Users permission; it creates a one-use, short-lived invite and revokes
it after the assistant joins. A voice chat must already be active.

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

/vplay query
   ├─ regular player → audio over the existing GroupCall connection
   └─ separate phone.joinGroupCallPresentation connection → VP8 video over WebRTC
```

Loop, seek, volume aur filters stream ko current position se restart karte hain,
isliye effect turant lagta hai. Pause par RTP frames bhejna band hota hai.
`/vplay` ke liye ffmpeg me `libvpx` bhi chahiye. Telegram presentations
non-RTMP voice/video chats me supported hain; agar call RTMP mode me hai ya
presentation transport reject hota hai, bot error batata hai aur audio chalta
rahega.

### Project layout

```
cmd/musicbot/          entrypoint (config → logger → bot.Run)
internal/audio/        ffmpeg pipeline + Ogg Opus packet demuxer
internal/music/        Track, Queue, filters, Player (RTP streaming), Manager
internal/telegram/
  startup.go           client creation, login lifecycle, retries, shutdown
  handlers*.go         command dispatcher and feature-grouped handlers
  start.go             welcome/help cards and callback handlers
  bot.go               chat updates, voice calls, player hooks, admin lookup
  reply.go, botapi.go  Telegram message and Bot API helpers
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

Linux VPS par session, bot session, settings aur logs `./data` me persist hote
hain. `network_mode: host` Telegram voice-chat media ke liye use hota hai;
Docker Compose ka yeh mode Linux VPS par supported hai.

---

## ☁️ Heroku

Heroku par app ko **worker dyno** ke roop me deploy karo; is app ko web server
ki zaroorat nahi hai aur yeh `$PORT` par listen nahi karta.

1. Heroku CLI se container-stack app banao (ya existing app par stack set karo):

   ```bash
   heroku create YOUR_APP_NAME --stack container
   # Existing app ke liye:
   heroku stack:set container -a YOUR_APP_NAME
   heroku git:remote -a YOUR_APP_NAME
   ```

2. Credentials ko Heroku config vars me set karo; unhe Git me commit mat karo.
   Hosting par interactive login ke bajaye `ASSISTANT_SESSION` use karo:

   ```bash
   heroku config:set TG_APP_ID=YOUR_APP_ID TG_APP_HASH=YOUR_APP_HASH \
     ASSISTANT_SESSION='YOUR_STRING_SESSION' -a YOUR_APP_NAME
   ```

   `BOT_TOKEN` optional hai. Heroku par assistant commands handle kar sakta hai,
   isliye persistent bot authorization ki zaroorat na ho to ise unset rakho.
   Heroku ka filesystem temporary hota hai: assistant session
   `ASSISTANT_SESSION` config var se load hota hai, jabki local JSON file, logs
   aur bot-token session `/tmp` par reset ho sakte hain. Chat settings ko dyno
   restarts ke baad rakhne ke liye `MONGODB_URI` configure karo.

3. Root me maujood `heroku.yml` Docker image ko `worker` process type se deploy
   karta hai:

   ```bash
   git push heroku main
   heroku ps:scale worker=1 -a YOUR_APP_NAME
   heroku logs --tail -a YOUR_APP_NAME
   ```

Heroku networking par Telegram voice-chat UDP media ki availability account
aur runtime ke hisaab se vary kar sakti hai. Agar assistant call me join na ho
ya media stream na chale, Linux VPS use karo.

---

## 🖥 Linux VPS

Docker + Docker Compose plugin install karke repo par:

```bash
cp .env.example .env
# .env me TG_APP_ID, TG_APP_HASH aur ASSISTANT_SESSION set karo
mkdir -p data
sudo docker compose up -d --build
sudo docker compose logs -f
```

`.env` aur `data/` ko private rakho. Compose container ko restart policy ke saath
chalata hai aur Telegram session ko disk par persist karta hai. VPS firewall me
incoming application port kholne ki zaroorat nahi hai; outbound Telegram access
aur DNS working hona chahiye.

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

## License

Copyright (c) 2026 Yash. This project is licensed under the MIT License; see
[LICENSE](LICENSE) for details.
