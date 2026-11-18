BINARY := musicbot
GO ?= go

.PHONY: all build run fmt vet test tidy clean

all: build

build:
	$(GO) build -trimpath -o bin/$(BINARY) ./cmd/musicbot

run:
	$(GO) run ./cmd/musicbot

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

tidy:
	$(GO) mod tidy

clean:
	rm -rf bin
