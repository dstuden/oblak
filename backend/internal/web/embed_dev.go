//go:build !prod

package web

import "io/fs"

// In development builds nothing is embedded; see web.go.
var dist fs.FS
