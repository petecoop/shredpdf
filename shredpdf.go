// Package shredpdf compiles ODT and DOCX templates into reusable, concurrency-safe render plans.
package shredpdf

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/petecoop/shredpdf/internal/engine"
)

const (
	MimeTypeODT  = engine.MimeTypeODT
	MimeTypeDOCX = engine.MimeTypeDOCX
	MaxInput     = engine.MaxInput
)

// Format identifies a supported template archive format.
type Format string

const (
	FormatODT  Format = "odt"
	FormatDOCX Format = "docx"
)

func (f Format) MimeType() string { return engine.Format(f).MimeType() }
func (f Format) Ext() string      { return engine.Format(f).Ext() }

// Filter receives a pipeline value followed by its explicit arguments.
// Callbacks may run concurrently. Treat inputs as read-only.
type Filter func(value any, args ...any) (any, error)

// Function receives explicit call arguments in template expressions.
// Callbacks may run concurrently. Treat inputs as read-only.
type Function func(args ...any) (any, error)

// Converter turns rendered ODT or DOCX bytes into a PDF.
type Converter interface {
	Convert(context.Context, []byte) ([]byte, error)
}

// Document holds a rendered ODT or DOCX archive.
type Document []byte

func (d Document) Format() Format                                       { return DetectFormat(d) }
func (d Document) Save(path string) error                               { return os.WriteFile(path, d, 0600) }
func (d Document) PDF(ctx context.Context, c Converter) ([]byte, error) { return c.Convert(ctx, d) }

// Engine holds application-specific extensions. Each compilation snapshots the registry.
type Engine struct {
	inner *engine.Engine
}

// New returns an Engine with no custom extensions registered.
func New() *Engine { return &Engine{inner: engine.New()} }

func (e *Engine) eng() *engine.Engine {
	if e == nil || e.inner == nil {
		return engine.New()
	}
	return e.inner
}

// RegisterFilter adds a pipeline operation without overriding built-ins.
func (e *Engine) RegisterFilter(name string, f Filter) error {
	if f == nil {
		return e.eng().RegisterFilter(name, nil)
	}
	return e.eng().RegisterFilter(name, engine.Filter(f))
}

// RegisterFunction allows direct calls by name in expressions.
func (e *Engine) RegisterFunction(name string, f Function) error {
	if f == nil {
		return e.eng().RegisterFunction(name, nil)
	}
	return e.eng().RegisterFunction(name, engine.Function(f))
}

// RegisterInclude declares a trusted, plain-text template fragment with one paragraph per line.
func (e *Engine) RegisterInclude(name, source string) error {
	return e.eng().RegisterInclude(name, source)
}

// Open reads and compiles an ODT or DOCX template from disk.
func (e *Engine) Open(path string) (*Template, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Read one byte past the limit so Compile reports an oversized archive.
	b, err := io.ReadAll(io.LimitReader(f, MaxInput+1))
	if err != nil {
		return nil, err
	}
	return e.Compile(b)
}

// Compile binds this engine’s current extensions to a reusable template.
func (e *Engine) Compile(data []byte) (*Template, error) {
	t, err := e.eng().Compile(data)
	if err != nil {
		return nil, err
	}
	return &Template{inner: t}, nil
}

// Open reads and compiles an ODT or DOCX template from disk using the default engine.
func Open(path string) (*Template, error) { return New().Open(path) }

// Compile copies the archive so the caller may reuse its input buffer.
func Compile(data []byte) (*Template, error) { return New().Compile(data) }

// CheckArchive verifies ODT or DOCX archive limits without interpreting template markers.
func CheckArchive(data []byte) error { return engine.CheckArchive(data) }

// DetectFormat inspects a ZIP archive's directory to distinguish DOCX from ODT.
func DetectFormat(data []byte) Format { return Format(engine.DetectFormat(data)) }

// Template is a compiled, concurrency-safe ODT or DOCX render plan.
type Template struct {
	inner *engine.Template
}

// Format reports whether this template is ODT or DOCX.
func (t *Template) Format() Format { return Format(t.inner.Format()) }

