// Package engine compiles ODT and DOCX templates into reusable, concurrency-safe render plans.
package engine

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/petecoop/shredpdf/internal/expr"
)

const (
	MimeTypeODT  = "application/vnd.oasis.opendocument.text"
	MimeTypeDOCX = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	MaxInput     = 32 << 20
	maxExpanded  = 64 << 20
)

// Format identifies a supported template archive format.
type Format string

const (
	FormatODT  Format = "odt"
	FormatDOCX Format = "docx"
)

func (f Format) MimeType() string {
	if f == FormatDOCX {
		return MimeTypeDOCX
	}
	return MimeTypeODT
}

func (f Format) Ext() string {
	if f == FormatDOCX {
		return ".docx"
	}
	return ".odt"
}

type Template struct {
	format       Format
	manifest     []byte
	contentTypes []byte
	rootRels     []byte
	partRels     map[string][]byte
	partMaxRId   map[string]int
	mediaNames   map[string]bool
	maxDocPrID   int
	skipFiles    map[string]bool
	inputSize    int
	cost         int
	fields       map[string]*field
	optional     map[string]bool // field paths declared required=false
	files        []*zip.File
	parts        map[string]*node
	partOrder    []string
	inspectOnce  sync.Once
	compact      Inspection
}

type Document []byte

func (t *Template) Format() Format {
	if t.format == "" {
		return FormatODT
	}
	return t.format
}

// DetectFormat inspects a ZIP archive's directory to distinguish DOCX from ODT.
func DetectFormat(data []byte) Format {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return FormatODT
	}
	hasDocx, hasMimetype := false, false
	for _, f := range z.File {
		switch f.Name {
		case "mimetype":
			hasMimetype = true
		case "word/document.xml":
			hasDocx = true
		}
	}
	if hasDocx && !hasMimetype {
		return FormatDOCX
	}
	return FormatODT
}

// Compile copies the archive so the caller may reuse its input buffer.
func Compile(data []byte) (*Template, error) { return load(data, true, registry{}) }

// CheckArchive verifies ODT or DOCX archive limits without interpreting template markers.
func CheckArchive(data []byte) error { _, err := load(data, false, registry{}); return err }

func load(data []byte, compile bool, reg registry) (*Template, error) {
	if len(data) > MaxInput {
		return nil, fmt.Errorf("archive exceeds %d bytes", MaxInput)
	}
	src := data
	if compile {
		src = bytes.Clone(data)
	}
	z, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		return nil, err
	}
	if len(z.File) > 2048 {
		return nil, fmt.Errorf("too many entries")
	}
	t := &Template{
		inputSize:  len(data),
		cost:       len(data),
		fields:     map[string]*field{},
		optional:   map[string]bool{},
		files:      z.File,
		parts:      map[string]*node{},
		partRels:   map[string][]byte{},
		partMaxRId: map[string]int{},
		mediaNames: map[string]bool{},
		skipFiles:  map[string]bool{},
	}
	seen := map[string]bool{}
	entries := map[string][]byte{}
	left := int64(maxExpanded)
	for _, f := range z.File {
		name := f.Name
		if seen[name] || !fs.ValidPath(strings.TrimSuffix(name, "/")) || strings.Contains(name, "\\") || f.Flags&1 != 0 || f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("invalid entry %.100q", name)
		}
		seen[name] = true
		if f.UncompressedSize64 > uint64(left) {
			return nil, fmt.Errorf("archive expansion limit exceeded")
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, left+1))
		r.Close()
		if err != nil {
			return nil, err
		}
		left -= int64(len(b))
		if left < 0 {
			return nil, fmt.Errorf("archive expansion limit exceeded")
		}
		if strings.HasPrefix(name, "word/media/") {
			t.mediaNames[name] = true
		}
		switch name {
		case "mimetype", "[Content_Types].xml":
			entries[name] = b
		case "META-INF/manifest.xml", "content.xml", "styles.xml", "_rels/.rels":
			if compile {
				entries[name] = b
			}
		default:
			if compile && (strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels")) {
				entries[name] = b
			}
		}
	}

	if seen["mimetype"] {
		if err := t.loadODT(seen, entries, compile, reg); err != nil {
			return nil, err
		}
		return t, nil
	}
	if seen["[Content_Types].xml"] && seen["word/document.xml"] {
		if err := t.loadDOCX(seen, entries, compile, reg); err != nil {
			return nil, err
		}
		return t, nil
	}
	return nil, fmt.Errorf("expected ODT or DOCX archive")
}

func (t *Template) indexPart(name string, root *node) error {
	var walk func(*node) error
	walk = func(n *node) error {
		t.cost += 256 + len(n.raw) + len(n.end) + len(n.name)
		if n.value != nil {
			t.cost += expressionCost(n.value)
		}
		if f := n.field; f != nil {
			if t.fields[f.path] != nil {
				return fmt.Errorf("%s: duplicate field %s", n.loc, f.path)
			}
			t.fields[f.path] = f
			if f.required != nil && !*f.required {
				t.optional[f.path] = true
			}
		}
		for _, children := range [][]*node{n.children, n.other} {
			for _, child := range children {
				if err := walk(child); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(root); err != nil {
		return err
	}
	t.parts[name] = root
	t.partOrder = append(t.partOrder, name)
	return nil
}

// CacheCost estimates retained bytes for cache admission, including expanded XML.
func (t *Template) CacheCost() int { return t.cost }

func expressionCost(e *expr.Expr) int {
	size := 128 + len(e.Name) + len(e.Path)*24
	if v, ok := e.Value.(string); ok {
		size += len(v)
	}
	for _, child := range e.Args {
		size += expressionCost(child)
	}
	return size
}
