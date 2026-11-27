//go:build !embedui

// Package web exposes the built frontend (web/dist) to the Go server.
// Release builds use the embedui tag (see `make build`); without it the
// frontend is served by Vite during development.
package web

import "io/fs"

// Dist returns nil: this build doesn't embed the frontend.
func Dist() fs.FS { return nil }
