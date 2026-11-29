// Package api serves the REST API, the WebSocket endpoint and the
// embedded frontend.
package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Zetsumeii/chesslab/internal/analysis"
	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/importer"
	"github.com/Zetsumeii/chesslab/internal/store"
)

// DB is the part of the store the handlers use (*store.Store).
type DB interface {
	Ping(ctx context.Context) error
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error

	SaveGame(ctx context.Context, g store.Game) (int64, error)
	Games(ctx context.Context, limit int) ([]store.Game, error)
	Game(ctx context.Context, id int64) (store.Game, error)
	DeleteGame(ctx context.Context, id int64) error

	analysis.Cache
	analysis.GameStore
	RepertoireDB
	ReviewDB
	PlayerBookDB
}

// Importer fetches games from online sites (*importer.Client).
type Importer interface {
	Lichess(ctx context.Context, user string, limit int) ([]importer.Summary, error)
	ChessCom(ctx context.Context, user string, limit int) ([]importer.Summary, error)
	StreamLichess(ctx context.Context, q importer.Query, emit func(importer.Summary) error) error
	StreamChessCom(ctx context.Context, q importer.Query, emit func(importer.Summary) error) error
}

// Deps are the server's dependencies.
type Deps struct {
	Log      *slog.Logger
	DB       DB
	Registry *engine.Registry
	Importer Importer
	UI       fs.FS // built frontend; nil if not embedded (development builds)
}

// Server holds the handlers' dependencies.
type Server struct {
	log      *slog.Logger
	db       DB
	registry *engine.Registry
	importer Importer
	jobs     *analysis.Jobs
}

// New returns the application's root handler.
func New(d Deps) http.Handler {
	s := &Server{log: d.Log, db: d.DB, registry: d.Registry, importer: d.Importer}
	ui := d.UI
	if d.Registry != nil {
		s.jobs = analysis.NewJobs(d.Registry.Engines(), d.DB, d.DB, d.Log)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/engines", s.listEngines)
	mux.HandleFunc("PUT /api/engines/{id}", s.updateEngine)
	mux.HandleFunc("POST /api/engines/{id}/reset", s.resetEngine)
	mux.HandleFunc("GET /api/engines/{id}/options", s.engineOptions)
	mux.HandleFunc("POST /api/engines/{id}/policy", s.enginePolicy)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings/{key}", s.putSetting)
	mux.HandleFunc("GET /api/games", s.listGames)
	mux.HandleFunc("POST /api/games", s.saveGame)
	mux.HandleFunc("GET /api/games/{id}", s.getGame)
	mux.HandleFunc("DELETE /api/games/{id}", s.deleteGame)
	mux.HandleFunc("GET /api/import/{source}/{user}", s.importGames)
	mux.HandleFunc("GET /api/import/{source}/{user}/stream", s.streamGames)
	mux.HandleFunc("GET /api/player-books", s.listPlayerBooks)
	mux.HandleFunc("POST /api/player-books", s.createPlayerBook)
	mux.HandleFunc("GET /api/player-books/{id}/moves", s.playerBookMoves)
	mux.HandleFunc("DELETE /api/player-books/{id}", s.deletePlayerBook)
	mux.HandleFunc("GET /api/repertoires", s.listRepertoires)
	mux.HandleFunc("POST /api/repertoires", s.createRepertoire)
	mux.HandleFunc("PUT /api/repertoires/{id}", s.renameRepertoire)
	mux.HandleFunc("DELETE /api/repertoires/{id}", s.deleteRepertoire)
	mux.HandleFunc("GET /api/repertoires/{id}/moves", s.repertoireMoves)
	mux.HandleFunc("POST /api/repertoires/{id}/moves", s.addRepertoireMoves)
	mux.HandleFunc("POST /api/repertoires/{id}/moves/delete", s.deleteRepertoireBranch)
	mux.HandleFunc("PUT /api/repertoires/{id}/moves/main", s.setRepertoireMain)
	mux.HandleFunc("PUT /api/repertoires/{id}/moves/comment", s.setRepertoireComment)
	mux.HandleFunc("PUT /api/repertoires/{id}/moves/nags", s.setRepertoireNAGs)
	mux.HandleFunc("POST /api/repertoires/{id}/reviews", s.recordReview)
	mux.HandleFunc("GET /api/repertoires/{id}/stats", s.reviewStats)
	mux.HandleFunc("GET /ws", s.ws)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not found")
	})
	// Registered without a method: "GET /" would conflict with "/api/".
	var root http.Handler = http.HandlerFunc(noUI)
	if ui != nil {
		root = staticHandler(ui)
	}
	mux.Handle("/", getOnly(root))
	// No auth: block DNS rebinding (Host check) and cross-site writes
	// (CSRF) from pages the user visits.
	return localHostOnly(http.NewCrossOriginProtection().Handler(mux))
}

func getOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		s.log.Error("health check", "err", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// staticHandler serves the Vite build. Files under /assets/ have hashed
// names and can be cached forever; everything else is revalidated.
func staticHandler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func noUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("Frontend not embedded in this build.\n" +
		"Development: run `make dev` and open http://127.0.0.1:5173\n" +
		"Standalone binary: run `make build`\n"))
}

// localHostOnly rejects requests whose Host header isn't a loopback name.
// The server has no auth, so this blocks DNS-rebinding attacks from
// web pages that resolve their own domain to 127.0.0.1.
func localHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "forbidden host")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackHost(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
