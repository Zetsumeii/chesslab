# Chess Lab

A local, open source chess analysis web app, built for speed and a small footprint.

- **Opening repertoire**: build a white and/or black repertoire, then review it in random order.
- **Multi-engine analysis**: analyze positions with several UCI engines at once (e.g. Stockfish and
  Leela Chess Zero). Each engine draws its suggestions as arrows in its own color.

Chess Lab runs on your machine as a single binary and listens on `127.0.0.1` only. There are no
accounts and no cloud. Engines run natively on your computer.

## Status

Early development. Working today:

- **Games**: paste a PGN (or open a `.pgn` file), or fetch a player's recent games from
  **Lichess** or **Chess.com** by username. Opened games are saved and listed under "Saved
  games". Navigate with the arrow keys; playing another move inside a game starts a side line
  ("Back to game" returns to it).
- **Live analysis** with several UCI engines in parallel (e.g. Stockfish and lc0): each engine's
  best move is a thick arrow in its color (lines 2-3 as thinner arrows); when engines agree, one
  arrow is drawn with colored dots for the engines that chose it. The panel shows score, WDL,
  depth, speed and the lines in SAN; an eval bar follows the engine of your choice.
- **Analysis cache**: results are stored per position, engine and settings. Going back to a
  position shows the best known result instantly, and the engine only runs again if a deeper
  search is configured.
- **Full-game analysis**: "Analyze game" evaluates every position with the eval bar engine at a
  fixed limit (cancellable, with progress), draws an eval graph (click it to jump to a position)
  and marks inaccuracies (?!), mistakes (?) and blunders (??) by the drop in winning chances
  (Lichess formula; thresholds are configurable). The result is saved with the game.
- **Engine settings** in the UI (⚙ next to each engine) and an ON/OFF switch per engine (or keys
  1-9): arrow color, search limit, lines (MultiPV), threads, hash, and every option the engine
  announces (e.g. lc0's `Backend`). Changes apply immediately, without restarting the engine. A
  warning shows when the enabled engines use more threads than you have CPU cores.

- **Opening repertoires** (Repertoire tab, key `r`): create White or Black repertoires, add
  moves by playing them on the board ("Add the moves I play") or by importing a PGN with all its
  variations. The repertoire is a graph of positions, so transpositions are shared. The explorer
  lists the repertoire moves from the current position (your main move, alternatives, prepared
  replies) with arrows on the board; mark a main move, comment moves, or delete a branch (lines
  still reachable through a transposition are kept). Engine analysis keeps working while you build.
- **Annotations**: besides comments (✎), moves take the usual symbols (the `!?` button): move
  quality (! ? !! ?? !? ?! □), assessment (= ∞ ⩲ ⩱ ± ∓ +− −+) and a few others (N novelty,
  ↑ initiative, → attack, ⇆ counterplay, ⨀ zugzwang). Symbols and comments in imported PGNs are
  kept (an import never overwrites symbols you set). Reviews show them: an opponent move's note
  as it is played, yours only once you've played it (or after a miss).

- **Repertoire review** (from the Repertoire tab), optionally restricted to the part after the
  current position:
  - *Positions*: every position where you have a move, once, in random order. The opponent's last
    move is animated, then you play.
  - *Lines*: each of your lines once, in random order; the opponent picks among your prepared
    replies (toward lines not played yet), you play your moves until the line ends. A line
    follows your main moves; lines reached by transposition count once.

  Any of your repertoire moves counts as correct (you're told when it isn't the main one). A wrong
  move is taken back and the expected move is shown with an arrow; you play it to continue, and
  the position comes back later in the session. Engines and arrows are hidden while reviewing.
  Each position keeps statistics (reviews, misses, last review), shown in the explorer.
- **Player books** (Players tab, key `p`): fetch a player's games from Lichess or Chess.com,
  choosing the number of games, the depth (in moves), the colors and the time controls. One book
  is built per color: at each position, the moves played with how often and how the player
  scored. The board is oriented to the player's side (flipped for their Black book). "Copy to
  repertoire" turns the moves played at least N times into a repertoire to study, and line reviews
  of your own repertoire can make the opponent play like that player (weighted by how often they
  chose each reply), to prepare against them. Only the counts are kept, not the games.
- **Spaced repetition**: every review answer schedules the position's next review with
  [FSRS-6](https://github.com/open-spaced-repetition/py-fsrs) (default parameters, 90% target
  retention; right = Good, wrong = Again). "Due" reviews the positions scheduled for today, most
  overdue first, then up to 20 new ones. The explorer shows when a position is next due.
- **Maia** (lc0 with Maia weights, human-like play): with lc0's `VerboseMoveStats` option on, the
  engine panel shows each move's probability ("Move odds": for Maia, how likely a human of that
  rating is to play it). In line reviews, the opponent can pick among your prepared replies
  weighted by those odds ("opponent: like Maia 1500"), so you practice what you'll actually face.

