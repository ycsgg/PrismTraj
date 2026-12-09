package webembed

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawFS embed.FS

// DistFS returns the embedded frontend dist filesystem (with the leading "dist" stripped).
func DistFS() (fs.FS, error) {
	return fs.Sub(rawFS, "dist")
}
