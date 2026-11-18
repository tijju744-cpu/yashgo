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
        ca-certificates ffmpeg python3 python3-pip curl \
    && pip3 install --break-system-packages --no-cache-dir -U yt-dlp \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=build /out/musicbot /usr/local/bin/musicbot

# session.json and data/ must be mounted so the login survives restarts
VOLUME ["/app/data"]
ENV DATA_FILE=/app/data/chats.json \
    SESSION_FILE=/app/data/session.json \
    LOG_FILE=/app/data/logs/bot.log

CMD ["musicbot"]
