package server

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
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
		w.Header().Set("Content-Type", shredpdf.DetectFormat(b).MimeType())
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	if h.samples == nil {
		return
	}
	mux.HandleFunc("GET /playground/samples/{name}", func(w http.ResponseWriter, r *http.Request) {
		b, err := h.readSample(r.PathValue("name"))
		if err != nil {
			send(w, 404, map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
}

// maxSample caps one sample file, matching the multipart data limit.
const maxSample = 4 << 20

// sampleName maps a template name to its sample file, e.g. invoice.odt or
// invoice.docx to invoice.json.
func sampleName(name string) (string, error) {
	if _, err := templateCandidates(name); err != nil {
		return "", err
	}
	return trimTemplateExt(name) + ".json", nil
}

// readSample reads the sample data for one template. It must be a JSON object.
func (h *handler) readSample(name string) ([]byte, error) {
	name, err := sampleName(name)
	if err != nil {
		return nil, err
	}
	f, err := h.samples.Open(name)
	if err != nil {
		return nil, errors.New("sample unavailable")
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("sample unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxSample+1))
	if err != nil || len(b) > maxSample {
		return nil, errors.New("sample unavailable")
	}
	var obj map[string]any
	if json.Unmarshal(b, &obj) != nil || obj == nil {
		return nil, errors.New("sample " + name + " is not a JSON object")
	}
	return b, nil
}

// hasSample reports whether readSample can probably open the template's sample.
func (h *handler) hasSample(template string) bool {
	if h.samples == nil {
		return false
	}
	name, err := sampleName(template)
	if err != nil {
		return false
	}
	info, err := fs.Stat(h.samples, name)
	return err == nil && info.Mode().IsRegular()
}

type templateInfo struct {
	Name     string    `json:"name"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	Sample   bool      `json:"sample,omitempty"` // a matching file exists in the samples folder
}

// listTemplates returns the .odt and .docx files that readNamed can open, sorted by name.
func (h *handler) listTemplates() ([]templateInfo, error) {
	entries, err := fs.ReadDir(h.templates, ".")
	if err != nil {
		return nil, err
	}
	list := []templateInfo{}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || !(strings.HasSuffix(name, ".odt") || strings.HasSuffix(name, ".docx")) {
			continue
		}
		info, err := fs.Stat(h.templates, name) // follows symlinks that stay inside the folder
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		list = append(list, templateInfo{Name: name, Size: info.Size(), Modified: info.ModTime().UTC(), Sample: h.hasSample(name)})
	}
	slices.SortFunc(list, func(a, b templateInfo) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return list, nil
}
