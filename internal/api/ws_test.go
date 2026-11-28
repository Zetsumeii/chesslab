package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/importer"
	"github.com/Zetsumeii/chesslab/internal/store"
	"github.com/Zetsumeii/chesslab/internal/uci/ucitest"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var fakeEngine string

func TestMain(m *testing.M) { ucitest.Main(m, &fakeEngine) }

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defs := []engine.Def{
		{ID: "sf", Name: "Fake", Path: fakeEngine, Enabled: true, ArrowColor: "#15781b",
			LimitType: engine.LimitDepth, LimitValue: 2, MultiPV: 1},
		{ID: "lc0", Name: "Fake Leela", Path: fakeEngine, Enabled: false, ArrowColor: "#882020",
			LimitType: engine.LimitNodes, LimitValue: 2000, MultiPV: 1},
	}
	reg, err := engine.NewRegistry(ctx, defs, st, log)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Deps{Log: log, DB: st, Registry: reg, Importer: fakeImporter{}}))
	t.Cleanup(func() {
		srv.Close()
		reg.Close()
		st.Close()
	})
	return srv
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

// readUntil reads messages until one has the wanted type.
func readUntil(t *testing.T, conn *websocket.Conn, typ string) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for {
		var m map[string]any
		if err := wsjson.Read(ctx, conn, &m); err != nil {
			t.Fatalf("waiting for %q: %v", typ, err)
		}
		if m["type"] == typ {
			return m
		}
	}
}

func TestWSAnalyze(t *testing.T) {
	conn := dial(t, newTestServer(t))
	ctx := context.Background()

	if err := wsjson.Write(ctx, conn, map[string]any{"type": "analyze", "req_id": 5, "fen": startFEN}); err != nil {
		t.Fatal(err)
	}
	info := readUntil(t, conn, "info")
	if info["req_id"] != float64(5) || info["engine"] != "sf" || info["multipv"] != float64(1) {
		t.Errorf("info = %v", info)
	}
	if score, ok := info["score"].(map[string]any); !ok || score["cp"] == nil {
		t.Errorf("info score = %v", info["score"])
	}
	bm := readUntil(t, conn, "bestmove")
	if bm["req_id"] != float64(5) || bm["move"] != "e2e4" {
		t.Errorf("bestmove = %v", bm)
	}

	// Errors come back as messages, and the connection stays usable.
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "analyze", "req_id": 6, "fen": "bad"}); err != nil {
		t.Fatal(err)
	}
	if e := readUntil(t, conn, "error"); e["req_id"] != float64(6) {
		t.Errorf("error = %v", e)
	}
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "analyze", "req_id": 7, "fen": startFEN, "engines": []string{"sf"}}); err != nil {
		t.Fatal(err)
	}
	if bm := readUntil(t, conn, "bestmove"); bm["req_id"] != float64(7) {
		t.Errorf("bestmove = %v", bm)
	}
}

func TestWSRejectsCrossOrigin(t *testing.T) {
	srv := newTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if err == nil {
		t.Fatal("cross-origin websocket accepted")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("response = %v, want 403", resp)
	}
}

func TestListEngines(t *testing.T) {
	srv := newTestServer(t)
	var got struct {
		NumCPU  int              `json:"num_cpu"`
		Engines []map[string]any `json:"engines"`
	}
	doJSON(t, http.MethodGet, srv.URL+"/api/engines", "", http.StatusOK, &got)
	if got.NumCPU < 1 || len(got.Engines) != 2 || got.Engines[0]["id"] != "sf" || got.Engines[1]["enabled"] != false {
		t.Errorf("engines = %+v", got)
	}
}

func TestUpdateAndResetEngine(t *testing.T) {
	srv := newTestServer(t)
	body := `{"name":"Leela","enabled":true,"arrow_color":"#0000ff","limit_type":"nodes","limit_value":500,
		"multipv":2,"threads":3,"hash_mb":0,"extra_options":{"Backend":"cuda"}}`
	var v map[string]any
	doJSON(t, http.MethodPut, srv.URL+"/api/engines/lc0", body, http.StatusOK, &v)
	if v["enabled"] != true || v["arrow_color"] != "#0000ff" || v["effective_threads"] != float64(3) || v["path"] != fakeEngine {
		t.Errorf("updated = %v", v)
	}

	doJSON(t, http.MethodPut, srv.URL+"/api/engines/lc0", `{"multipv":99}`, http.StatusBadRequest, nil)
	doJSON(t, http.MethodPut, srv.URL+"/api/engines/nope", body, http.StatusNotFound, nil)
	doJSON(t, http.MethodPut, srv.URL+"/api/engines/lc0", `{"path":"/bin/sh"}`, http.StatusBadRequest, nil) // unknown field

	doJSON(t, http.MethodPost, srv.URL+"/api/engines/lc0/reset", "{}", http.StatusOK, &v)
	if v["enabled"] != false || v["arrow_color"] != "#882020" {
		t.Errorf("reset = %v", v)
	}
}

