package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strings"

	"github.com/petecoop/shredpdf"
)

type requestInput struct {
	template     []byte
	data, schema json.RawMessage
}

func (h *handler) readInput(r *http.Request) (requestInput, error) {
	var in requestInput
	q := r.URL.Query()
	name := q.Get("template")
	if q.Has("vars") {
		in.data = json.RawMessage(q.Get("vars"))
		if len(in.data) == 0 {
			return in, errors.New("empty vars")
		}
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case media == "multipart/form-data":
		if h.noUploads && name == "" {
			return in, errors.New("template uploads disabled")
		}
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			if r.MultipartForm != nil {
				r.MultipartForm.RemoveAll()
			}
			return in, err
		}
		defer r.MultipartForm.RemoveAll()
		if !q.Has("vars") {
			in.data = json.RawMessage(r.PostForm.Get("data"))
		}
		in.schema = json.RawMessage(r.PostForm.Get("schema"))
		files := r.MultipartForm.File["template"]
		if len(files) > 0 {
			if h.noUploads {
				return in, errors.New("template uploads disabled")
			}
			if len(files) != 1 || q.Has("template") {
				return in, errors.New("specify one template source")
			}
			f, err := files[0].Open()
			if err != nil {
				return in, err
			}
			defer f.Close()
			in.template, err = readTemplate(f)
			return in, err
		}
	case !q.Has("vars") && r.Method == http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return in, err
		}
		in.data = body
	}
	if name == "" {
		return in, errors.New("no template specified")
	}
	var err error
	in.template, err = h.readNamed(name)
	return in, err
}

// readNamed reads one template from the templates folder by name, with or
// without the .odt or .docx extension.
func (h *handler) readNamed(name string) ([]byte, error) {
	if h.templates == nil {
		return nil, errors.New("disk templates disabled")
	}
	candidates, err := templateCandidates(name)
	if err != nil {
		return nil, err
	}
	for _, candidate := range candidates {
		f, err := h.templates.Open(candidate)
		if err != nil {
			continue
		}
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			f.Close()
			continue
		}
		b, err := readTemplate(f)
		f.Close()
		return b, err
	}
	return nil, errors.New("template unavailable")
}

// templateCandidates checks a requested template name and returns the filename
// candidates to look up in the templates folder.
func templateCandidates(name string) ([]string, error) {
	// Accept a single filename only. The CLI supplies a rooted filesystem to
	// additionally prevent a symlink inside the directory from escaping.
	if !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "/\\:\x00") || strings.HasPrefix(name, ".") {
		return nil, errors.New("invalid template name")
	}
	if strings.HasSuffix(name, ".odt") || strings.HasSuffix(name, ".docx") {
		return []string{name}, nil
	}
	return []string{name + ".odt", name + ".docx"}, nil
}

func trimTemplateExt(name string) string {
	if strings.HasSuffix(name, ".docx") {
		return strings.TrimSuffix(name, ".docx")
	}
	return strings.TrimSuffix(name, ".odt")
}
func readTemplate(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, shredpdf.MaxInput+1))
	if err != nil {
		return nil, errors.New("could not read template")
	}
	if len(b) > shredpdf.MaxInput {
		return nil, fmt.Errorf("template exceeds %d bytes", shredpdf.MaxInput)
	}
	return b, nil
}
