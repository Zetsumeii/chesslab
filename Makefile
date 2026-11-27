GO     ?= go
NPM    ?= npm
BIN    ?= bin/chesslab
CONFIG ?= config.toml

.PHONY: dev dev-go dev-web build test test-go test-web vet fmt clean

# Install frontend dependencies when the lockfile changes.
web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	$(NPM) --prefix web ci
	@touch $@

## dev: Go server + Vite dev server (open http://127.0.0.1:5173)
dev: web/node_modules/.package-lock.json
	$(MAKE) -j2 dev-go dev-web

dev-go:
	$(GO) run ./cmd/chesslab -config $(CONFIG)

dev-web:
	$(NPM) --prefix web run dev

## build: frontend, then a single Go binary embedding it
build: web/node_modules/.package-lock.json
	$(NPM) --prefix web run build
	$(GO) build -tags embedui -trimpath -ldflags='-s -w' -o $(BIN) ./cmd/chesslab

## test: Go tests, frontend type check and tests
test: test-go test-web

test-go:
	$(GO) test ./...

test-web: web/node_modules/.package-lock.json
	$(NPM) --prefix web run typecheck
	$(NPM) --prefix web test

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal web/*.go

clean:
	rm -rf bin web/dist
