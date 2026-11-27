// Package ucitest builds the fake UCI engine (testdata/fakeengine) for
// tests, so they don't depend on a real engine being installed.
package ucitest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// CrashFEN makes the fake engine exit on "go".
const CrashFEN = "8/8/8/8/8/8/8/8 w - - 0 1"

// Build compiles the fake engine into a temporary directory and returns
// its path and a cleanup function. Call it from TestMain.
func Build() (path string, cleanup func(), err error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", nil, fmt.Errorf("ucitest: cannot locate source")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	dir, err := os.MkdirTemp("", "fakeengine")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	path = filepath.Join(dir, "fakeengine")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", path, "./testdata/fakeengine")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("ucitest: build fake engine: %v\n%s", err, out)
	}
	return path, cleanup, nil
}

// Main is a TestMain helper: it builds the fake engine, stores its path in
// *path, runs the tests and cleans up.
func Main(m *testing.M, path *string) {
	p, cleanup, err := Build()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	*path = p
	code := m.Run()
	cleanup()
	os.Exit(code)
}