func TestEngineOptions(t *testing.T) {
	srv := newTestServer(t)
	var opts []map[string]any
	doJSON(t, http.MethodGet, srv.URL+"/api/engines/lc0/options", "", http.StatusOK, &opts)
	if len(opts) == 0 || opts[0]["name"] == nil || opts[0]["type"] == nil {
		t.Errorf("options = %v", opts)
	}
	doJSON(t, http.MethodGet, srv.URL+"/api/engines/nope/options", "", http.StatusNotFound, nil)
}

func TestSettings(t *testing.T) {
	srv := newTestServer(t)
	var got map[string]string
	doJSON(t, http.MethodGet, srv.URL+"/api/settings", "", http.StatusOK, &got)
	if len(got) != 0 {
		t.Errorf("settings = %v, want empty", got)
	}
	doJSON(t, http.MethodPut, srv.URL+"/api/settings/main_engine", `{"value":"lc0"}`, http.StatusNoContent, nil)
	doJSON(t, http.MethodPut, srv.URL+"/api/settings/other", `{"value":"x"}`, http.StatusNotFound, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/settings", "", http.StatusOK, &got)
	if got["main_engine"] != "lc0" {
		t.Errorf("settings = %v", got)
	}
}

func TestWritesRequireSameOriginJSON(t *testing.T) {
	srv := newTestServer(t)
	tests := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"cross-site fetch", map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, http.StatusForbidden},
		{"foreign origin", map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"form post", map[string]string{"Content-Type": "text/plain"}, http.StatusUnsupportedMediaType},
		{"same origin", map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "same-origin"}, http.StatusNoContent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/settings/main_engine", strings.NewReader(`{"value":"sf"}`))
			for k, v := range tt.headers {
				req.Header.Set(k, v)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tt.want {
				t.Errorf("status = %d, want %d", resp.StatusCode, tt.want)
			}
		})
	}
}

// doJSON performs a request and decodes the response into out (if non-nil).
func doJSON(t *testing.T, method, url, body string, wantStatus int, out any) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s %s: status = %d, want %d: %s", method, url, resp.StatusCode, wantStatus, b)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

type fakeImporter struct{}

func (fakeImporter) Lichess(_ context.Context, user string, limit int) ([]importer.Summary, error) {
	if user == "ghost" {
		return nil, importer.ErrUserNotFound
	}
	return []importer.Summary{{Source: "lichess", ID: "g1", White: user, PGN: "1. e4 *"}}, nil
}

func (fakeImporter) ChessCom(context.Context, string, int) ([]importer.Summary, error) {
	return nil, importer.ErrRateLimited
}

// StreamLichess: "ghost" doesn't exist, "flaky" fails after 2 games, others
// get min(max, 3) games; the query is echoed in the game ids.
func (fakeImporter) StreamLichess(_ context.Context, q importer.Query, emit func(importer.Summary) error) error {
	switch {
	case q.Color == "green":
		return errors.New("invalid color \"green\"")
	case q.User == "ghost":
		return importer.ErrUserNotFound
	}
	for i := 0; i < min(q.Max, 3); i++ {
		if q.User == "flaky" && i == 2 {
			return errors.New("upstream broke")
		}
		if err := emit(importer.Summary{Source: "lichess", ID: fmt.Sprintf("%s-%s-%s-%d", q.User, q.Color, strings.Join(q.Speeds, "+"), i), PGN: "1. e4 *"}); err != nil {
			return err
		}
	}
	return nil
}

func (fakeImporter) StreamChessCom(context.Context, importer.Query, func(importer.Summary) error) error {
	return nil // no game
}

// readStream GETs an NDJSON stream and returns its lines.
func readStream(t *testing.T, url string, wantStatus int) []map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != wantStatus {
		t.Fatalf("GET %s: status %d, want %d", url, resp.StatusCode, wantStatus)
	}
	var out []map[string]any
	dec := json.NewDecoder(resp.Body)
	for {
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			break
		}
		out = append(out, m)
	}
	return out
}

