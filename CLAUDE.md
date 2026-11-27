# Chess Lab — CLAUDE.md

## Project

An open source chess analysis web app. Runs locally, single user (binds to 127.0.0.1, no auth).
Two features:

1. **Opening repertoire**: build a repertoire (white and/or black) and review it in random order, Chessbook-style.
2. **Multi-engine analysis**: analyze a game move by move with several engines at the same time. Each engine shows its suggestion as an arrow in its own color (e.g. green = Stockfish, red = Leela). Every engine is configurable (threads, hash, depth/time/nodes, MultiPV) and can be turned off.

Top priority: **performance and lightness**. The frontend doesn't need to be pretty, it needs to be fast.

## Git rules (strict)

- **Never push.** No `git push`, no force push, no creating remotes, no opening PRs. I push myself.
- **No co-author or attribution.** Never add `Co-Authored-By` trailers, "Generated with Claude Code" lines or any other AI attribution to commits, PRs, code comments or docs.
- Commit only when I ask. Small, focused commits with clear messages (imperative mood, e.g. `Add UCI info line parser`).
- Never commit engine binaries, neural network weights, local databases (`*.db`) or personal config. Keep them in `.gitignore`.

## Open source

- License: **GPL-3.0**. This is required, because `chessground` and `chessops` are GPL-3.0. Add a `LICENSE` file in phase 1.
- No hardcoded local paths or personal settings. Engine paths come from `config.toml`; ship a `config.example.toml` instead.
- Engines are not bundled. The README explains how to install Stockfish and lc0 (and where to get lc0 network weights).
- Keep the README up to date at the end of each phase: what the project does, how to install, how to run.

## Stack

- **Backend: Go (≥ 1.22)**
  - Standard library `net/http` (Go 1.22 routing patterns). No web framework.
  - SQLite via `modernc.org/sqlite` (no cgo), WAL mode. Migrations as embedded `.sql` files, applied on startup.
  - WebSocket: `github.com/coder/websocket`.
  - Engines driven over UCI via `os/exec` (stdin/stdout).
  - The built frontend is embedded in the binary (`embed`) → a single binary to run.
