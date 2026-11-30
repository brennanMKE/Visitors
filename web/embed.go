// Package web embeds the built Svelte SPA (web/dist) so Visitors ships as one
// binary. dist/ holds only .gitkeep in a clean checkout; `make build` fills it.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist returns the build rooted at dist/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic("web: embedded dist/ is missing: " + err.Error())
	}
	return sub
}
