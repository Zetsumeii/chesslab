package importer

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Synthetic responses shaped like the real APIs.
const lichessNDJSON = `{"id":"g1","variant":"standard","speed":"blitz","createdAt":1700000000000,"status":"mate","winner":"white","players":{"white":{"user":{"name":"alice"},"rating":1900},"black":{"user":{"name":"bob"},"rating":1850}},"pgn":"[White \"alice\"]\n\n1. e4 e5 1-0"}
{"id":"g2","variant":"chess960","speed":"blitz","createdAt":1700000000000,"status":"mate","winner":"black","players":{"white":{"user":{"name":"alice"}},"black":{"user":{"name":"bob"}}},"pgn":"x"}
{"id":"g3","variant":"standard","speed":"rapid","createdAt":1700000000000,"status":"draw","players":{"white":{"aiLevel":3},"black":{"user":{"name":"alice"},"rating":1900}},"pgn":"[Result \"1/2-1/2\"]\n\n1. d4 1/2-1/2"}
{"id":"g4","variant":"standard","speed":"blitz","createdAt":1700000000000,"status":"aborted","players":{"white":{},"black":{}},"pgn":"*"}
`

func newLichess(t *testing.T, status int, body string) (*Client, *string) {
	t.Helper()
	var gotURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURL = r.URL.String()
		if r.Header.Get("User-Agent") == "" {
			t.Error("no User-Agent")
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	c := New()
	c.LichessURL = srv.URL
	return c, &gotURL
}

func TestLichess(t *testing.T) {
	c, gotURL := newLichess(t, http.StatusOK, lichessNDJSON)
	games, err := c.Lichess(context.Background(), "alice", 999)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(*gotURL, "/api/games/user/alice?") || !strings.Contains(*gotURL, "max=50") || !strings.Contains(*gotURL, "pgnInJson=true") {
		t.Errorf("request URL = %s", *gotURL)
	}
	if len(games) != 2 { // chess960 and aborted games skipped
		t.Fatalf("got %d games: %+v", len(games), games)
	}
	g := games[0]
	if g.ID != "g1" || g.White != "alice" || g.BlackElo != 1850 || g.Result != "1-0" || g.Date != "2023.11.14" || g.Speed != "blitz" || !strings.Contains(g.PGN, "1. e4") {
		t.Errorf("game = %+v", g)
	}
	if games[1].White != "Stockfish level 3" || games[1].Result != "1/2-1/2" {
		t.Errorf("game 2 = %+v", games[1])
	}
}

func TestLichessErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		user   string
		want   error
	}{
		{"not found", http.StatusNotFound, "ghost", ErrUserNotFound},
		{"rate limited", http.StatusTooManyRequests, "alice", ErrRateLimited},
		{"invalid user", http.StatusOK, "../admin", ErrInvalidUser},
		{"too short", http.StatusOK, "a", ErrInvalidUser},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newLichess(t, tt.status, "")
			if _, err := c.Lichess(context.Background(), tt.user, 10); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
	c, _ := newLichess(t, http.StatusOK, "{not json")
	if _, err := c.Lichess(context.Background(), "alice", 10); err == nil {
		t.Error("accepted a malformed response")
	}
}

func chessComGameJSON(n int, rules, white, black string) string {
	return fmt.Sprintf(`{"url":"https://www.chess.com/game/live/%d","pgn":"[Event \"Live\"]\n\n1. e4 *","end_time":%d,"time_class":"blitz","rules":"%s","white":{"username":"Alice","rating":2000,"result":"%s"},"black":{"username":"bob","rating":1990,"result":"%s"}}`,
		n, 1700000000+n, rules, white, black)
}

func TestChessCom(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/pub/player/alice/games/archives":
			fmt.Fprint(w, `{"archives":["https://api.chess.com/pub/player/alice/games/2026/09","https://api.chess.com/pub/player/alice/games/2026/10","https://api.chess.com/pub/player/alice/games/2026/11"]}`)
		case "/pub/player/alice/games/2026/11":
			fmt.Fprintf(w, `{"games":[%s,%s]}`, chessComGameJSON(3, "chess", "win", "resigned"), chessComGameJSON(4, "chess960", "win", "checkmated"))
		case "/pub/player/alice/games/2026/10":
			fmt.Fprintf(w, `{"games":[%s,%s]}`, chessComGameJSON(1, "chess", "agreed", "agreed"), chessComGameJSON(2, "chess", "timeout", "win"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New()
	c.ChessComURL = srv.URL

	games, err := c.ChessCom(context.Background(), "Alice", 3) // lower-cased in the URL
	if err != nil {
		t.Fatal(err)
	}
	var ids, results []string
	for _, g := range games {
		ids = append(ids, g.ID)
		results = append(results, g.Result)
	}
	// Newest first, across archives, chess960 skipped, stops at max.
	if strings.Join(ids, ",") != "3,2,1" || strings.Join(results, ",") != "1-0,0-1,1/2-1/2" {
		t.Errorf("ids = %v, results = %v", ids, results)
	}
	if games[0].White != "Alice" || games[0].BlackElo != 1990 || games[0].Speed != "blitz" || games[0].URL != "https://www.chess.com/game/live/3" {
		t.Errorf("game = %+v", games[0])
	}
	for _, p := range paths {
		if strings.HasSuffix(p, "2026/09") {
			t.Error("read an archive older than needed")
		}
	}

	if _, err := c.ChessCom(context.Background(), "ghost", 3); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("unknown user: err = %v", err)
	}
}

func TestArchivePath(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.chess.com/pub/player/a/games/2026/11":         "2026/11",
		"https://evil.example/x":                                   "",
		"https://api.chess.com/pub/player/a/games/2026/11/../../x": "",
	} {
		got, ok := archivePath(in)
		if got != want || ok != (want != "") {
			t.Errorf("archivePath(%q) = %q, %v", in, got, ok)
		}
	}
}
