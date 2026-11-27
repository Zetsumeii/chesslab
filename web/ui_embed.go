//go:build embedui

// Package web exposes the built frontend (web/dist) to the Go server.
// Release builds use the embedui tag (see `make build`); without it the
// frontend is served by Vite during development.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the built frontend.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // "dist" is a valid, embedded path
	}
	return sub
}