// CacheCost estimates retained bytes for cache admission, including expanded XML.
func (t *Template) CacheCost() int { return t.inner.CacheCost() }

// Render fills the template using a background context.
func (t *Template) Render(data any) (Document, error) {
	return t.RenderContext(context.Background(), data)
}

// RenderContext fills the template and checks ctx for cancellation.
func (t *Template) RenderContext(ctx context.Context, data any) (Document, error) {
	doc, err := t.inner.RenderContext(ctx, data)
	return Document(doc), wrapError(err)
}

// RenderStrict validates input and rejects missing values in selected output expressions.
func (t *Template) RenderStrict(data any) (Document, error) {
	return t.RenderStrictContext(context.Background(), data)
}

// RenderStrictContext is the cancellable form of RenderStrict.
func (t *Template) RenderStrictContext(ctx context.Context, data any) (Document, error) {
	doc, err := t.inner.RenderStrictContext(ctx, data)
	return Document(doc), wrapError(err)
}

// Validate checks a JSON-compatible value against the inferred input schema.
func (t *Template) Validate(data any) error {
	return wrapError(t.inner.Validate(data))
}

// ValidateSchema checks the template's referenced paths against an application's
// available fields. It accepts the same object/array subset emitted by Inspect.
func (t *Template) ValidateSchema(available *Schema) error {
	return t.inner.ValidateSchema(toEngineSchema(available))
}

// Inspect returns the full variable report, including source locations.
func (t *Template) Inspect() Inspection {
	return fromEngineInspection(t.inner.Inspect())
}

// InspectWithOptions returns a compact report unless additional details are requested.
func (t *Template) InspectWithOptions(opts InspectOptions) Inspection {
	return fromEngineInspection(t.inner.InspectWithOptions(engine.InspectOptions{
		Verbose: opts.Verbose,
		AST:     opts.AST,
	}))
}

// AST returns template operations grouped by XML part, including source locations.
func (t *Template) AST() map[string][]Node {
	return fromEngineAST(t.inner.AST())
}

// Schema is a JSON Schema subset. No type constraint means the type is unknown.
type Schema struct {
	Title      string             `json:"title,omitempty"`
	Default    any                `json:"default,omitempty"`
	Type       string             `json:"type,omitempty"`
	Format     string             `json:"format,omitempty"`
	Properties map[string]*Schema `json:"properties,omitempty"`
	Items      *Schema            `json:"items,omitempty"`
	Required   []string           `json:"required,omitempty"`
}

// Variable describes one input path referenced by a template.
type Variable struct {
	Label     string   `json:"label,omitempty"`
	Path      string   `json:"path"`
	Type      string   `json:"type"`
	Required  bool     `json:"required"`
	Locations []string `json:"locations,omitempty"`
}

// InspectOptions selects additional details for an inspection report.
type InspectOptions struct {
	Verbose bool // Include variable and AST source locations.
	AST     bool // Include template operations grouped by XML part.
}

// Inspection summarizes the inputs, schema, warnings, and optional AST of a template.
type Inspection struct {
	AST       map[string][]Node `json:"ast,omitempty"`
	Variables []*Variable       `json:"variables"`
	Schema    *Schema           `json:"schema"`
	Warnings  []string          `json:"warnings,omitempty"`
}

// Sample returns fresh example input for editing. Inference cannot guarantee
// that the result satisfies runtime expressions or custom filters.
func (i Inspection) Sample() map[string]any {
	return engine.Inspection{Schema: toEngineSchema(i.Schema)}.Sample()
}

// Node is a detached, JSON-friendly view of template operations without the
// original XML, binary assets, callbacks or rendered data.
type Node struct {
	Kind       string `json:"kind"`
	Name       string `json:"name,omitempty"`
	Location   string `json:"location,omitempty"`
	Value      any    `json:"value,omitempty"`
	Expression *Node  `json:"expression,omitempty"`
	Children   []Node `json:"children,omitempty"`
	Otherwise  []Node `json:"otherwise,omitempty"`
}

