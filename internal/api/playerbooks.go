package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Zetsumeii/chesslab/internal/importer"
	"github.com/Zetsumeii/chesslab/internal/repertoire"
	"github.com/Zetsumeii/chesslab/internal/store"
)

// PlayerBookDB is the part of the store the player book handlers use.
type PlayerBookDB interface {
	CreatePlayerBook(ctx context.Context, b store.PlayerBook, moves []store.BookMove) (int64, error)
	PlayerBooks(ctx context.Context) ([]store.PlayerBook, error)
	PlayerBookMoves(ctx context.Context, id int64) ([]store.BookMove, error)
	DeletePlayerBook(ctx context.Context, id int64) error
}

// maxStreamDuration bounds a streamed import (thousands of games).
const maxStreamDuration = 30 * time.Minute

// streamGames streams a player's games as NDJSON, one importer.Summary per
// line, flushed as they arrive. Query: max, color (white|black), speeds
// (comma-separated). Errors before the first game get an HTTP status;
// later ones end the stream with an {"error": "..."} line.
func (s *Server) streamGames(w http.ResponseWriter, r *http.Request) {
	q := importer.Query{User: r.PathValue("user"), Max: 500, Color: r.URL.Query().Get("color")}
	if v := r.URL.Query().Get("max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid max")
			return
		}
		q.Max = n
	}
	if v := r.URL.Query().Get("speeds"); v != "" {
		q.Speeds = strings.Split(v, ",")
	}
	var stream func(context.Context, importer.Query, func(importer.Summary) error) error
	switch r.PathValue("source") {
	case "lichess":
		stream = s.importer.StreamLichess
	case "chesscom":
		stream = s.importer.StreamChessCom
	default:
		writeError(w, http.StatusNotFound, "source must be lichess or chesscom")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), maxStreamDuration)
	defer cancel()
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	started := false
	err := stream(ctx, q, func(g importer.Summary) error {
		if !started {
			started = true
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.WriteHeader(http.StatusOK)
		}
		if err := enc.Encode(g); err != nil {
			return err // client gone
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	})
	switch {
	case err == nil && !started:
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK) // no game matched: empty stream
	case err == nil, errors.Is(err, context.Canceled):
	case started:
		_ = enc.Encode(map[string]string{"error": err.Error()})
	default:
		writeImportError(w, s, err)
	}
}

// writeImportError maps importer errors to HTTP statuses.
func writeImportError(w http.ResponseWriter, s *Server, err error) {
	switch {
	case errors.Is(err, importer.ErrInvalidUser):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, importer.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, importer.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, err.Error())
	case strings.HasPrefix(err.Error(), "invalid "):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		s.log.Warn("import games", "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

func (s *Server) listPlayerBooks(w http.ResponseWriter, r *http.Request) {
	books, err := s.db.PlayerBooks(r.Context())
	if s.repErr(w, err, "list player books") {
		return
	}
	writeJSON(w, http.StatusOK, books)
}

// createPlayerBook stores a book built by the frontend from fetched games.
func (s *Server) createPlayerBook(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.PlayerBook
		Moves []store.BookMove `json:"moves"`
	}
	if !decodeJSONLenient(w, r, &in, maxBatchBody) {
		return
	}
	if err := repertoire.ValidBook(in.PlayerBook, in.Moves); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.db.CreatePlayerBook(r.Context(), in.PlayerBook, in.Moves)
	if s.repErr(w, err, "create player book") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (s *Server) playerBookMoves(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	moves, err := s.db.PlayerBookMoves(r.Context(), id)
	if s.repErr(w, err, "player book moves") {
		return
	}
	writeJSON(w, http.StatusOK, moves)
}

func (s *Server) deletePlayerBook(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	if s.repErr(w, s.db.DeletePlayerBook(r.Context(), id), "delete player book") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
