// Package importer fetches a player's recent games from Lichess and
// Chess.com through their public APIs. Only the username is sent.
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

// MaxGames bounds how many games one request returns.
const MaxGames = 50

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
	return &Client{
		HTTP:        &http.Client{Timeout: 30 * time.Second},
		LichessURL:  "https://lichess.org",
		ChessComURL: "https://api.chess.com",
		UserAgent:   "chesslab/0.1 (open source chess analysis app)",
	}
}

var userPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{2,30}$`)

func checkArgs(user string, limit int) (int, error) {
	if !userPattern.MatchString(user) {
		return 0, ErrInvalidUser
	}
	return min(max(limit, 1), MaxGames), nil
}

const maxResponse = 32 << 20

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
	limit, err := checkArgs(user, limit)
	if err != nil {
		return nil, err
	}
	q := url.Values{
		"max":       {fmt.Sprint(limit)},
		"pgnInJson": {"true"},
		"clocks":    {"false"},
		"evals":     {"false"},
		"opening":   {"false"},
	}
	u := c.LichessURL + "/api/games/user/" + url.PathEscape(user) + "?" + q.Encode()
	body, err := c.get(ctx, u, "application/x-ndjson")
	if err != nil {
		return nil, fmt.Errorf("lichess: %w", err)
	}
	defer body.Close()

	games := []Summary{}
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var g lichessGame
		if err := json.Unmarshal([]byte(line), &g); err != nil {
			return nil, fmt.Errorf("lichess: bad response: %w", err)
		}
		if (g.Variant != "standard" && g.Variant != "fromPosition") || g.Status == "aborted" || g.PGN == "" {
			continue
		}
		games = append(games, Summary{
			Source: "lichess", ID: g.ID,
			White: g.Players.White.name(), Black: g.Players.Black.name(),
			WhiteElo: g.Players.White.Rating, BlackElo: g.Players.Black.Rating,
			Result: lichessResult(g.Status, g.Winner),
			Date:   time.UnixMilli(g.CreatedAt).UTC().Format("2006.01.02"),
			Speed:  g.Speed,
			URL:    c.LichessURL + "/" + g.ID,
			PGN:    g.PGN,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("lichess: %w", err)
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

// maxArchives bounds how many monthly archives are read to find games.
const maxArchives = 3

// ChessCom returns up to limit recent standard games of user, newest first.
// Chess.com groups games in monthly archives; the most recent ones are
// read until enough games are found.
func (c *Client) ChessCom(ctx context.Context, user string, limit int) ([]Summary, error) {
	limit, err := checkArgs(user, limit)
	if err != nil {
		return nil, err
	}
	base := c.ChessComURL + "/pub/player/" + url.PathEscape(strings.ToLower(user))
	var archives struct {
		Archives []string `json:"archives"`
	}
	if err := c.getJSON(ctx, base+"/games/archives", &archives); err != nil {
		return nil, fmt.Errorf("chess.com: %w", err)
	}

	games := []Summary{}
	for i := len(archives.Archives) - 1; i >= 0 && i >= len(archives.Archives)-maxArchives && len(games) < limit; i-- {
		// Only follow archive URLs on the API host, as listed by the API.
		month, ok := archivePath(archives.Archives[i])
		if !ok {
			continue
		}
		var archive struct {
			Games []chessComGame `json:"games"`
		}
		if err := c.getJSON(ctx, base+"/games/"+month, &archive); err != nil {
			return nil, fmt.Errorf("chess.com: %w", err)
		}
		for j := len(archive.Games) - 1; j >= 0 && len(games) < limit; j-- { // newest last
			g := archive.Games[j]
			if g.Rules != "chess" || g.PGN == "" {
				continue
			}
			games = append(games, Summary{
				Source: "chesscom", ID: path.Base(g.URL),
				White: g.White.Username, Black: g.Black.Username,
				WhiteElo: g.White.Rating, BlackElo: g.Black.Rating,
				Result: chessComResult(g.White.Result, g.Black.Result),
				Date:   time.Unix(g.EndTime, 0).UTC().Format("2006.01.02"),
				Speed:  g.TimeClass,
				URL:    g.URL,
				PGN:    g.PGN,
			})
		}
	}
	return games, nil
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
