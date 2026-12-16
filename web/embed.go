package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var build embed.FS

func Files() fs.FS {
	f, err := fs.Sub(build, "dist")
	if err != nil {
		panic(err)
	}
	return f
}
