package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/uci/ucitest"
)

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

var fakeEngine string

func TestMain(m *testing.M) { ucitest.Main(m, &fakeEngine) }

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := engine.Def{ID: "sf", Name: "Fake", Path: fakeEngine, Enabled: true, ArrowColor: "#15781b",
		LimitType: engine.LimitDepth, LimitValue: 2, MultiPV: 1}
	d.Normalize()
	e := engine.New(d, log)
	srv := httptest.NewServer(New(log, fakeDB{}, []*engine.Engine{e}, nil))
	t.Cleanup(func() {
		srv.Close()
		e.Close()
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
	resp, err := http.Get(srv.URL + "/api/engines")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0]["id"] != "sf" || got[0]["arrow_color"] != "#15781b" || got[0]["path"] != nil {
		t.Errorf("engines = %v", got)
	}
}
