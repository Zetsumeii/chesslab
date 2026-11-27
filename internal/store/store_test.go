package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Zetsumeii/chesslab/internal/engine"
)

func openTemp(t *testing.T) (*Store, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.db")
	s, err := Open(context.Background(), p)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, p
}

func TestOpenEnablesWALAndMigrates(t *testing.T) {
	s, p := openTemp(t)
	ctx := context.Background()

	var mode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Errorf("journal_mode = %q, want wal", mode)
	}
	var fk int
	if err := s.db.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if fk != 1 {
		t.Errorf("foreign_keys = %d, want 1", fk)
	}

	want, err := migrationCount()
	if err != nil {
		t.Fatal(err)
	}
	if got := userVersion(t, s.db); got != want {
		t.Errorf("user_version = %d, want %d", got, want)
	}

	// Reopening an up-to-date database is a no-op.
	s.Close()
	s2, err := Open(ctx, p)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	if got := userVersion(t, s2.db); got != want {
		t.Errorf("user_version after reopen = %d, want %d", got, want)
	}
}

func TestSettings(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()

	if _, err := s.Setting(ctx, "k"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Setting(missing) error = %v, want ErrNotFound", err)
	}
	for _, v := range []string{"a", "b"} {
		if err := s.SetSetting(ctx, "k", v); err != nil {
			t.Fatal(err)
		}
		got, err := s.Setting(ctx, "k")
		if err != nil || got != v {
			t.Fatalf("Setting = %q, %v; want %q", got, err, v)
		}
	}
}

func TestLoadMigrations(t *testing.T) {
	file := func(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }
	tests := []struct {
		name    string
		fsys    fstest.MapFS
		want    int
		wantErr string
	}{
		{"empty", fstest.MapFS{}, 0, ""},
		{"ordered", fstest.MapFS{"0002_b.sql": file("B"), "0001_a.sql": file("A")}, 2, ""},
		{"gap", fstest.MapFS{"0001_a.sql": file("A"), "0003_c.sql": file("C")}, 0, "expected version 2"},
		{"bad name", fstest.MapFS{"init.sql": file("A")}, 0, "name must look like"},
		{"zero", fstest.MapFS{"0000_a.sql": file("A")}, 0, "name must look like"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ms, err := loadMigrations(tt.fsys)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(ms) != tt.want {
				t.Fatalf("got %d migrations, want %d", len(ms), tt.want)
			}
			for i, m := range ms {
				if m.version != i+1 {
					t.Errorf("ms[%d].version = %d", i, m.version)
				}
			}
		})
	}
}

func TestMigrateRollsBackFailedMigration(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	fsys := fstest.MapFS{
		"0001_ok.sql":  {Data: []byte(`CREATE TABLE a (x INTEGER);`)},
		"0002_bad.sql": {Data: []byte(`CREATE TABLE b (x INTEGER); NOT SQL;`)},
	}
	if err := migrate(ctx, db, fsys); err == nil || !strings.Contains(err.Error(), "0002_bad.sql") {
		t.Fatalf("migrate error = %v, want failure in 0002_bad.sql", err)
	}
	if got := userVersion(t, db); got != 1 {
		t.Errorf("user_version = %d, want 1", got)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE name = 'b'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("table b exists, want rolled back")
	}
}

func TestMigrateRejectsNewerSchema(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(ctx, db, fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("migrate error = %v, want newer-schema error", err)
	}
}

func migrationCount() (int, error) {
	names, err := migrationsFS.ReadDir("migrations")
	return len(names), err
}

func userVersion(t *testing.T, db *sql.DB) int {
	t.Helper()
	var v int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestEngines(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()

	got, err := s.Engines(ctx)
	if err != nil || len(got) != 0 {
		t.Fatalf("Engines() = %v, %v; want empty", got, err)
	}
	d := engine.Def{
		ID: "lc0", Name: "Leela", Path: "/usr/bin/lc0", Enabled: true, ArrowColor: "#882020",
		LimitType: engine.LimitNodes, LimitValue: 10000, MultiPV: 3, Threads: 2,
		ExtraOptions: map[string]string{"WeightsFile": "/w/net.pb.gz", "Backend": "cuda-auto"},
	}
	if err := s.SaveEngine(ctx, d); err != nil {
		t.Fatal(err)
	}
	d.Enabled = false
	d.ExtraOptions = nil
	if err := s.SaveEngine(ctx, d); err != nil { // update in place
		t.Fatal(err)
	}
	got, err = s.Engines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d.ExtraOptions = map[string]string{}
	if len(got) != 1 || !reflect.DeepEqual(got[0], d) {
		t.Fatalf("Engines() = %+v, want [%+v]", got, d)
	}
}