## Usage

Play moves by dragging pieces. Analysis restarts on every new position.

| Key | Action |
| --- | --- |
| ← / → | previous / next move |
| Home / ↑, End / ↓ | start / end of the game |
| Backspace | take back (inside a loaded game: step back) |
| o | open a game |
| r | switch between Analysis and Repertoire |
| p | switch to the Players tab |
| h / Esc | during a review: show the answer / stop |
| f | flip the board |
| a | toggle engine analysis |
| 1-9 | turn engine 1-9 on or off (in panel order) |

Scores are always from White's point of view.

Fetching games sends only the username you type to lichess.org or api.chess.com. Only standard
chess games are listed.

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

### With Nix

The repository is a flake (on NixOS or with Nix and flakes enabled):

```sh
cp config.example.toml config.toml   # then edit engine paths
nix run                              # build and start; open http://127.0.0.1:8080
nix build                            # or just build: ./result/bin/chesslab
nix develop                          # shell with Go, Node.js and make, for `make dev` / `make test`
nix flake check                      # run the Go tests
```

The flake pins the dependencies by hash. After changing `go.mod`/`go.sum` or
`web/package-lock.json`, update `vendorHash` or `npmDepsHash` in `flake.nix` (the build error prints
the new value).

`bin/chesslab` is self-contained: the frontend is embedded in it. It reads `config.toml` from the
current directory (or the file given with `-config path/to/config.toml`) and creates the SQLite
database (`chesslab.db` by default) on first run. If there is no `config.toml`, it starts with the
defaults.

## Configuration

`config.toml` declares the server, the database and the engines. See `config.example.toml` for every
option. The main ones:

- `[server] addr`: listen address. It must be a loopback address, because the app has no
  authentication.
- `[database] path`: SQLite database file.
- `[[engines]]`: one block per UCI engine: path, arrow color, search limit (`depth`, `movetime`,
  `nodes` or `infinite`), MultiPV, threads, hash, and any extra UCI options.

The engine settings in `config.toml` are defaults. Once you change an engine's settings in the UI,
they are saved in the database and take precedence; "Reset to config.toml" in the engine's settings
restores the defaults. The engine binary path is only ever read from `config.toml`. To add or remove
an engine, edit `config.toml` and restart.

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
4. Other useful lc0 options: `MinibatchSize` and `NNCacheSize` (performance tuning). They can be set
   in `extra_options` or in the engine's settings in the UI.

For lc0, limit the search by `nodes` or `movetime` rather than `depth`: lc0's depth doesn't mean
the same thing as Stockfish's.

### Maia

[Maia](https://github.com/CSSLab/maia-chess) networks make lc0 predict human moves at a given
rating (1100 to 1900).

1. Install lc0 (see above) and download a Maia network (e.g. `maia-1500.pb.gz`) from the
   maia-chess repository.
2. Declare it as an engine in `config.toml` (see the Maia block in `config.example.toml`): `path`
   to lc0, `WeightsFile` to the Maia network, `limit_type = "nodes"` with `limit_value = 1` (Maia
   is meant to run without search), and `VerboseMoveStats = "true"` to get move probabilities.
3. lc0 applies a policy temperature to these probabilities (option `PolicyTemperature` in lc0's
   flag documentation; check the engine's settings dialog for the name in your version). A value
   of 1 gives the network's raw probabilities.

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
internal/engine/    engine definitions and registry, process lifecycle (auto-restart, live settings)
internal/analysis/  live analysis, analysis cache, full-game analysis jobs, info throttling
internal/importer/  Lichess and Chess.com game fetching (recent games, filtered streams)
internal/repertoire/ repertoire rules: user moves, validation, branch deletion, reviews
internal/srs/       FSRS-6 spaced repetition scheduler
internal/store/     SQLite, embedded migrations, queries
testdata/fakeengine fake UCI engine used by the tests
web/                TypeScript + Vite frontend (chessground board, chessops rules)
```

## License

GPL-3.0-or-later. See [LICENSE](LICENSE). Chess Lab uses
[chessground](https://github.com/lichess-org/chessground) and
[chessops](https://github.com/niklasf/chessops), both GPL-3.0.
