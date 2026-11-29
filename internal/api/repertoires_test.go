package api

import (
	"fmt"
	"net/http"
	"testing"
)

const (
	keyStart = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq -"
	keyE4    = "rnbqkbnr/pppppppp/8/8/4P3/8/PPPP1PPP/RNBQKBNR b KQkq -"
	keyE4C5  = "rnbqkbnr/pp1ppppp/8/2p5/4P3/8/PPPP1PPP/RNBQKBNR w KQkq -"
	keyE4E5  = "rnbqkbnr/pppp1ppp/8/4p3/4P3/8/PPPP1PPP/RNBQKBNR w KQkq -"
)

func TestRepertoireAPI(t *testing.T) {
	srv := newTestServer(t)
	var rep struct {
		ID    int64
		Color string
	}
	doJSON(t, http.MethodPost, srv.URL+"/api/repertoires", `{"name":"Sicilian","color":"black"}`, http.StatusOK, &rep)
	if rep.ID == 0 || rep.Color != "black" {
		t.Fatalf("created %+v", rep)
	}
	doJSON(t, http.MethodPost, srv.URL+"/api/repertoires", `{"name":"x","color":"red"}`, http.StatusBadRequest, nil)
	doJSON(t, http.MethodPost, srv.URL+"/api/repertoires", `{"name":"","color":"white"}`, http.StatusBadRequest, nil)
	base := fmt.Sprintf("%s/api/repertoires/%d", srv.URL, rep.ID)

	batch := fmt.Sprintf(`{"moves":[
		{"from_key":%q,"uci":"e2e4","san":"e4","to_key":%q},
		{"from_key":%q,"uci":"c7c5","san":"c5","to_key":%q,"comment":"Sicilian"},
		{"from_key":%q,"uci":"e7e5","san":"e5","to_key":%q}]}`,
		keyStart, keyE4, keyE4, keyE4C5, keyE4, keyE4E5)
	var added struct{ Added int }
	doJSON(t, http.MethodPost, base+"/moves", batch, http.StatusOK, &added)
	if added.Added != 3 {
		t.Errorf("added = %d", added.Added)
	}
	doJSON(t, http.MethodPost, base+"/moves", batch, http.StatusOK, &added)
	if added.Added != 0 {
		t.Errorf("re-added = %d, want 0", added.Added)
	}
	doJSON(t, http.MethodPost, base+"/moves", `{"moves":[{"from_key":"junk","uci":"e2e4","san":"e4","to_key":"junk"}]}`, http.StatusBadRequest, nil)
	doJSON(t, http.MethodPost, srv.URL+"/api/repertoires/999/moves", batch, http.StatusNotFound, nil)

	var moves []struct {
		UCI        string `json:"uci"`
		IsUserMove bool   `json:"is_user_move"`
		IsMain     bool   `json:"is_main"`
		Comment    string `json:"comment"`
	}
	doJSON(t, http.MethodGet, base+"/moves", "", http.StatusOK, &moves)
	got := map[string]string{}
	for _, m := range moves {
		got[m.UCI] = fmt.Sprintf("user=%v main=%v %s", m.IsUserMove, m.IsMain, m.Comment)
	}
	want := map[string]string{
		"e2e4": "user=false main=false ",
		"c7c5": "user=true main=true Sicilian",
		"e7e5": "user=true main=false ",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}

	ref := func(uci, from string) string { return fmt.Sprintf(`{"from_key":%q,"uci":%q}`, from, uci) }
	doJSON(t, http.MethodPut, base+"/moves/main", ref("e7e5", keyE4), http.StatusNoContent, nil)
	doJSON(t, http.MethodPut, base+"/moves/main", ref("e2e4", keyStart), http.StatusBadRequest, nil) // opponent move
	doJSON(t, http.MethodPut, base+"/moves/main", ref("a2a3", keyStart), http.StatusNotFound, nil)
	doJSON(t, http.MethodPut, base+"/moves/comment", fmt.Sprintf(`{"from_key":%q,"uci":"e7e5","comment":"Open game"}`, keyE4), http.StatusNoContent, nil)
	doJSON(t, http.MethodPut, base+"/moves/nags", fmt.Sprintf(`{"from_key":%q,"uci":"e7e5","nags":[5,14]}`, keyE4), http.StatusNoContent, nil)
	doJSON(t, http.MethodPut, base+"/moves/nags", fmt.Sprintf(`{"from_key":%q,"uci":"e7e5","nags":[300]}`, keyE4), http.StatusBadRequest, nil)
	doJSON(t, http.MethodPut, base+"/moves/nags", fmt.Sprintf(`{"from_key":%q,"uci":"a7a6","nags":[1]}`, keyE4), http.StatusNotFound, nil)
	var annotated []struct {
		UCI  string `json:"uci"`
		NAGs []int  `json:"nags"`
	}
	doJSON(t, http.MethodGet, base+"/moves", "", http.StatusOK, &annotated)
	for _, m := range annotated {
		want := "[]"
		if m.UCI == "e7e5" {
			want = "[5 14]"
		}
		if m.NAGs == nil || fmt.Sprint(m.NAGs) != want {
			t.Errorf("%s NAGs = %#v, want %s", m.UCI, m.NAGs, want)
		}
	}

	// Reviews: only positions where the user (Black) has a move.
	var st struct {
		Attempts, Failures int
	}
	doJSON(t, http.MethodPost, base+"/reviews", fmt.Sprintf(`{"position_key":%q,"correct":false,"uci":"d7d5"}`, keyE4), http.StatusOK, &st)
	doJSON(t, http.MethodPost, base+"/reviews", fmt.Sprintf(`{"position_key":%q,"correct":true,"uci":"c7c5"}`, keyE4), http.StatusOK, &st)
	if st.Attempts != 2 || st.Failures != 1 {
		t.Errorf("stats = %+v", st)
	}
	doJSON(t, http.MethodPost, base+"/reviews", fmt.Sprintf(`{"position_key":%q,"correct":true}`, keyStart), http.StatusNotFound, nil)
	doJSON(t, http.MethodPost, base+"/reviews", `{"position_key":"junk","correct":true}`, http.StatusBadRequest, nil)
	var stats []map[string]any
	doJSON(t, http.MethodGet, base+"/stats", "", http.StatusOK, &stats)
	if len(stats) != 1 || stats[0]["position_key"] != keyE4 || stats[0]["attempts"] != float64(2) {
		t.Errorf("stats = %v", stats)
	}

	// Deleting 1. e4 removes everything below it.
	var deleted struct{ Deleted int }
	doJSON(t, http.MethodPost, base+"/moves/delete", ref("e2e4", keyStart), http.StatusOK, &deleted)
	if deleted.Deleted != 3 {
		t.Errorf("deleted = %d, want 3", deleted.Deleted)
	}
	doJSON(t, http.MethodPost, base+"/moves/delete", ref("e2e4", keyStart), http.StatusNotFound, nil)

	doJSON(t, http.MethodPut, base, `{"name":"Najdorf"}`, http.StatusNoContent, nil)
	var reps []struct {
		Name      string
		MoveCount int `json:"move_count"`
	}
	doJSON(t, http.MethodGet, srv.URL+"/api/repertoires", "", http.StatusOK, &reps)
	if len(reps) != 1 || reps[0].Name != "Najdorf" || reps[0].MoveCount != 0 {
		t.Errorf("repertoires = %+v", reps)
	}
	doJSON(t, http.MethodDelete, base, "", http.StatusNoContent, nil)
	doJSON(t, http.MethodGet, base+"/moves", "", http.StatusNotFound, nil)
	doJSON(t, http.MethodGet, srv.URL+"/api/repertoires/abc/moves", "", http.StatusBadRequest, nil)
}
