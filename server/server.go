// Package server exposes the template library through a mountable HTTP handler.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/petecoop/shredpdf"
)

const (
	DefaultMaxConcurrent = 8
	DefaultQueueTimeout  = 30 * time.Second
)

// Options configures one handler. Configure the engine before serving requests.
type Options struct {
	Converter     shredpdf.Converter
	Templates     fs.FS
	Engine        *shredpdf.Engine
	Playground    bool
	NoUploads     bool
	NoConvert     bool
	Strict        bool
	RenderTimeout time.Duration
	// MaxConcurrent limits active document requests. Non-positive values use DefaultMaxConcurrent.
	MaxConcurrent int
	// QueueTimeout limits the wait before reading a request body. Non-positive values use DefaultQueueTimeout.
	QueueTimeout time.Duration
	// Samples is an optional folder of JSON data for the playground. A file
	// named like a template, such as invoice.json for invoice.odt, fills the
	// form when that template is opened from the templates folder.
	Samples fs.FS
}
type handler struct {
	noUploads, strict           bool
	renderTimeout, queueTimeout time.Duration
	engine                      *shredpdf.Engine
	templates                   fs.FS
	samples                     fs.FS
	converter                   shredpdf.Converter
	mu                          sync.Mutex
	cache                       map[[32]byte]*shredpdf.Template
	order                       [][32]byte
	slots                       chan struct{}
}

// New returns a bounded HTTP handler. A nil converter disables PDF routes.
func New(c shredpdf.Converter) http.Handler {
	return WithTemplates(c, nil)
}

// WithTemplates serves multipart uploads and named documents from a caller-owned FS.
// Use os.Root.FS for directories containing untrusted symlinks.
func WithTemplates(c shredpdf.Converter, templates fs.FS) http.Handler {
	return NewHandler(Options{Templates: templates, Converter: c})
}

