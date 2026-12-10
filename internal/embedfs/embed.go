package embedfs

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var rawFS embed.FS

func Dist() fs.FS {
	sub, err := fs.Sub(rawFS, "dist")
	if err != nil {
		return rawFS
	}
	return sub
}
