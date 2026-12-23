// Package webui holds the built web app, embedded in the binary so one file serves
// both the API and the pages. `make web` copies web/build into dist before go build;
// a binary built without that step has no pages and serves the API only.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var assets embed.FS

// FS returns the embedded web app, or nil when the binary was built without it.
func FS() fs.FS {
	root, err := fs.Sub(assets, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(root, "index.html"); err != nil {
		return nil
	}
	return root
}