- **Frontend: strict TypeScript + Vite, no framework**
  - `chessground` (Lichess's board) for the board and arrows (`setAutoShapes` + custom brushes).
  - `chessops` for all chess logic: legal moves, FEN, SAN, PGN parsing **with variations**.
  - If vanilla UI gets painful, Preact is acceptable. Nothing heavier.

### Where chess logic lives

All chess logic lives **in the frontend** (chessops). The backend is almost chess-agnostic:
it stores FEN/UCI/SAN sent by the frontend and passes FENs to the engines.
The only chess logic in Go is FEN normalization into a position key (see below).
One chess library in the whole project = no behavior drift between two implementations.

## Layout

```
cmd/chesslab/main.go        entry point, config, server startup
internal/uci/               generic UCI client (one process = one client)
internal/engine/            engine registry, config, multi-engine orchestration
internal/analysis/          live analysis + full-game analysis, cache
internal/repertoire/        repertoires, review
internal/store/             SQLite, migrations/, hand-written SQL queries (no ORM)
internal/api/               HTTP + WebSocket handlers
web/                        Vite/TS frontend
testdata/fakeengine/        fake UCI engine for tests
config.example.toml         engine paths and default settings (copied to config.toml)
```

## Engines (internal/uci, internal/engine)

### UCI client

- One persistent process per engine, reused across analyses (never one process per request).
- Handshake: `uci` → wait for `uciok` → `setoption ...` → `isready` → `readyok`.
- New position: `position fen <fen>` then `go depth N` / `go movetime MS` / `go nodes N` / `go infinite`.
- **Changing position during an analysis**: send `stop`, **consume the `bestmove`**, then `isready`/`readyok`, and only then send the new position. Never send a position while a `go` is running.
- Parse `info` lines: `depth`, `seldepth`, `multipv`, `score cp|mate` (+ `lowerbound`/`upperbound`), `wdl` if available, `nodes`, `nps`, `time`, `pv`. Ignore unknown fields and `info string` lines gracefully.
- UCI scores are from the side to move → **normalize to White's point of view** before sending them to the frontend.
- Enable `UCI_ShowWDL` when the engine supports it.
- Every operation takes a `context.Context` (cancellation, timeouts). If an engine crashes or hangs: log it, restart it automatically, report the error to the frontend.

### Target engines

- **Stockfish**: options `Threads`, `Hash`, `MultiPV`.
- **Leela Chess Zero (lc0)**: the open source equivalent of AlphaZero (AlphaZero itself is not available). Options `WeightsFile` (network downloaded separately), `Backend` (depends on the machine: GPU if possible, otherwise CPU — very slow on CPU), `Threads`, `MinibatchSize`, `NNCacheSize`.
  - lc0 "depth" doesn't mean the same thing as Stockfish depth. For lc0, prefer a **nodes** or **time** limit.
- Optional later: **Maia** networks (lc0 with Maia weights) for human-like play.
- Keep it generic: any UCI engine declared in `config.toml` must work. Options shown in the UI come from what the engine announces during the handshake (`option name ... type ...`).

### Engine config

Persisted in SQLite (defaults read from `config.toml`):
`id`, `name`, `path`, `enabled`, `arrow_color`, `limit_type` (depth|movetime|nodes|infinite), `limit_value`, `multipv`, `threads`, `hash_mb`, `extra_options` (key/value map, e.g. `WeightsFile`, `Backend`).

### Resources

- All active engines run **in parallel** on the same machine: show a warning in the UI when the sum of `Threads` exceeds the core count (`runtime.NumCPU()`).
- Changing an engine setting applies without restarting the app (and restarts the process only when the option requires it).

## Feature 2: multi-engine analysis (internal/analysis)

### Live analysis

- The user pastes a PGN (parsed by chessops on the frontend) or plays moves on the board.
- Keyboard navigation (← → start/end). For each displayed position, the frontend sends the FEN to the backend, which starts all active engines.
- ~100 ms debounce on the frontend during fast navigation.
- Results stream over WebSocket and update the arrows and the engine panel.

### Display

- Thick arrow = the engine's best move, in its color. MultiPV lines 2-3 = thinner/more transparent arrows of the same color.
- When two engines suggest the same move, keep it readable (e.g. one shared arrow + a small marker) instead of two stacked arrows.
- Per-engine panel: name, on/off toggle, score (cp or mate, White's point of view), WDL if available, depth, nps, PV in SAN (UCI → SAN via chessops, first ~8 moves).
- One eval bar (main engine selectable).
- **Never re-render the whole board on each `info` message**: only `setAutoShapes` and the text panel.

### Cache

Table `analysis_cache`: key (`position_key`, `engine_id`, `settings_hash`) → best known result (depth/nodes, score, wdl, pv).
Going back to a position shows the cached result immediately, and only re-runs the analysis if a deeper search than the cached one is requested.

### Full-game analysis

- "Analyze whole game" button: every position is analyzed with a fixed limit (background job, progress over WS, cancellable).
- Output: eval graph and annotated moves (inaccuracy / mistake / blunder) based on the drop in win probability, using the Lichess formula:
  `win% = 50 + 50 * (2 / (1 + exp(-0.00368208 * cp)) - 1)`. Configurable thresholds.
- Analyzed games are saved (table `games`: PGN, date, metadata).

## Feature 1: repertoire (internal/repertoire)

### Data model

- `repertoires`: `id`, `name`, `color` (white|black).
- `repertoire_moves`: `repertoire_id`, `from_key`, `uci`, `san`, `to_key`, `is_user_move`, `comment`, `created_at`.
- `position_key` = the first 4 FEN fields (pieces, side to move, castling, en passant), without move counters. Transpositions are handled naturally: the repertoire is a **graph** of positions, not a tree.
- Normally one "user" move per position (alternatives can be allowed, but one is marked as main). Opponent moves can have as many branches as needed.

### Building

- Play moves on the board in edit mode → they're added to the repertoire.
- PGN import **with variations** (chessops/pgn): the frontend walks the tree and sends the move list to the backend in a single batch.
- Explorer view: from the current position, list repertoire moves, delete a branch, add comments.
- Handy bonus: show engine arrows in build mode too (reuses feature 2).

### Review

Two modes:

1. **Random positions**: build the list of all positions where it's the user's turn and the repertoire has a move. Random order (Fisher-Yates shuffle). For each card: show the position (animating the last opponent move), the user plays.
2. **Random lines** (Chessbook-style): start from the root (or a chosen position). The opponent picks randomly among its repertoire branches, the user must play their move each time, until the end of the line.

In both modes:
- Review can be restricted to a subtree (starting from a position).
- Correct move → next. Wrong move → show the correct move with an arrow, the card comes back later in the session.
- Per-position stats (table `review_stats`): `attempts`, `failures`, `last_reviewed_at`. Design these columns so spaced repetition (SM-2 or FSRS) can be added later without a heavy migration.

## WebSocket protocol

A single `/ws` endpoint. JSON messages with a `type` field.

Client → server:
- `{"type":"analyze","req_id":N,"fen":"...","engines":["sf","lc0"]}` (`engines` optional = all active ones)
- `{"type":"stop"}`

Server → client:
- `{"type":"info","req_id":N,"engine":"sf","multipv":1,"depth":24,"score":{"cp":35},"wdl":[...],"nodes":...,"nps":...,"pv":["e2e4",...]}`
- `{"type":"bestmove","req_id":N,"engine":"sf","move":"e2e4"}`
- `{"type":"error","engine":"lc0","message":"..."}`
- `{"type":"job_progress", ...}` for full-game analysis

Rules:
- `req_id` lets the frontend drop messages for a stale position.
- **Server-side throttle**: coalesce `info` messages and send at most ~10 per second per engine (keep the latest value per `multipv`).

The REST API (`/api/...`) handles everything else: repertoire CRUD, imports, engine config, games.

## Performance checklist

- Persistent engine processes, never restarted without reason.
- WS message throttling, navigation debounce.
- No heavy framework on the frontend, minimal bundle, no UI library.
- During analysis, only arrows and text change.
- SQLite in WAL mode, queries indexed on `position_key`.
- No leaking goroutines: each analysis has its own `context`, cancelled when the position changes.

## Commands

```
make dev        # Go server + Vite in parallel (Vite proxies /api and /ws to Go)
make build      # build the frontend, then the Go binary with the frontend embedded
make test       # go test ./... + frontend tests
go vet ./...
```

(Create these in phase 1 if they don't exist yet.)

## Conventions

- All code, comments, commit messages and docs in English.
- Go: standard library first, `gofmt`, `go vet`, wrapped errors (`fmt.Errorf("...: %w", err)`), no global state, table-driven tests.
- The UCI client is tested with the fake engine in `testdata/fakeengine/` (a small Go program that mimics UCI, including a crash and a slow response). Tests must not depend on Stockfish being installed.
- TypeScript in `strict` mode.
- Ask before adding any new dependency, and check its license is GPL-3.0 compatible.

## Out of scope

No React/Next/Angular, no ORM, no user accounts, no mandatory Docker, no WebAssembly engines in the browser (engines run natively on the server, that's the point).

## Roadmap

Work phase by phase. **At the end of each phase: stop, summarize what works, and wait for my approval before starting the next one.**

1. **Skeleton**: Go server, embedded Vite frontend, playable chessground board with legal moves (chessops), SQLite + migrations, `make dev`/`make build`, `LICENSE`, README, `.gitignore`, `config.example.toml`.
2. **UCI + Stockfish only**: UCI client tested with the fake engine, live analysis of a position, arrow + panel, WebSocket with throttling.
3. **Multi-engine**: registry, config UI (on/off, color, limits, threads, hash, MultiPV, engine-specific options), lc0, resource warning.
4. **Game analysis**: PGN import, navigation, cache, full-game analysis, eval graph, annotations.
5. **Repertoire — building**: data model, editing on the board, PGN import with variations, explorer.
6. **Repertoire — review**: both modes, stats.
7. **Bonus**: spaced repetition, game import from Lichess/Chess.com, Maia.
