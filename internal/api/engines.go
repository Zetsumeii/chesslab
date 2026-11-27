package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"runtime"
	"time"

	"github.com/Zetsumeii/chesslab/internal/analysis"
	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/store"
)

// engineView is an engine's settings as seen by the frontend.
type engineView struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	Path             string            `json:"path"`
	Enabled          bool              `json:"enabled"`
	ArrowColor       string            `json:"arrow_color"`
	LimitType        string            `json:"limit_type"`
	LimitValue       int               `json:"limit_value"`
	MultiPV          int               `json:"multipv"`
	Threads          int               `json:"threads"`
	HashMB           int               `json:"hash_mb"`
	ExtraOptions     map[string]string `json:"extra_options"`
	EffectiveThreads int               `json:"effective_threads"`
}

// engineSettings is the editable part of an engine (PUT body).
type engineSettings struct {
	Name         string            `json:"name"`
	Enabled      bool              `json:"enabled"`
	ArrowColor   string            `json:"arrow_color"`
	LimitType    string            `json:"limit_type"`
	LimitValue   int               `json:"limit_value"`
	MultiPV      int               `json:"multipv"`
	Threads      int               `json:"threads"`
	HashMB       int               `json:"hash_mb"`
	ExtraOptions map[string]string `json:"extra_options"`
}

func viewOf(e *engine.Engine) engineView {
	d := e.Def()
	extra := d.ExtraOptions
	if extra == nil {
		extra = map[string]string{}
	}
	return engineView{
		ID: d.ID, Name: d.Name, Path: d.Path, Enabled: d.Enabled, ArrowColor: d.ArrowColor,
		LimitType: string(d.LimitType), LimitValue: d.LimitValue, MultiPV: d.MultiPV,
		Threads: d.Threads, HashMB: d.HashMB, ExtraOptions: extra,
		EffectiveThreads: e.EffectiveThreads(),
	}
}

func (s *Server) listEngines(w http.ResponseWriter, r *http.Request) {
	engines := s.registry.Engines()
	views := make([]engineView, 0, len(engines))
	for _, e := range engines {
		views = append(views, viewOf(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"num_cpu": runtime.NumCPU(),
		"engines": views,
	})
}

func (s *Server) updateEngine(w http.ResponseWriter, r *http.Request) {
	var in engineSettings
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	d := engine.Def{
		Name: in.Name, Enabled: in.Enabled, ArrowColor: in.ArrowColor,
		LimitType: engine.LimitType(in.LimitType), LimitValue: in.LimitValue,
		MultiPV: in.MultiPV, Threads: in.Threads, HashMB: in.HashMB, ExtraOptions: in.ExtraOptions,
	}
	s.engineResult(r.Context(), w, r.PathValue("id"), func(ctx context.Context, id string) (engine.Def, error) {
		return s.registry.Update(ctx, id, d)
	})
}

func (s *Server) resetEngine(w http.ResponseWriter, r *http.Request) {
	s.engineResult(r.Context(), w, r.PathValue("id"), s.registry.Reset)
}

// engineResult runs a registry operation and writes the engine's view.
func (s *Server) engineResult(ctx context.Context, w http.ResponseWriter, id string, op func(context.Context, string) (engine.Def, error)) {
	if _, err := op(ctx, id); err != nil {
		if errors.Is(err, engine.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
		} else {
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	e, err := s.registry.Get(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, viewOf(e))
}

// engineOptions returns the UCI options the engine announces, starting it
// once if needed.
func (s *Server) engineOptions(w http.ResponseWriter, r *http.Request) {
	e, err := s.registry.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	opts, err := e.Options(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("start engine: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

// settingKeys are the app settings the frontend may read and write.
var settingKeys = map[string]bool{
	"main_engine":   true, // eval bar and full-game analysis engine
	"thresholds":    true, // annotation thresholds (JSON)
	"lichess_user":  true, // last fetched usernames
	"chesscom_user": true,
	"repertoire":    true, // last opened repertoire
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	out := make(map[string]string, len(settingKeys))
	for k := range settingKeys {
		v, err := s.db.Setting(r.Context(), k)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			s.log.Error("get setting", "key", k, "err", err)
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		out[k] = v
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) putSetting(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !settingKeys[key] {
		writeError(w, http.StatusNotFound, "unknown setting")
		return
	}
	var in struct {
		Value string `json:"value"`
	}
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	if len(in.Value) > 256 {
		writeError(w, http.StatusBadRequest, "value too long")
		return
	}
	if err := s.db.SetSetting(r.Context(), key, in.Value); err != nil {
		s.log.Error("set setting", "key", key, "err", err)
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

const maxBody = 64 << 10

// decodeJSONLenient is decodeJSON without rejecting unknown fields (for
// payloads mirroring server-side types).
func decodeJSONLenient(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	return decodeBody(w, r, v, limit, false)
}

// decodeJSON reads a JSON request body. Requiring the JSON content type
// also means browsers can't send it cross-site without a CORS preflight.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	return decodeBody(w, r, v, limit, true)
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any, limit int64, strict bool) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "want application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

// enginePolicy returns an engine's move probabilities for a position
// (lc0 with VerboseMoveStats; with Maia weights, human move odds).
func (s *Server) enginePolicy(w http.ResponseWriter, r *http.Request) {
	e, err := s.registry.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	var in struct {
		FEN string `json:"fen"`
	}
	if !decodeJSON(w, r, &in, maxBody) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	moves, err := analysis.Policy(ctx, e, in.FEN)
	switch {
	case errors.Is(err, analysis.ErrNoPolicy):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"moves": moves})
	}
}