// ValidationError identifies one invalid input by its JSON path.
type ValidationError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e ValidationError) Error() string { return e.Path + " " + e.Message }

// ValidationErrors lists schema failures in path order, with arrays in input order.
type ValidationErrors []ValidationError

func (errs ValidationErrors) Error() string {
	switch len(errs) {
	case 0:
		return ""
	case 1:
		return errs[0].Error()
	}
	var b strings.Builder
	b.WriteString(errs[0].Error())
	for _, err := range errs[1:] {
		b.WriteString("; ")
		b.WriteString(err.Error())
	}
	return b.String()
}

// RenderError wraps a failure while producing a document.
type RenderError struct{ Err error }

func (e *RenderError) Error() string { return e.Err.Error() }
func (e *RenderError) Unwrap() error { return e.Err }

func wrapError(err error) error {
	if err == nil {
		return nil
	}
	var re *engine.RenderError
	if errors.As(err, &re) {
		return &RenderError{Err: wrapError(re.Err)}
	}
	var ve engine.ValidationErrors
	if errors.As(err, &ve) {
		out := make(ValidationErrors, len(ve))
		for i, issue := range ve {
			out[i] = ValidationError{Path: issue.Path, Message: issue.Message}
		}
		return out
	}
	return err
}

func toEngineSchema(s *Schema) *engine.Schema {
	if s == nil {
		return nil
	}
	out := &engine.Schema{
		Title:    s.Title,
		Default:  s.Default,
		Type:     s.Type,
		Format:   s.Format,
		Items:    toEngineSchema(s.Items),
		Required: s.Required,
	}
	if s.Properties != nil {
		out.Properties = make(map[string]*engine.Schema, len(s.Properties))
		for k, v := range s.Properties {
			out.Properties[k] = toEngineSchema(v)
		}
	}
	return out
}

func fromEngineSchema(s *engine.Schema) *Schema {
	if s == nil {
		return nil
	}
	out := &Schema{
		Title:    s.Title,
		Default:  s.Default,
		Type:     s.Type,
		Format:   s.Format,
		Items:    fromEngineSchema(s.Items),
		Required: s.Required,
	}
	if s.Properties != nil {
		out.Properties = make(map[string]*Schema, len(s.Properties))
		for k, v := range s.Properties {
			out.Properties[k] = fromEngineSchema(v)
		}
	}
	return out
}

func fromEngineNode(n *engine.Node) *Node {
	if n == nil {
		return nil
	}
	out := &Node{
		Kind:       n.Kind,
		Name:       n.Name,
		Location:   n.Location,
		Value:      n.Value,
		Expression: fromEngineNode(n.Expression),
	}
	if len(n.Children) > 0 {
		out.Children = make([]Node, len(n.Children))
		for i := range n.Children {
			out.Children[i] = *fromEngineNode(&n.Children[i])
		}
	}
	if len(n.Otherwise) > 0 {
		out.Otherwise = make([]Node, len(n.Otherwise))
		for i := range n.Otherwise {
			out.Otherwise[i] = *fromEngineNode(&n.Otherwise[i])
		}
	}
	return out
}

func fromEngineAST(ast map[string][]engine.Node) map[string][]Node {
	if ast == nil {
		return nil
	}
	out := make(map[string][]Node, len(ast))
	for k, nodes := range ast {
		dst := make([]Node, len(nodes))
		for i := range nodes {
			dst[i] = *fromEngineNode(&nodes[i])
		}
		out[k] = dst
	}
	return out
}

func fromEngineInspection(ins engine.Inspection) Inspection {
	vars := make([]*Variable, len(ins.Variables))
	for i, v := range ins.Variables {
		vars[i] = &Variable{
			Label:     v.Label,
			Path:      v.Path,
			Type:      v.Type,
			Required:  v.Required,
			Locations: v.Locations,
		}
	}
	return Inspection{
		AST:       fromEngineAST(ins.AST),
		Variables: vars,
		Schema:    fromEngineSchema(ins.Schema),
		Warnings:  ins.Warnings,
	}
}
