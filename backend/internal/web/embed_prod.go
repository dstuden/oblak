//go:build prod

package web

import (
	"embed"
	"io/fs"
)

// The frontend build (`npm run build`) writes into this package's dist/ folder.
//
//go:embed all:dist
var embedded embed.FS

var dist = mustSub(embedded, "dist")

func mustSub(f fs.FS, dir string) fs.FS {
	sub, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
