package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Zetsumeii/chesslab/internal/importer"
	"github.com/Zetsumeii/chesslab/internal/store"
)

const maxPGN = 1 << 20

// gameIn is a game to save. Metadata comes from the PGN headers, parsed
// by the frontend.
type gameIn struct {
	Source   string `json:"source"`
	SourceID string `json:"source_id"`
	PGN      string `json:"pgn"`
	White    string `json:"white"`
	Black    string `json:"black"`
	WhiteElo *int   `json:"white_elo"`
	BlackElo *int   `json:"black_elo"`
	Result   string `json:"result"`
	Date     string `json:"date"`
	Event    string `json:"event"`
	URL      string `json:"url"`
}

func (s *Server) saveGame(w http.ResponseWriter, r *http.Request) {
	var in gameIn
	if !decodeJSON(w, r, &in, maxPGN+64<<10) {
		return
	}
	switch {
	case in.PGN == "" || len(in.PGN) > maxPGN:
		writeError(w, http.StatusBadRequest, "pgn is required (at most 1 MB)")
		return
	case in.Source != "pgn" && in.Source != "lichess" && in.Source != "chesscom":
		writeError(w, http.StatusBadRequest, "source must be pgn, lichess or chesscom")
		return
	case in.Source != "pgn" && in.SourceID == "":
		writeError(w, http.StatusBadRequest, "source_id is required")
		return
	}
	if in.Source == "pgn" {
		// Pasting the same PGN twice gives the same game.
		sum := sha256.Sum256([]byte(in.PGN))
		in.SourceID = hex.EncodeToString(sum[:16])
	}
	if in.Result == "" {
		in.Result = "*"
	}
	id, err := s.db.SaveGame(r.Context(), store.Game{
		Source: in.Source, SourceID: in.SourceID, PGN: in.PGN, White: in.White, Black: in.Black,
		WhiteElo: in.WhiteElo, BlackElo: in.BlackElo, Result: in.Result, Date: in.Date, Event: in.Event, URL: in.URL,
	})
	if err != nil {
		s.log.Error("save game", "err", err)
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (s *Server) listGames(w http.ResponseWriter, r *http.Request) {
	games, err := s.db.Games(r.Context(), 500)
	if err != nil {
		s.log.Error("list games", "err", err)
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, games)
}

func (s *Server) getGame(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	}
	g, err := s.db.Game(r.Context(), id)
	if s.storeErr(w, err, "get game") {
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) deleteGame(w http.ResponseWriter, r *http.Request) {
	id, ok := gameID(w, r)
	if !ok {
		return
	}
	if s.storeErr(w, s.db.DeleteGame(r.Context(), id), "delete game") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func gameID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid game id")
		return 0, false
	}
	return id, true
}

// storeErr writes the response for a store error; it returns true if err
// was not nil.
func (s *Server) storeErr(w http.ResponseWriter, err error, op string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "game not found")
	default:
		s.log.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "database error")
	}
	return true
}

// importGames fetches a player's recent games from Lichess or Chess.com.
func (s *Server) importGames(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v := r.URL.Query().Get("max"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid max")
			return
		}
		limit = n
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var (
		games []importer.Summary
		err   error
	)
	switch user := r.PathValue("user"); r.PathValue("source") {
	case "lichess":
		games, err = s.importer.Lichess(ctx, user, limit)
	case "chesscom":
		games, err = s.importer.ChessCom(ctx, user, limit)
	default:
		writeError(w, http.StatusNotFound, "source must be lichess or chesscom")
		return
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, games)
	case errors.Is(err, importer.ErrInvalidUser):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, importer.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, importer.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		s.log.Warn("import games", "err", err)
		writeError(w, http.StatusBadGateway, err.Error())
	}
}
