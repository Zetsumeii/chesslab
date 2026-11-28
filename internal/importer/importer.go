// Package importer fetches a player's games from Lichess and Chess.com
// through their public APIs. Only the username (and the filters) are sent.
package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	// ErrUserNotFound means the site has no such player.
	ErrUserNotFound = errors.New("user not found")
	// ErrRateLimited means the site asked us to slow down.
	ErrRateLimited = errors.New("rate limited by the site, try again in a minute")
	// ErrInvalidUser means the username can't be valid on either site.
	ErrInvalidUser = errors.New("invalid username")
)

// MaxGames bounds how many games a "recent games" request returns.
const MaxGames = 50

// MaxStream bounds how many games one streamed request returns.
const MaxStream = 10000

// Speeds are the time control filters, as named in Query.Speeds.
var Speeds = []string{"bullet", "blitz", "rapid", "classical"}

// Query selects a player's games.
type Query struct {
	User string
	// Max is the number of games wanted (newest first).
	Max int
	// Color keeps only games where User played this color ("white" or
	// "black"); empty keeps both.
	Color string
	// Speeds keeps only these time controls (see Speeds); empty keeps all.
	// "classical" includes correspondence (Lichess) and daily (Chess.com).
	Speeds []string
	// maxArchives bounds the Chess.com monthly archives read (0 = all).
	maxArchives int
}

func (q Query) validate(limit int) (Query, error) {
	if !userPattern.MatchString(q.User) {
		return q, ErrInvalidUser
	}
	if q.Color != "" && q.Color != "white" && q.Color != "black" {
		return q, fmt.Errorf("invalid color %q", q.Color)
	}
	for _, s := range q.Speeds {
		if !slices.Contains(Speeds, s) {
			return q, fmt.Errorf("invalid time control %q", s)
		}
	}
	q.Max = min(max(q.Max, 1), limit)
	return q, nil
}

// wants reports whether a game played by q.User as color, at a site's
// time control, matches the filters.
func (q Query) wants(color, speed string) bool {
	if q.Color != "" && q.Color != color {
		return false
	}
	if len(q.Speeds) == 0 {
		return true
	}
	return slices.Contains(q.Speeds, speedClass(speed))
}

// speedClass maps a site's time control name to one of Speeds.
func speedClass(speed string) string {
	switch speed {
	case "ultraBullet", "bullet":
		return "bullet"
	case "correspondence", "daily", "classical":
		return "classical"
	}
	return speed
}

// Summary is one fetched game.
type Summary struct {
	Source   string `json:"source"` // "lichess" or "chesscom"
	ID       string `json:"id"`
	White    string `json:"white"`
	Black    string `json:"black"`
	WhiteElo int    `json:"white_elo,omitempty"`
	BlackElo int    `json:"black_elo,omitempty"`
	Result   string `json:"result"` // "1-0", "0-1", "1/2-1/2" or "*"
	Date     string `json:"date"`   // YYYY.MM.DD (UTC)
	Speed    string `json:"speed"`  // bullet, blitz, rapid, ...
	URL      string `json:"url"`
	PGN      string `json:"pgn"`
}

// Client talks to the sites. The zero value is not usable; use New.
type Client struct {
	HTTP        *http.Client
	LichessURL  string
	ChessComURL string
	UserAgent   string
}

// New returns a client for the real sites.
func New() *Client {
	// No overall timeout: a stream of thousands of games takes minutes.
	// Requests are bounded by their context and by the header timeout.
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 30 * time.Second
	return &Client{
		HTTP:        &http.Client{Transport: tr},
		LichessURL:  "https://lichess.org",
		ChessComURL: "https://api.chess.com",
		UserAgent:   "chesslab/0.1 (open source chess analysis app)",
	}
}

var userPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,30}$`)

const maxResponse = 64 << 20

func (c *Client) get(ctx context.Context, u, accept string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", accept)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		resp.Body.Close()
		return nil, ErrUserNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		resp.Body.Close()
		return nil, ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		resp.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %d", req.URL.Host, resp.StatusCode)
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(resp.Body, maxResponse), resp.Body}, nil
}

// --- Lichess ---------------------------------------------------------------

type lichessPlayer struct {
	User *struct {
		Name string `json:"name"`
	} `json:"user"`
	Rating  int `json:"rating"`
	AILevel int `json:"aiLevel"`
}

func (p lichessPlayer) name() string {
	switch {
	case p.User != nil:
		return p.User.Name
	case p.AILevel > 0:
		return fmt.Sprintf("Stockfish level %d", p.AILevel)
	}
	return "Anonymous"
}

type lichessGame struct {
	ID        string `json:"id"`
	Variant   string `json:"variant"`
	Speed     string `json:"speed"`
	CreatedAt int64  `json:"createdAt"`
	Status    string `json:"status"`
	Winner    string `json:"winner"`
	Players   struct {
		White lichessPlayer `json:"white"`
		Black lichessPlayer `json:"black"`
	} `json:"players"`
	PGN string `json:"pgn"`
}

// Lichess returns up to limit recent standard games of user, newest first.
func (c *Client) Lichess(ctx context.Context, user string, limit int) ([]Summary, error) {
	return collect(ctx, c.StreamLichess, Query{User: user, Max: min(limit, MaxGames)})
}

// StreamLichess sends the games matching q to emit as Lichess streams
// them, newest first. Variants other than standard (and games from a
// position) are skipped. It stops at the first error emit returns.
func (c *Client) StreamLichess(ctx context.Context, q Query, emit func(Summary) error) error {
	q, err := q.validate(MaxStream)
	if err != nil {
		return err
	}
	params := url.Values{
		"max":       {fmt.Sprint(q.Max)},
		"pgnInJson": {"true"},
		"clocks":    {"false"},
		"evals":     {"false"},
		"opening":   {"false"},
	}
	if q.Color != "" {
		params.Set("color", q.Color)
	}
	if len(q.Speeds) > 0 {
		var perf []string
		for _, s := range q.Speeds {
			switch s {
			case "bullet":
				perf = append(perf, "ultraBullet", "bullet")
			case "classical":
				perf = append(perf, "classical", "correspondence")
			default:
				perf = append(perf, s)
			}
		}
		params.Set("perfType", strings.Join(perf, ","))
	}
	u := c.LichessURL + "/api/games/user/" + url.PathEscape(q.User) + "?" + params.Encode()
	body, err := c.get(ctx, u, "application/x-ndjson")
	if err != nil {
		return fmt.Errorf("lichess: %w", err)
	}
	defer body.Close()

	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var g lichessGame
		if err := json.Unmarshal([]byte(line), &g); err != nil {
			return fmt.Errorf("lichess: bad response: %w", err)
		}
		if (g.Variant != "standard" && g.Variant != "fromPosition") || g.Status == "aborted" || g.PGN == "" {
			continue
		}
		if err := emit(Summary{
			Source: "lichess", ID: g.ID,
			White: g.Players.White.name(), Black: g.Players.Black.name(),
			WhiteElo: g.Players.White.Rating, BlackElo: g.Players.Black.Rating,
			Result: lichessResult(g.Status, g.Winner),
			Date:   time.UnixMilli(g.CreatedAt).UTC().Format("2006.01.02"),
			Speed:  g.Speed,
			URL:    c.LichessURL + "/" + g.ID,
			PGN:    g.PGN,
		}); err != nil {
			return err
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("lichess: %w", err)
	}
	return nil
}

// collect gathers a stream into a slice.
func collect(ctx context.Context, stream func(context.Context, Query, func(Summary) error) error, q Query) ([]Summary, error) {
	games := []Summary{}
	err := stream(ctx, q, func(s Summary) error {
		games = append(games, s)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return games, nil
}

func lichessResult(status, winner string) string {
	switch {
	case winner == "white":
		return "1-0"
	case winner == "black":
		return "0-1"
	case status == "created" || status == "started":
		return "*"
	}
	return "1/2-1/2"
}

// --- Chess.com -------------------------------------------------------------

type chessComPlayer struct {
	Username string `json:"username"`
	Rating   int    `json:"rating"`
	Result   string `json:"result"`
}

type chessComGame struct {
	URL       string         `json:"url"`
	PGN       string         `json:"pgn"`
	EndTime   int64          `json:"end_time"`
	TimeClass string         `json:"time_class"`
	Rules     string         `json:"rules"`
	White     chessComPlayer `json:"white"`
	Black     chessComPlayer `json:"black"`
}

// recentArchives bounds the monthly archives read for "recent games".
const recentArchives = 3

// ChessCom returns up to limit recent standard games of user, newest first.
func (c *Client) ChessCom(ctx context.Context, user string, limit int) ([]Summary, error) {
	return collect(ctx, c.StreamChessCom, Query{User: user, Max: min(limit, MaxGames), maxArchives: recentArchives})
}

// StreamChessCom sends the standard games matching q to emit, newest
// first. Chess.com groups games in monthly archives: they are read from
// the most recent one until enough games are found.
func (c *Client) StreamChessCom(ctx context.Context, q Query, emit func(Summary) error) error {
	q, err := q.validate(MaxStream)
	if err != nil {
		return err
	}
	base := c.ChessComURL + "/pub/player/" + url.PathEscape(strings.ToLower(q.User))
	var archives struct {
		Archives []string `json:"archives"`
	}
	if err := c.getJSON(ctx, base+"/games/archives", &archives); err != nil {
		return fmt.Errorf("chess.com: %w", err)
	}

	sent, read := 0, 0
	for i := len(archives.Archives) - 1; i >= 0 && sent < q.Max; i-- {
		if q.maxArchives > 0 && read == q.maxArchives {
			break
		}
		// Only follow archive URLs on the API host, as listed by the API.
		month, ok := archivePath(archives.Archives[i])
		if !ok {
			continue
		}
		read++
		var archive struct {
			Games []chessComGame `json:"games"`
		}
		if err := c.getJSON(ctx, base+"/games/"+month, &archive); err != nil {
			return fmt.Errorf("chess.com: %w", err)
		}
		for j := len(archive.Games) - 1; j >= 0 && sent < q.Max; j-- { // newest last
			g := archive.Games[j]
			if g.Rules != "chess" || g.PGN == "" {
				continue
			}
			color := "black"
			if strings.EqualFold(g.White.Username, q.User) {
				color = "white"
			}
			if !q.wants(color, g.TimeClass) {
				continue
			}
			if err := emit(Summary{
				Source: "chesscom", ID: path.Base(g.URL),
				White: g.White.Username, Black: g.Black.Username,
				WhiteElo: g.White.Rating, BlackElo: g.Black.Rating,
				Result: chessComResult(g.White.Result, g.Black.Result),
				Date:   time.Unix(g.EndTime, 0).UTC().Format("2006.01.02"),
				Speed:  g.TimeClass,
				URL:    g.URL,
				PGN:    g.PGN,
			}); err != nil {
				return err
			}
			sent++
		}
	}
	return nil
}

var archiveMonth = regexp.MustCompile(`/games/(\d{4}/\d{2})$`)

// archivePath extracts "YYYY/MM" from an archive URL.
func archivePath(u string) (string, bool) {
	m := archiveMonth.FindStringSubmatch(u)
	if m == nil {
		return "", false
	}
	return m[1], true
}

func (c *Client) getJSON(ctx context.Context, u string, v any) error {
	body, err := c.get(ctx, u, "application/json")
	if err != nil {
		return err
	}
	defer body.Close()
	if err := json.NewDecoder(body).Decode(v); err != nil {
		return fmt.Errorf("bad response: %w", err)
	}
	return nil
}

func chessComResult(white, black string) string {
	switch {
	case white == "win":
		return "1-0"
	case black == "win":
		return "0-1"
	}
	return "1/2-1/2"
}
