package webui

import (
	"embed"
	"io/fs"
)

//go:embed static/*
var embeddedFiles embed.FS

// FS returns the embedded static filesystem rooted at static/.
func FS() fs.FS {
	sub, err := fs.Sub(embeddedFiles, "static")
	if err != nil {
		panic(err)
	}
	return sub
}
