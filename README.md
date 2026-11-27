# Chess Lab

A local, open source chess analysis web app, built for speed and a small footprint.

- **Opening repertoire**: build a white and/or black repertoire, then review it in random order.
- **Multi-engine analysis**: analyze positions with several UCI engines at once (e.g. Stockfish and
  Leela Chess Zero). Each engine draws its suggestions as arrows in its own color.

Chess Lab runs on your machine as a single binary and listens on `127.0.0.1` only. There are no
accounts and no cloud. Engines run natively on your computer.

## Status

Early development. Working today:

- A playable board with legal moves, undo, flip and FEN input.
- Live analysis of the current position with the UCI engines declared in `config.toml`: the best
  move as a thick arrow in the engine's color (lines 2-3 as thinner arrows), score, WDL, depth,
  speed and the principal variations in SAN, plus an eval bar.

Coming next: per-engine settings in the UI, PGN import and full-game analysis, then repertoires.

## Usage

Play moves by dragging pieces. Analysis restarts on every new position.

| Key | Action |
| --- | --- |
| Backspace | undo the last move |
| f | flip the board |
| a | toggle engine analysis |

Scores are always from White's point of view.

## Requirements

- [Go](https://go.dev/dl/) 1.26 or newer
- [Node.js](https://nodejs.org/) 22 or newer, with npm (only needed to build the frontend)
- `make`
- One or more UCI chess engines for analysis. See [Engines](#engines).

## Install and run

```sh
git clone <repository-url> chesslab
cd chesslab
cp config.example.toml config.toml   # then edit engine paths
make build
./bin/chesslab                       # open http://127.0.0.1:8080
```

`bin/chesslab` is self-contained: the frontend is embedded in it. It reads `config.toml` from the
current directory (or the file given with `-config path/to/config.toml`) and creates the SQLite
database (`chesslab.db` by default) on first run. If there is no `config.toml`, it starts with the
defaults.

## Configuration

All settings live in `config.toml`. See `config.example.toml` for every option. The main ones:

- `[server] addr`: listen address. It must be a loopback address, because the app has no
  authentication.
- `[database] path`: SQLite database file.
- `[[engines]]`: one block per UCI engine: path, arrow color, search limit (`depth`, `movetime`,
  `nodes` or `infinite`), MultiPV, threads, hash, and any extra UCI options.

## Engines

Engines are not bundled. Install the ones you want and point `config.toml` at them.

### Stockfish

- Arch Linux: `sudo pacman -S stockfish`
- Debian/Ubuntu: `sudo apt install stockfish`
- macOS: `brew install stockfish`
- Windows and others: download from <https://stockfishchess.org/download/>

### Leela Chess Zero (lc0)

lc0 is a neural network engine, the open source counterpart of AlphaZero.

1. Install lc0 from <https://lczero.org/play/download/> (or `brew install lc0`, or the AUR package).
2. Download a network weights file from <https://lczero.org/play/networks/bestnets/> and set its
   path as `WeightsFile` under the engine's `extra_options`.
3. Choose a `Backend`: a GPU backend (`cuda-auto`, `opencl`, `metal`, ...) if your machine has a
   supported GPU, otherwise `eigen` or `blas`. lc0 is very slow on CPU.

For lc0, limit the search by `nodes` or `movetime` rather than `depth`: lc0's depth doesn't mean
the same thing as Stockfish's.

## Development

```sh
make dev     # Go server on :8080 + Vite dev server; open http://127.0.0.1:5173
make test    # Go tests, frontend type check and tests
make vet     # go vet
make build   # production build: bin/chesslab
```

Tests don't need any engine installed: they use a small fake UCI engine
(`testdata/fakeengine`) that can also simulate crashes and hangs.

Vite proxies `/api` and `/ws` to the Go server. Set `CHESSLAB_BACKEND` if the Go server isn't on
`http://127.0.0.1:8080`. Plain `go build` (without `-tags embedui`) produces a binary without the
frontend, which is what `make dev` uses.

Layout:

```
cmd/chesslab/       entry point, config loading, server startup
internal/api/       HTTP and WebSocket handlers
internal/uci/       generic UCI client (one engine process per client)
internal/engine/    engine definitions, process lifecycle (auto-restart after a crash)
internal/analysis/  live analysis sessions, info throttling, score normalization
internal/store/     SQLite, embedded migrations, queries
testdata/fakeengine fake UCI engine used by the tests
web/                TypeScript + Vite frontend (chessground board, chessops rules)
```

## License

GPL-3.0-or-later. See [LICENSE](LICENSE). Chess Lab uses
[chessground](https://github.com/lichess-org/chessground) and
[chessops](https://github.com/niklasf/chessops), both GPL-3.0.
