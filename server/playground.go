package server

import (
	"embed"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/petecoop/shredpdf"
	"github.com/petecoop/shredpdf/examples"
)

//go:embed web/*
var assets embed.FS

func mountPlayground(mux *http.ServeMux, h *handler) {
	web, _ := fs.Sub(assets, "web")
	mux.Handle("GET /playground/", http.StripPrefix("/playground/", http.FileServerFS(web)))
	mux.Handle("GET /playground/example/", http.StripPrefix("/playground/example/", http.FileServerFS(examples.Files)))
	if h.templates == nil {
		return
	}
	// The playground can browse the templates folder. These routes exist only
	// with the playground enabled, which is meant for local template work.
	mux.HandleFunc("GET /playground/templates", func(w http.ResponseWriter, r *http.Request) {
		list, err := h.listTemplates()
		if err != nil {
			send(w, 500, map[string]string{"error": "could not list templates"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		send(w, 200, map[string]any{"templates": list})
	})
	mux.HandleFunc("GET /playground/templates/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := h.readNamed(r.PathValue("name"))
		if err != nil {
			send(w, 404, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", shredpdf.MimeType)
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
}

type templateInfo struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// listTemplates returns the .odt files that readNamed can open, sorted by name.
func (h *handler) listTemplates() ([]templateInfo, error) {
	entries, err := fs.ReadDir(h.templates, ".")
	if err != nil {
		return nil, err
	}
	list := []templateInfo{}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".odt") {
			continue
		}
		info, err := fs.Stat(h.templates, name) // follows symlinks that stay inside the folder
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		list = append(list, templateInfo{Name: name, Size: info.Size(), Modified: info.ModTime().UTC()})
	}
	slices.SortFunc(list, func(a, b templateInfo) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return list, nil
}
