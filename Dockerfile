# ── build ────────────────────────────────────────────────────
FROM golang:1.25-bookworm AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/musicbot ./cmd/musicbot

# ── runtime ──────────────────────────────────────────────────
FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates ffmpeg python3 python3-pip \
    && pip3 install --break-system-packages --no-cache-dir -U yt-dlp \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=build /out/musicbot /usr/local/bin/musicbot

ENV DATA_FILE=/tmp/musicbot/chats.json \
    SESSION_FILE=/tmp/musicbot/session.json \
    BOT_SESSION_FILE=/tmp/musicbot/bot-session.json \
    LOG_FILE=/tmp/musicbot/logs/bot.log

CMD ["musicbot"]
