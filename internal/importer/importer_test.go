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

func TestStreamLichessFilters(t *testing.T) {
	c, gotURL := newLichess(t, http.StatusOK, lichessNDJSON)
	var games []Summary
	err := c.StreamLichess(context.Background(), Query{User: "alice", Max: 5000, Color: "black", Speeds: []string{"bullet", "classical"}},
		func(s Summary) error { games = append(games, s); return nil })
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"max=5000", "color=black", "perfType=ultraBullet%2Cbullet%2Cclassical%2Ccorrespondence"} {
		if !strings.Contains(*gotURL, want) {
			t.Errorf("request URL %s lacks %s", *gotURL, want)
		}
	}
	if len(games) != 2 {
		t.Errorf("got %d games", len(games))
	}

	// emit errors stop the stream.
	stop := errors.New("stop")
	n := 0
	err = c.StreamLichess(context.Background(), Query{User: "alice", Max: 10}, func(Summary) error { n++; return stop })
	if !errors.Is(err, stop) || n != 1 {
		t.Errorf("err = %v after %d games", err, n)
	}

	for _, q := range []Query{{User: "alice", Color: "green"}, {User: "alice", Speeds: []string{"hyper"}}, {User: "a"}} {
		if err := c.StreamLichess(context.Background(), q, func(Summary) error { return nil }); err == nil {
			t.Errorf("query %+v accepted", q)
		}
	}
}

func TestStreamChessComFilters(t *testing.T) {
	// Five monthly archives (more than the 3 read for "recent games"), two
	// games each: alice as White in blitz, as Black in daily.
	months := []string{"2026/07", "2026/08", "2026/09", "2026/10", "2026/11"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pub/player/alice/games/archives" {
			var urls []string
			for _, m := range months {
				urls = append(urls, fmt.Sprintf("%q", "https://api.chess.com/pub/player/alice/games/"+m))
			}
			fmt.Fprintf(w, `{"archives":[%s]}`, strings.Join(urls, ","))
			return
		}
		for i, m := range months {
			if r.URL.Path == "/pub/player/alice/games/"+m {
				white := fmt.Sprintf(`{"url":"https://www.chess.com/game/live/%d","pgn":"1. e4 *","end_time":%d,"time_class":"blitz","rules":"chess","white":{"username":"Alice","result":"win"},"black":{"username":"bob","result":"resigned"}}`, 10*i, 1700000000+10*i)
				black := fmt.Sprintf(`{"url":"https://www.chess.com/game/daily/%d","pgn":"1. d4 *","end_time":%d,"time_class":"daily","rules":"chess","white":{"username":"bob","result":"win"},"black":{"username":"alice","result":"timeout"}}`, 10*i+1, 1700000001+10*i)
				fmt.Fprintf(w, `{"games":[%s,%s]}`, white, black)
				return
			}
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := New()
	c.ChessComURL = srv.URL

	tests := []struct {
		name string
		q    Query
		want int
		ids  string
	}{
		{"all games, all archives", Query{User: "alice", Max: 100}, 10, ""},
		{"as black only", Query{User: "alice", Max: 100, Color: "black"}, 5, "41 31 21 11 1"},
		{"blitz only", Query{User: "alice", Max: 100, Speeds: []string{"blitz"}}, 5, "40 30 20 10 0"},
		{"classical = daily", Query{User: "alice", Max: 100, Color: "black", Speeds: []string{"classical"}}, 5, ""},
		{"stops at max", Query{User: "alice", Max: 3, Color: "white"}, 3, "40 30 20"},
		{"no match", Query{User: "alice", Max: 100, Color: "white", Speeds: []string{"bullet"}}, 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ids []string
			err := c.StreamChessCom(context.Background(), tt.q, func(s Summary) error { ids = append(ids, s.ID); return nil })
			if err != nil {
				t.Fatal(err)
			}
			if len(ids) != tt.want || (tt.ids != "" && strings.Join(ids, " ") != tt.ids) {
				t.Errorf("ids = %v", ids)
			}
		})
	}
	// "Recent games" still reads only the last 3 months.
	recent, err := c.ChessCom(context.Background(), "alice", 50)
	if err != nil || len(recent) != 6 {
		t.Errorf("recent = %d games, %v", len(recent), err)
	}
}
