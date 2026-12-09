.PHONY: all build build-web build-go dev test clean

BIN := bin/prismtraj

all: build

build-web:
	cd web && npm run build
	rm -rf internal/webembed/dist
	mkdir -p internal/webembed/dist
	cp -R web/dist/. internal/webembed/dist/

build-go:
	mkdir -p bin
	go build -o $(BIN) ./cmd/prismtraj

build: build-web build-go

dev-api:
	go run ./cmd/prismtraj --port 8430

dev-web:
	cd web && npm run dev

test:
	go test -race -count=1 ./...

clean:
	rm -rf bin internal/webembed/dist/*
	touch internal/webembed/dist/.gitkeep
