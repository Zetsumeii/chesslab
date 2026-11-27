package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error                       { return f.err }
func (f fakeDB) Setting(context.Context, string) (string, error)  { return "", f.err }
func (f fakeDB) SetSetting(context.Context, string, string) error { return f.err }

var testUI = fstest.MapFS{
	"index.html":        {Data: []byte("<!doctype html>app")},
	"assets/app-abc.js": {Data: []byte("console.log(1)")},
}

func TestRoutes(t *testing.T) {
	tests := []struct {
		name       string
		db         fakeDB
		host       string
		path       string
		wantStatus int
		wantBody   string
		wantCache  string
	}{
		{"health ok", fakeDB{}, "127.0.0.1:8080", "/api/health", 200, `"ok"`, ""},
		{"health db down", fakeDB{errors.New("boom")}, "127.0.0.1:8080", "/api/health", 503, "database unavailable", ""},
		{"unknown api route", fakeDB{}, "localhost:8080", "/api/nope", 404, "not found", ""},
		{"index", fakeDB{}, "localhost:5173", "/", 200, "app", "no-cache"},
		{"hashed asset", fakeDB{}, "[::1]:8080", "/assets/app-abc.js", 200, "console.log", "immutable"},
		{"rebinding host", fakeDB{}, "evil.example:8080", "/api/health", 403, "forbidden host", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(slog.New(slog.NewTextHandler(io.Discard, nil)), tt.db, nil, testUI)
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Host = tt.host
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body = %q, want it to contain %q", rec.Body.String(), tt.wantBody)
			}
			if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, tt.wantCache) {
				t.Errorf("Cache-Control = %q, want it to contain %q", cc, tt.wantCache)
			}
		})
	}
}

func TestNoUI(t *testing.T) {
	h := New(slog.New(slog.NewTextHandler(io.Discard, nil)), fakeDB{}, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "127.0.0.1:8080"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "make dev") {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}