func TestStreamGames(t *testing.T) {
	srv := newTestServer(t)
	lines := readStream(t, srv.URL+"/api/import/lichess/alice/stream?max=10&color=black&speeds=blitz,rapid", http.StatusOK)
	if len(lines) != 3 || lines[0]["id"] != "alice-black-blitz+rapid-0" {
		t.Errorf("lines = %v", lines)
	}
	if lines := readStream(t, srv.URL+"/api/import/chesscom/alice/stream", http.StatusOK); len(lines) != 0 {
		t.Errorf("empty stream = %v", lines)
	}
	readStream(t, srv.URL+"/api/import/lichess/ghost/stream", http.StatusNotFound)
	readStream(t, srv.URL+"/api/import/lichess/alice/stream?color=green", http.StatusBadRequest)
	readStream(t, srv.URL+"/api/import/lichess/alice/stream?max=x", http.StatusBadRequest)
	readStream(t, srv.URL+"/api/import/fics/alice/stream", http.StatusNotFound)
	// A failure after some games ends the stream with an error line.
	lines = readStream(t, srv.URL+"/api/import/lichess/flaky/stream", http.StatusOK)
	if len(lines) != 3 || lines[2]["error"] != "upstream broke" {
		t.Errorf("flaky stream = %v", lines)
	}
}

func TestPlayerBookAPI(t *testing.T) {
	srv := newTestServer(t)
	body := fmt.Sprintf(`{"source":"lichess","username":"alice","color":"black","games":12,"max_plies":30,"speeds":"blitz",
		"moves":[{"from_key":%q,"uci":"e2e4","san":"e4","to_key":%q,"games":12,"wins":5,"draws":3,"losses":4}]}`, keyStart, keyE4)
	var created struct{ ID int64 }
	doJSON(t, http.MethodPost, srv.URL+"/api/player-books", body, http.StatusOK, &created)
	doJSON(t, http.MethodPost, srv.URL+"/api/player-books", strings.Replace(body, `"wins":5`, `"wins":50`, 1), http.StatusBadRequest, nil)
	doJSON(t, http.MethodPost, srv.URL+"/api/player-books", strings.Replace(body, `"black"`, `"red"`, 1), http.StatusBadRequest, nil)

	var books []map[string]any
	doJSON(t, http.MethodGet, srv.URL+"/api/player-books", "", http.StatusOK, &books)
	if len(books) != 1 || books[0]["username"] != "alice" || books[0]["color"] != "black" || books[0]["move_count"] != float64(1) {
		t.Errorf("books = %v", books)
	}
	base := fmt.Sprintf("%s/api/player-books/%d", srv.URL, created.ID)
	var moves []map[string]any
	doJSON(t, http.MethodGet, base+"/moves", "", http.StatusOK, &moves)
	if len(moves) != 1 || moves[0]["games"] != float64(12) || moves[0]["losses"] != float64(4) {
		t.Errorf("moves = %v", moves)
	}
	doJSON(t, http.MethodDelete, base, "", http.StatusNoContent, nil)
	doJSON(t, http.MethodGet, base+"/moves", "", http.StatusNotFound, nil)
}

