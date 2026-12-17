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
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/petecoop/shredpdf"
	"github.com/petecoop/shredpdf/pdf"
)

const (
	DefaultMaxConcurrent = 8
	DefaultQueueTimeout  = 30 * time.Second
	maxCachedTemplates   = 8
	maxCachedInputSize   = 2 << 20
	maxCachedCost        = 8 << 20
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
	for _, path := range []string{"/templates/inspect", "/templates/validate", "/render", "/render/pdf", "/convert/pdf"} {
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
func (h *handler) touchLocked(key [32]byte) {
	if idx := slices.Index(h.order, key); idx >= 0 && idx < len(h.order)-1 {
		copy(h.order[idx:], h.order[idx+1:])
		h.order[len(h.order)-1] = key
	}
}

func (h *handler) compile(b []byte) (*shredpdf.Template, error) {
	key := sha256.Sum256(b)
	h.mu.Lock()
	if t := h.cache[key]; t != nil {
		h.touchLocked(key)
		h.mu.Unlock()
		return t, nil
	}
	h.mu.Unlock()

	t, err := h.engine.Compile(b)
	if err != nil {
		return nil, err
	}
	if len(b) <= maxCachedInputSize && t.CacheCost() <= maxCachedCost {
		h.mu.Lock()
		if existing := h.cache[key]; existing != nil {
			h.touchLocked(key)
			h.mu.Unlock()
			return existing, nil
		}
		if len(h.order) >= maxCachedTemplates {
			delete(h.cache, h.order[0])
			copy(h.order, h.order[1:])
			h.order[len(h.order)-1] = key
		} else {
			h.order = append(h.order, key)
		}
		h.cache[key] = t
		h.mu.Unlock()
	}
	return t, nil
}

// acquireSlot waits for a request concurrency slot while keeping queued
// uploads out of the parser. It returns false when the request was aborted
// or timed out (writing 503 on timeout).
func (h *handler) acquireSlot(r *http.Request, fail func(int, error)) bool {
	select {
	case h.slots <- struct{}{}:
	default:
		timer := time.NewTimer(h.queueTimeout)
		select {
		case h.slots <- struct{}{}:
			timer.Stop()
		case <-r.Context().Done():
			timer.Stop()
			return false
		case <-timer.C:
			fail(http.StatusServiceUnavailable, errors.New("request queue timeout"))
			return false
		}
	}
	if r.Context().Err() != nil {
		<-h.slots
		return false
	}
	return true
}

func parseData(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if data == nil {
		return nil, errors.New("data must be a JSON object")
	}
	return data, nil
}

func (h *handler) parseStrict(r *http.Request) (bool, error) {
	strict := h.strict
	if r.URL.Query().Has("strict") {
		requested, err := strconv.ParseBool(r.URL.Query().Get("strict"))
		if err != nil {
			return false, errors.New("invalid strict option")
		}
		strict = strict || requested
	}
	return strict, nil
}

func (h *handler) handleInspect(w http.ResponseWriter, r *http.Request, t *shredpdf.Template, fail func(int, error)) {
	q := r.URL.Query()
	opts := shredpdf.InspectOptions{AST: q.Get("ast") == "1"}
	if q.Has("verbose") {
		var err error
		opts.Verbose, err = strconv.ParseBool(q.Get("verbose"))
		if err != nil {
			fail(400, errors.New("invalid verbose option"))
			return
		}
	}
	report := t.InspectWithOptions(opts)
	if q.Get("sample") == "1" {
		send(w, 200, struct {
			shredpdf.Inspection
			Sample map[string]any `json:"sample"`
		}{report, report.Sample()})
		return
	}
	send(w, 200, report)
}

func (h *handler) handleValidate(w http.ResponseWriter, in requestInput, t *shredpdf.Template, data map[string]any, strict bool, render func() (shredpdf.Document, error), fail func(int, error)) {
	if raw := in.schema; len(raw) > 0 {
		var schema shredpdf.Schema
		if err := json.Unmarshal(raw, &schema); err != nil {
			fail(400, err)
			return
		}
		if err := t.ValidateSchema(&schema); err != nil {
			fail(422, err)
			return
		}
	}
	if len(in.data) > 0 {
		var err error
		if strict {
			_, err = render()
		} else {
			err = t.Validate(data)
		}
		if err != nil {
			fail(422, err)
			return
		}
	}
	send(w, 200, map[string]bool{"valid": true})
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
		var issues shredpdf.ValidationErrors
		if !legacy && errors.As(err, &issues) && len(issues) > 0 {
			send(w, status, map[string]any{"error": issues[0].Error(), "errors": issues})
			return
		}
		send(w, status, map[string]string{"error": err.Error()})
	}
	if !h.acquireSlot(r, fail) {
		return
	}
	defer func() { <-h.slots }()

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
		h.handleInspect(w, r, t, fail)
		return
	}
	data, err := parseData(in.data)
	if err != nil {
		fail(400, err)
		return
	}
	strict, err := h.parseStrict(r)
	if err != nil {
		fail(400, err)
		return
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
		h.handleValidate(w, in, t, data, strict, render, fail)
		return
	}
	needsPDF := r.URL.Path != "/render"
	if needsPDF && h.converter == nil {
		fail(503, errors.New("PDF conversion disabled"))
		return
	}
	var timings []string
	contentType := shredpdf.MimeTypeODT
	if r.URL.Path != "/convert/pdf" {
		started := time.Now()
		b, err = render()
		if err != nil {
			fail(422, err)
			return
		}
		timings = append(timings, fmt.Sprintf("%s;dur=%.2f", t.Format(), float64(time.Since(started))/float64(time.Millisecond)))
		contentType = t.Format().MimeType()
	}
	if needsPDF {
		started := time.Now()
		b, err = h.converter.Convert(r.Context(), b)
		if err != nil {
			switch {
			case errors.Is(err, pdf.ErrTimeout):
				fail(504, err)
			case errors.Is(err, pdf.ErrUnavailable):
				fail(503, err)
			default:
				fail(502, err)
			}
			return
		}
		timings = append(timings, fmt.Sprintf("pdf;dur=%.2f", float64(time.Since(started))/float64(time.Millisecond)))
		contentType = "application/pdf"
	}
	for _, timing := range timings {
		w.Header().Add("Server-Timing", timing)
	}
	if legacy {
		name := trimTemplateExt(r.URL.Query().Get("template"))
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
