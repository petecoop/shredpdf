package server

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/petecoop/shredpdf/examples"
)

//go:embed web/*
var assets embed.FS

func mountPlayground(mux *http.ServeMux) {
	web, _ := fs.Sub(assets, "web")
	mux.Handle("GET /playground/", http.StripPrefix("/playground/", http.FileServerFS(web)))
	mux.Handle("GET /playground/example/", http.StripPrefix("/playground/example/", http.FileServerFS(examples.Files)))
}