func TestImport(t *testing.T) {
	srv := newTestServer(t)
	var games []map[string]any
	doJSON(t, http.MethodGet, srv.URL+"/api/import/lichess/alice?max=5", "", http.StatusOK, &games)
	if len(games) != 1 || games[0]["white"] != "alice" {
		t.Errorf("games = %v", games)
	}
	doJSON(t, http.MethodGet, srv.URL+"/api/import/lichess/ghost", "", http.StatusNotFound, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/import/chesscom/alice", "", http.StatusTooManyRequests, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/import/fics/alice", "", http.StatusNotFound, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/import/lichess/alice?max=x", "", http.StatusBadRequest, nil)
}

func TestGamesCRUD(t *testing.T) {
	srv := newTestServer(t)
	var saved struct{ ID int64 }
	body := `{"source":"pgn","pgn":"[White \"A\"]\n\n1. e4 *","white":"A","black":"B","white_elo":2100,"result":"*"}`
	doJSON(t, http.MethodPost, srv.URL+"/api/games", body, http.StatusOK, &saved)
	var again struct{ ID int64 }
	doJSON(t, http.MethodPost, srv.URL+"/api/games", body, http.StatusOK, &again)
	if saved.ID == 0 || again.ID != saved.ID {
		t.Errorf("ids = %d, %d; the same PGN must map to the same game", saved.ID, again.ID)
	}
	doJSON(t, http.MethodPost, srv.URL+"/api/games", `{"source":"lichess","pgn":"1. e4 *"}`, http.StatusBadRequest, nil) // no source_id
	doJSON(t, http.MethodPost, srv.URL+"/api/games", `{"source":"pgn","pgn":""}`, http.StatusBadRequest, nil)

	var list []map[string]any
	doJSON(t, http.MethodGet, srv.URL+"/api/games", "", http.StatusOK, &list)
	if len(list) != 1 || list[0]["white"] != "A" || list[0]["analyzed"] != false {
		t.Errorf("list = %v", list)
	}
	url := fmt.Sprintf("%s/api/games/%d", srv.URL, saved.ID)
	var g map[string]any
	doJSON(t, http.MethodGet, url, "", http.StatusOK, &g)
	if g["pgn"] != "[White \"A\"]\n\n1. e4 *" || g["white_elo"] != float64(2100) {
		t.Errorf("game = %v", g)
	}
	doJSON(t, http.MethodDelete, url, "", http.StatusNoContent, nil)
	doJSON(t, http.MethodGet, url, "", http.StatusNotFound, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/games/abc", "", http.StatusBadRequest, nil)
}

func TestWSGameJob(t *testing.T) {
	srv := newTestServer(t)
	conn := dial(t, srv)
	ctx := context.Background()

	var saved struct{ ID int64 }
	doJSON(t, http.MethodPost, srv.URL+"/api/games", `{"source":"pgn","pgn":"1. e4 *"}`, http.StatusOK, &saved)
	job := map[string]any{
		"type": "analyze_game", "req_id": 3, "engine": "sf", "game_id": saved.ID,
		"limit": map[string]any{"type": "depth", "value": 2},
		"fens":  []string{startFEN, "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq - 0 1"},
	}
	if err := wsjson.Write(ctx, conn, job); err != nil {
		t.Fatal(err)
	}
	p := readUntil(t, conn, "job_progress")
	if p["req_id"] != float64(3) || p["index"] != float64(0) || p["total"] != float64(2) || p["best"] != "e2e4" {
		t.Errorf("progress = %v", p)
	}
	if d := readUntil(t, conn, "job_done"); d["status"] != "done" {
		t.Errorf("done = %v", d)
	}
	var g map[string]any
	doJSON(t, http.MethodGet, fmt.Sprintf("%s/api/games/%d", srv.URL, saved.ID), "", http.StatusOK, &g)
	if g["analyzed"] != true {
		t.Errorf("game not marked analyzed: %v", g)
	}

	// Invalid job: reported as a failed job, connection stays usable.
	job["limit"] = map[string]any{"type": "infinite", "value": 0}
	job["req_id"] = 4
	if err := wsjson.Write(ctx, conn, job); err != nil {
		t.Fatal(err)
	}
	if d := readUntil(t, conn, "job_done"); d["status"] != "error" || d["req_id"] != float64(4) {
		t.Errorf("done = %v", d)
	}

	// Cancel a long job.
	job["limit"] = map[string]any{"type": "depth", "value": 100000}
	job["req_id"] = 5
	if err := wsjson.Write(ctx, conn, job); err != nil {
		t.Fatal(err)
	}
	if err := wsjson.Write(ctx, conn, map[string]any{"type": "cancel_job"}); err != nil {
		t.Fatal(err)
	}
	if d := readUntil(t, conn, "job_done"); d["status"] != "cancelled" || d["req_id"] != float64(5) {
		t.Errorf("done = %v", d)
	}
}

func TestEnginePolicy(t *testing.T) {
	srv := newTestServer(t)
	body := fmt.Sprintf(`{"fen":%q}`, startFEN)
	// lc0 (fake) doesn't report probabilities until VerboseMoveStats is on.
	doJSON(t, http.MethodPost, srv.URL+"/api/engines/lc0/policy", body, http.StatusBadRequest, nil)
	settings := `{"name":"Maia","enabled":true,"arrow_color":"#882020","limit_type":"nodes","limit_value":1,
		"multipv":1,"threads":0,"hash_mb":0,"extra_options":{"VerboseMoveStats":"true"}}`
	doJSON(t, http.MethodPut, srv.URL+"/api/engines/lc0", settings, http.StatusOK, nil)
	var got struct {
		Moves []struct {
			UCI string  `json:"uci"`
			P   float64 `json:"p"`
		} `json:"moves"`
	}
	doJSON(t, http.MethodPost, srv.URL+"/api/engines/lc0/policy", body, http.StatusOK, &got)
	if len(got.Moves) != 4 || got.Moves[0].UCI != "e2e4" || got.Moves[0].P != 45.5 || got.Moves[3].UCI != "e1h1" {
		t.Errorf("policy = %+v", got.Moves)
	}
	doJSON(t, http.MethodPost, srv.URL+"/api/engines/lc0/policy", `{"fen":"junk"}`, http.StatusBadGateway, nil)
	doJSON(t, http.MethodPost, srv.URL+"/api/engines/nope/policy", body, http.StatusNotFound, nil)
}
