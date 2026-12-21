package web

import (
	"embed"
	"io/fs"
)

// Files embeds the compiled single-page frontend.
//
//go:embed static
var Files embed.FS

// Static returns the web root (the embedded static directory).
func Static() fs.FS {
	sub, err := fs.Sub(Files, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
