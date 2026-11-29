package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Zetsumeii/chesslab/internal/repertoire"
	"github.com/Zetsumeii/chesslab/internal/store"
)

// RepertoireDB is the part of the store the repertoire handlers use.
type RepertoireDB interface {
	Repertoires(ctx context.Context) ([]store.Repertoire, error)
	Repertoire(ctx context.Context, id int64) (store.Repertoire, error)
	CreateRepertoire(ctx context.Context, name, color string) (int64, error)
	RenameRepertoire(ctx context.Context, id int64, name string) error
	DeleteRepertoire(ctx context.Context, id int64) error
	RepertoireMoves(ctx context.Context, id int64) ([]store.RepMove, error)
	AddRepertoireMoves(ctx context.Context, id int64, moves []store.RepMove) (int, error)
	SetRepertoireMain(ctx context.Context, id int64, fromKey, uci string) error
	SetRepertoireComment(ctx context.Context, id int64, fromKey, uci, comment string) error
	SetRepertoireNAGs(ctx context.Context, id int64, fromKey, uci string, nags []int) error
	DeleteRepertoireMoves(ctx context.Context, id int64, plan func([]store.RepMove) []store.RepMove) (int, error)
}

const maxBatchBody = 16 << 20

// moveRef identifies one move of a repertoire.
type moveRef struct {
	FromKey string `json:"from_key"`
	UCI     string `json:"uci"`
	Comment string `json:"comment"`
	NAGs    []int  `json:"nags"`
}

func repID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid repertoire id")
		return 0, false
	}
	return id, true
}

// repErr writes the response for a store error; returns true if err != nil.
func (s *Server) repErr(w http.ResponseWriter, err error, op string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	default:
		s.log.Error(op, "err", err)
		writeError(w, http.StatusInternalServerError, "database error")
	}
	return true
}

func (s *Server) listRepertoires(w http.ResponseWriter, r *http.Request) {
	reps, err := s.db.Repertoires(r.Context())
	if s.repErr(w, err, "list repertoires") {
		return
	}
	writeJSON(w, http.StatusOK, reps)
}

func (s *Server) createRepertoire(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if err := repertoire.ValidName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !repertoire.ValidColor(in.Color) {
		writeError(w, http.StatusBadRequest, "color must be white or black")
		return
	}
	id, err := s.db.CreateRepertoire(r.Context(), in.Name, in.Color)
	if s.repErr(w, err, "create repertoire") {
		return
	}
	rep, err := s.db.Repertoire(r.Context(), id)
	if s.repErr(w, err, "create repertoire") {
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) renameRepertoire(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if err := repertoire.ValidName(in.Name); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.repErr(w, s.db.RenameRepertoire(r.Context(), id, in.Name), "rename repertoire") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteRepertoire(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	if s.repErr(w, s.db.DeleteRepertoire(r.Context(), id), "delete repertoire") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) repertoireMoves(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	if _, err := s.db.Repertoire(r.Context(), id); s.repErr(w, err, "list repertoire moves") {
		return
	}
	moves, err := s.db.RepertoireMoves(r.Context(), id)
	if s.repErr(w, err, "list repertoire moves") {
		return
	}
	writeJSON(w, http.StatusOK, moves)
}

// addRepertoireMoves adds a batch of moves (moves played on the board, or a
// whole PGN with its variations, walked by the frontend).
func (s *Server) addRepertoireMoves(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in struct {
		Moves []store.RepMove `json:"moves"`
	}
	if !decodeJSONLenient(w, r, &in, maxBatchBody) {
		return
	}
	rep, err := s.db.Repertoire(r.Context(), id)
	if s.repErr(w, err, "add repertoire moves") {
		return
	}
	moves, err := repertoire.Prepare(rep.Color, in.Moves)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	added, err := s.db.AddRepertoireMoves(r.Context(), id, moves)
	if s.repErr(w, err, "add repertoire moves") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": added})
}

func (s *Server) setRepertoireMain(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in moveRef
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	err := s.db.SetRepertoireMain(r.Context(), id, in.FromKey, in.UCI)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.repErr(w, err, "set main move") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setRepertoireComment(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in moveRef
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if err := repertoire.ValidComment(in.Comment); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.repErr(w, s.db.SetRepertoireComment(r.Context(), id, in.FromKey, in.UCI, in.Comment), "set comment") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setRepertoireNAGs(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in moveRef
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if err := repertoire.ValidNAGs(in.NAGs); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.repErr(w, s.db.SetRepertoireNAGs(r.Context(), id, in.FromKey, in.UCI, in.NAGs), "set NAGs") {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteRepertoireBranch deletes a move and the lines only it leads to.
func (s *Server) deleteRepertoireBranch(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in moveRef
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	n, err := s.db.DeleteRepertoireMoves(r.Context(), id, func(all []store.RepMove) []store.RepMove {
		return repertoire.Branch(all, in.FromKey, in.UCI)
	})
	if s.repErr(w, err, "delete branch") {
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}

// ReviewDB is the part of the store the review handlers use.
type ReviewDB interface {
	RecordReview(ctx context.Context, repID int64, positionKey string, correct bool, playedUCI string, at time.Time) (store.ReviewStat, error)
	ReviewStats(ctx context.Context, repID int64) ([]store.ReviewStat, error)
}

// recordReview stores the first answer given for a position in a review.
func (s *Server) recordReview(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	var in struct {
		PositionKey string `json:"position_key"`
		Correct     bool   `json:"correct"`
		UCI         string `json:"uci"`
	}
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if err := repertoire.ValidReview(in.PositionKey, in.UCI); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st, err := s.db.RecordReview(r.Context(), id, in.PositionKey, in.Correct, in.UCI, time.Now())
	if s.repErr(w, err, "record review") {
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) reviewStats(w http.ResponseWriter, r *http.Request) {
	id, ok := repID(w, r)
	if !ok {
		return
	}
	stats, err := s.db.ReviewStats(r.Context(), id)
	if s.repErr(w, err, "review stats") {
		return
	}
	writeJSON(w, http.StatusOK, stats)
}