// NewHandler mounts the document API and optionally the embedded playground.
func NewHandler(o Options) http.Handler {
	if o.Engine == nil {
		o.Engine = shredpdf.New()
	}
	if o.RenderTimeout <= 0 {
		o.RenderTimeout = 30 * time.Second
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = DefaultMaxConcurrent
	}
	if o.QueueTimeout <= 0 {
		o.QueueTimeout = DefaultQueueTimeout
	}
	h := &handler{
		queueTimeout: o.QueueTimeout,
		noUploads:    o.NoUploads, strict: o.Strict, renderTimeout: o.RenderTimeout,
		engine: o.Engine, templates: o.Templates, samples: o.Samples, converter: o.Converter,
		cache: make(map[[32]byte]*shredpdf.Template), slots: make(chan struct{}, o.MaxConcurrent),
	}
	mux := http.NewServeMux()
	if o.Playground && !o.NoUploads {
		mountPlayground(mux, h)
	}
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, map[string]bool{"ok": true, "pdf": o.Converter != nil})
	})
	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		ready := true
		if probe, ok := o.Converter.(interface{ Ready() bool }); ok {
			ready = probe.Ready()
		}
		status := 200
		if !ready {
			status = 503
		}
		send(w, status, map[string]bool{"ready": ready})
	})
	for _, path := range []string{"/templates/inspect", "/templates/validate", "/render/odt", "/render/pdf", "/convert/pdf"} {
		if o.NoConvert && path == "/convert/pdf" {
			continue
		}
		mux.HandleFunc("POST "+path, h.execute)
	}
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /{$}", h.execute)
	}
	return mux
}
func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func (h *handler) compile(b []byte) (*shredpdf.Template, error) {
	key := sha256.Sum256(b)
	h.mu.Lock()
	defer h.mu.Unlock()
	if t := h.cache[key]; t != nil {
		return t, nil
	}
	t, err := h.engine.Compile(b)
	if err != nil {
		return nil, err
	}
	if len(b) <= 2<<20 && t.CacheCost() <= 8<<20 {
		if len(h.order) >= 8 {
			delete(h.cache, h.order[0])
			h.order = h.order[1:]
		}
		h.cache[key] = t
		h.order = append(h.order, key)
	}
	return t, nil
}
func (h *handler) execute(w http.ResponseWriter, r *http.Request) {
	legacy := r.URL.Path == "/"
	fail := func(status int, err error) {
		if errors.Is(err, context.DeadlineExceeded) && status == 422 {
			status = 504
		}
		if legacy && status == 422 {
			status = 400
		}
		send(w, status, map[string]string{"error": err.Error()})
	}
	// Keep queued uploads out of the parser until a slot is available.
	select {
	case h.slots <- struct{}{}:
	default:
		timer := time.NewTimer(h.queueTimeout)
		select {
		case h.slots <- struct{}{}:
			timer.Stop()
		case <-r.Context().Done():
			timer.Stop()
			return
		case <-timer.C:
			fail(http.StatusServiceUnavailable, errors.New("request queue timeout"))
			return
		}
	}
	defer func() { <-h.slots }()
	if r.Context().Err() != nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, shredpdf.MaxInput+(10<<20))
	in, err := h.readInput(r)
	if err != nil {
		fail(400, err)
		return
	}
	b := in.template
	var t *shredpdf.Template
	if r.URL.Path == "/convert/pdf" {
		err = shredpdf.CheckArchive(b)
	} else {
		t, err = h.compile(b)
	}
	if err != nil {
		fail(422, err)
		return
	}
	if r.URL.Path == "/templates/inspect" {
		q := r.URL.Query()
		opts := shredpdf.InspectOptions{AST: q.Get("ast") == "1"}
		if q.Has("verbose") {
			opts.Verbose, err = strconv.ParseBool(q.Get("verbose"))
			if err != nil {
				fail(400, errors.New("invalid verbose option"))
				return
			}
		}
		send(w, 200, t.InspectWithOptions(opts))
		return
	}
	var data map[string]any
	if raw := in.data; len(raw) > 0 {
		if err = json.Unmarshal(raw, &data); err != nil || data == nil {
			if err == nil {
				err = fmt.Errorf("data must be a JSON object")
			}
			fail(400, err)
			return
		}
	}
	strict := h.strict
	if r.URL.Query().Has("strict") {
		requested, parseErr := strconv.ParseBool(r.URL.Query().Get("strict"))
		if parseErr != nil {
			fail(400, fmt.Errorf("invalid strict option"))
			return
		}
		strict = strict || requested
	}
	render := func() (shredpdf.Document, error) {
		ctx, cancel := context.WithTimeout(r.Context(), h.renderTimeout)
		defer cancel()
		if strict {
			return t.RenderStrictContext(ctx, data)
		}
		return t.RenderContext(ctx, data)
	}
	if r.URL.Path == "/templates/validate" {
		if raw := in.schema; len(raw) > 0 {
			var schema shredpdf.Schema
			if err = json.Unmarshal(raw, &schema); err != nil {
				fail(400, err)
				return
			}
			if err = t.ValidateSchema(&schema); err != nil {
				fail(422, err)
				return
			}
		}
		if len(in.data) > 0 {
			if strict {
				_, err = render()
			} else {
				err = t.Validate(data)
			}
		}
		if err != nil {
			fail(422, err)
			return
		}
		send(w, 200, map[string]bool{"valid": true})
		return
	}
	started := time.Now()
	if r.URL.Path != "/convert/pdf" {
		b, err = render()
		if err != nil {
			fail(422, err)
			return
		}
	}
	w.Header().Set("Server-Timing", fmt.Sprintf("odt;dur=%.2f", float64(time.Since(started))/1e6))
	contentType := shredpdf.MimeType
	if r.URL.Path != "/render/odt" {
		if h.converter == nil {
			fail(503, fmt.Errorf("PDF conversion disabled"))
			return
		}
		started = time.Now()
		b, err = h.converter.Convert(r.Context(), b)
		if err != nil {
			fail(502, err)
			return
		}
		w.Header().Add("Server-Timing", fmt.Sprintf("pdf;dur=%.2f", float64(time.Since(started))/1e6))
		contentType = "application/pdf"
	}
	if legacy {
		name := strings.TrimSuffix(r.URL.Query().Get("template"), ".odt")
		if name == "" {
			name = "document"
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": name + ".pdf"}))
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
