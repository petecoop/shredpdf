// Package shredpdf compiles Writer templates into reusable, concurrency-safe render plans.
package shredpdf

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"maps"
	"os"
	"strconv"
	"strings"
	"sync"
)

const MimeType = "application/vnd.oasis.opendocument.text"
const MaxInput = 32 << 20
const maxExpanded = 64 << 20

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32<<10)
		return &b
	},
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

func (d Document) Format() Format { return DetectFormat(d) }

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

func (d Document) Save(path string) error { return os.WriteFile(path, d, 0600) }

type Converter interface {
	Convert(context.Context, []byte) ([]byte, error)
}

func (d Document) PDF(ctx context.Context, c Converter) ([]byte, error) { return c.Convert(ctx, d) }

func Open(path string) (*Template, error) { return New().Open(path) }
func (e *Engine) Open(path string) (*Template, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxInput+1))
	if err != nil {
		return nil, err
	}
	return e.Compile(b)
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

	visit := func(root *node) error {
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
		return walk(root)
	}

	if seen["mimetype"] {
		if string(entries["mimetype"]) != MimeType {
			return nil, fmt.Errorf("expected ODT mimetype")
		}
		if !seen["content.xml"] {
			return nil, fmt.Errorf("missing content.xml or mimetype")
		}
		t.format = FormatODT
		if !compile {
			return t, nil
		}
		if b := entries["META-INF/manifest.xml"]; len(b) > 0 {
			t.manifest, err = withoutPreviews(b)
			if err != nil {
				return nil, fmt.Errorf("manifest: %w", err)
			}
			t.cost += len(t.manifest)
		}
		for _, name := range []string{"content.xml", "styles.xml"} {
			b, ok := entries[name]
			if !ok {
				continue
			}
			root, err := (&compiler{file: name, format: FormatODT, registry: reg}).compile(b)
			if err != nil {
				return nil, err
			}
			if err := visit(root); err != nil {
				return nil, err
			}
			t.parts[name] = root
			t.partOrder = append(t.partOrder, name)
		}
		return t, nil
	}

	if seen["[Content_Types].xml"] && seen["word/document.xml"] {
		if _, err := ensureDocxContentTypes(entries["[Content_Types].xml"], false, false); err != nil {
			return nil, fmt.Errorf("content types: %w", err)
		}
		t.format = FormatDOCX
		if !compile {
			return t, nil
		}
		t.contentTypes = entries["[Content_Types].xml"]
		t.cost += len(t.contentTypes)
		if b := entries["_rels/.rels"]; len(b) > 0 {
			cleaned, removed, err := withoutDocxThumbnail(b)
			if err != nil {
				return nil, fmt.Errorf("relationships: %w", err)
			}
			t.rootRels = cleaned
			t.cost += len(t.rootRels)
			for _, p := range removed {
				t.skipFiles[p] = true
			}
		}
		partOrder, err := parseDocxParts(entries["word/_rels/document.xml.rels"], seen)
		if err != nil {
			return nil, fmt.Errorf("document relationships: %w", err)
		}
		for _, part := range partOrder {
			b, ok := entries[part]
			if !ok {
				continue
			}
			c := &compiler{file: part, format: FormatDOCX, registry: reg}
			root, err := c.compile(b)
			if err != nil {
				return nil, err
			}
			if c.maxDocPrID > t.maxDocPrID {
				t.maxDocPrID = c.maxDocPrID
			}
			if err := visit(root); err != nil {
				return nil, err
			}
			t.parts[part] = root
			t.partOrder = append(t.partOrder, part)
			if rb := entries[relsPathFor(part)]; len(rb) > 0 {
				maxID, err := scanMaxRId(rb)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", relsPathFor(part), err)
				}
				t.partRels[part] = rb
				t.partMaxRId[part] = maxID
				t.cost += len(rb)
			}
		}
		return t, nil
	}

	return nil, fmt.Errorf("expected ODT or DOCX archive")
}

// CacheCost estimates retained bytes for cache admission, including expanded XML.
func (t *Template) CacheCost() int { return t.cost }

func expressionCost(e *expr) int {
	size := 128 + len(e.name) + len(e.path)*24
	if v, ok := e.value.(string); ok {
		size += len(v)
	}
	for _, child := range e.args {
		size += expressionCost(child)
	}
	return size
}

func (t *Template) Render(data any) (Document, error) {
	return t.RenderContext(context.Background(), data)
}
func (t *Template) RenderContext(ctx context.Context, data any) (Document, error) {
	return t.render(ctx, data, false)
}

// RenderStrict validates input and rejects missing values in selected output expressions.
func (t *Template) RenderStrict(data any) (Document, error) {
	return t.RenderStrictContext(context.Background(), data)
}

// RenderStrictContext is the cancellable form of RenderStrict.
func (t *Template) RenderStrictContext(ctx context.Context, data any) (Document, error) {
	return t.render(ctx, data, true)
}
func (t *Template) render(ctx context.Context, data any, strict bool) (doc Document, err error) {
	defer func() {
		if err != nil {
			err = &RenderError{Err: err}
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m, err := normalize(data)
	if err != nil {
		return nil, err
	}
	m = t.defaults(m)
	if strict {
		if err := t.compactInspect().Schema.validate(m, "$"); err != nil {
			return nil, err
		}
	}
	if t.Format() == FormatDOCX {
		return t.renderDOCX(ctx, m, strict)
	}
	var buf bytes.Buffer
	if t.inputSize > 0 {
		buf.Grow(t.inputSize)
	}
	z := zip.NewWriter(&buf)
	w, err := z.CreateRaw(&zip.FileHeader{Name: "mimetype", Method: zip.Store, CRC32: crc32.ChecksumIEEE([]byte(MimeType)), CompressedSize64: uint64(len(MimeType)), UncompressedSize64: uint64(len(MimeType))})
	if err != nil {
		return nil, err
	}
	if _, err = io.WriteString(w, MimeType); err != nil {
		return nil, err
	}
	r := renderer{strict: strict, ctx: ctx, left: maxExpanded, steps: 2000000}
	var scratchPtr *[]byte
	defer func() {
		if scratchPtr != nil {
			copyBufPool.Put(scratchPtr)
		}
	}()
	for _, f := range t.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if strings.HasPrefix(f.Name, "Thumbnails/") {
			continue
		}
		if f.Name == "META-INF/manifest.xml" {
			w, err := z.Create(f.Name)
			if err != nil {
				return nil, err
			}
			r.w = w
			if err = r.writeBytes(t.manifest); err != nil {
				return nil, err
			}
			continue
		}
		if f.Name == "mimetype" {
			continue
		}
		if root := t.parts[f.Name]; root != nil {
			w, err := z.Create(f.Name)
			if err != nil {
				return nil, err
			}
			r.w = w
			if err = r.render(root, &scope{fields: t.fields, data: map[string]any{}, parent: &scope{data: m}}); err != nil {
				return nil, err
			}
		} else {
			r.left -= int(f.UncompressedSize64)
			if r.left < 0 {
				return nil, fmt.Errorf("output too large")
			}
			// Preserve compressed assets without allocating a new copy buffer per entry.
			if f.FileInfo().IsDir() {
				if _, err = z.Create(f.Name); err != nil {
					return nil, err
				}
				continue
			}
			if scratchPtr == nil {
				scratchPtr = copyBufPool.Get().(*[]byte)
			}
			raw, err := f.OpenRaw()
			if err != nil {
				return nil, err
			}
			header := f.FileHeader
			dest, err := z.CreateRaw(&header)
			if err != nil {
				return nil, err
			}
			if _, err = io.CopyBuffer(dest, raw, *scratchPtr); err != nil {
				return nil, err
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (t *Template) renderDOCX(ctx context.Context, m map[string]any, strict bool) (Document, error) {
	var buf bytes.Buffer
	if t.inputSize > 0 {
		buf.Grow(t.inputSize)
	}
	z := zip.NewWriter(&buf)
	mediaNames := maps.Clone(t.mediaNames)
	if mediaNames == nil {
		mediaNames = map[string]bool{}
	}
	partMaxRId := maps.Clone(t.partMaxRId)
	if partMaxRId == nil {
		partMaxRId = map[string]int{}
	}
	state := &docxRenderState{
		nextDocPr:  t.maxDocPrID,
		mediaNames: mediaNames,
		partMaxRId: partMaxRId,
	}
	r := renderer{format: FormatDOCX, docx: state, strict: strict, ctx: ctx, left: maxExpanded, steps: 2000000}
	written := map[string]bool{}

	for _, part := range t.partOrder {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		root := t.parts[part]
		if root == nil {
			continue
		}
		state.part = part
		w, err := z.Create(part)
		if err != nil {
			return nil, err
		}
		r.w = w
		if err = r.render(root, &scope{fields: t.fields, data: map[string]any{}, parent: &scope{data: m}}); err != nil {
			return nil, err
		}
		written[part] = true
	}

	for _, med := range state.media {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w, err := z.Create(med.path)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write(med.data); err != nil {
			return nil, err
		}
		written[med.path] = true
	}

	ct, err := ensureDocxContentTypes(t.contentTypes, state.needPNG, state.needJPG)
	if err != nil {
		return nil, err
	}
	w, err := z.Create("[Content_Types].xml")
	if err != nil {
		return nil, err
	}
	r.w = w
	if err = r.writeBytes(ct); err != nil {
		return nil, err
	}
	written["[Content_Types].xml"] = true

	if len(t.rootRels) > 0 {
		w, err := z.Create("_rels/.rels")
		if err != nil {
			return nil, err
		}
		r.w = w
		if err = r.writeBytes(t.rootRels); err != nil {
			return nil, err
		}
		written["_rels/.rels"] = true
	}

	for _, part := range t.partOrder {
		added := state.partRels[part]
		if len(added) == 0 {
			continue
		}
		relsPath := relsPathFor(part)
		relsBytes, err := appendDocxRels(t.partRels[part], added)
		if err != nil {
			return nil, err
		}
		w, err := z.Create(relsPath)
		if err != nil {
			return nil, err
		}
		r.w = w
		if err = r.writeBytes(relsBytes); err != nil {
			return nil, err
		}
		written[relsPath] = true
	}

	var scratchPtr *[]byte
	defer func() {
		if scratchPtr != nil {
			copyBufPool.Put(scratchPtr)
		}
	}()
	for _, f := range t.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if written[f.Name] || t.skipFiles[f.Name] {
			continue
		}
		r.left -= int(f.UncompressedSize64)
		if r.left < 0 {
			return nil, fmt.Errorf("output too large")
		}
		if f.FileInfo().IsDir() {
			if _, err = z.Create(f.Name); err != nil {
				return nil, err
			}
			continue
		}
		if scratchPtr == nil {
			scratchPtr = copyBufPool.Get().(*[]byte)
		}
		raw, err := f.OpenRaw()
		if err != nil {
			return nil, err
		}
		header := f.FileHeader
		dest, err := z.CreateRaw(&header)
		if err != nil {
			return nil, err
		}
		if _, err = io.CopyBuffer(dest, raw, *scratchPtr); err != nil {
			return nil, err
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type renderer struct {
	format                  Format
	docx                    *docxRenderState
	strict                  bool
	ctx                     context.Context
	w                       io.Writer
	escBuf                  bytes.Buffer
	left, steps, iterations int
}

func (r *renderer) write(s string) error {
	if s == "" {
		return nil
	}
	r.left -= len(s)
	if r.left < 0 {
		return fmt.Errorf("output too large")
	}
	_, err := io.WriteString(r.w, s)
	return err
}
func (r *renderer) writeBytes(b []byte) error {
	if len(b) == 0 {
		return nil
	}
	r.left -= len(b)
	if r.left < 0 {
		return fmt.Errorf("output too large")
	}
	_, err := r.w.Write(b)
	return err
}
func (r *renderer) render(n *node, s *scope) error {
	if r.steps&255 == 0 {
		if err := r.ctx.Err(); err != nil {
			return err
		}
	}
	r.steps--
	if r.steps < 0 {
		return fmt.Errorf("render limit exceeded")
	}
	if err := r.write(n.raw); err != nil {
		return err
	}
	children := n.children
	if n.value != nil {
		required := r.strict && (n.kind == "out" || n.kind == "image" || n.kind == "qr" || n.kind == "barcode")
		v, err := n.value.evaluate(s, required)
		if err != nil {
			return fmt.Errorf("%s: %w", n.loc, err)
		}
		switch n.kind {
		case "set":
			s.data[n.name] = v
			return nil
		case "for", "page", "rows":
			items, ok := v.([]any)
			if !ok && v != nil {
				return fmt.Errorf("%s: expected array", n.loc)
			}
			r.iterations += len(items)
			if r.iterations > 100000 {
				return fmt.Errorf("too many iterations")
			}
			if len(items) == 0 {
				s = &scope{fields: s.fields, parent: s, data: map[string]any{}}
				for _, x := range n.other {
					if err := r.render(x, s); err != nil {
						return err
					}
				}
			}
			for i, item := range items {
				if i > 0 && n.kind == "page" {
					pb := pageBreakXML
					if r.format == FormatDOCX {
						pb = docxPageBreakXML
					}
					if err := r.write(pb); err != nil {
						return err
					}
				}
				child := &scope{fields: s.fields, parent: s, data: map[string]any{n.name: item, "loop": map[string]any{"index": float64(i), "iteration": float64(i + 1), "first": i == 0, "last": i == len(items)-1}}}
				for _, x := range children {
					if err := r.render(x, child); err != nil {
						return err
					}
				}
			}
			return nil
		case "if":
			s = &scope{fields: s.fields, parent: s, data: map[string]any{}}
			if !truth(v) {
				children = n.other
			}
		case "out", "image", "qr", "barcode":
			str, err := scalar(v)
			if err != nil {
				return fmt.Errorf("%s: %w", n.loc, err)
			}
			if n.kind == "barcode" || n.kind == "qr" {
				if str == "" {
					return nil
				}
				png, w, h, err := codePNG(n.kind, str)
				if err != nil {
					return fmt.Errorf("%s: %w", n.loc, err)
				}
				return r.writeImage(n, png, "", true, w, h)
			}
			if n.kind == "image" {
				return r.image(n, str)
			}
			if r.format == FormatDOCX {
				return r.docxText(str)
			}
			return r.text(str)
		}
	}
	for _, x := range children {
		if err := r.render(x, s); err != nil {
			return err
		}
	}
	return r.write(n.end)
}

func (r *renderer) writeEscaped(s string) error {
	safe := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x20 || c >= 0x7f || c == '<' || c == '>' || c == '&' || c == '\'' || c == '"' {
			safe = false
			break
		}
	}
	if safe {
		return r.write(s)
	}
	r.escBuf.Reset()
	xml.EscapeText(&r.escBuf, []byte(s))
	return r.writeBytes(r.escBuf.Bytes())
}

func (r *renderer) text(s string) error {
	if len(s) > r.left {
		return fmt.Errorf("output too large")
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for len(s) > 0 {
		// Find the next control whitespace (\n, \r, \t) or run of 2+ spaces.
		i := len(s)
		for j := 0; j < len(s); j++ {
			c := s[j]
			if c == '\n' || c == '\r' || c == '\t' || (c == ' ' && j+1 < len(s) && s[j+1] == ' ') {
				i = j
				break
			}
		}
		if i > 0 {
			if err := r.writeEscaped(s[:i]); err != nil {
				return err
			}
			s = s[i:]
			continue
		}
		tag := "line-break"
		attr := ""
		switch s[0] {
		case '\t':
			tag = "tab"
		case ' ':
			count := len(s) - len(strings.TrimLeft(s, " "))
			tag = "s"
			attr = fmt.Sprintf(` text:c="%d"`, count)
			s = s[count-1:]
		}
		if err := r.write(`<text:` + tag + ` xmlns:text="` + textNS + `"` + attr + `/>`); err != nil {
			return err
		}
		s = s[1:]
	}
	return nil
}
func (r *renderer) docxText(s string) error {
	if len(s) == 0 {
		return nil
	}
	if len(s) > r.left {
		return fmt.Errorf("output too large")
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for len(s) > 0 {
		i := len(s)
		for j := 0; j < len(s); j++ {
			c := s[j]
			if c == '\n' || c == '\r' || c == '\t' {
				i = j
				break
			}
		}
		if i > 0 {
			if err := r.write(`<w:t xmlns:w="` + wNS + `" xml:space="preserve">`); err != nil {
				return err
			}
			if err := r.writeEscaped(s[:i]); err != nil {
				return err
			}
			if err := r.write(`</w:t>`); err != nil {
				return err
			}
			s = s[i:]
			continue
		}
		tag := "br"
		if s[0] == '\t' {
			tag = "tab"
		}
		if err := r.write(`<w:` + tag + ` xmlns:w="` + wNS + `"/>`); err != nil {
			return err
		}
		s = s[1:]
	}
	return nil
}

func (r *renderer) image(n *node, s string) error {
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "data:") {
		_, s, _ = strings.Cut(s, ",")
	}
	if len(s) > 12<<20 {
		return fmt.Errorf("image too large")
	}
	b, err := base64.StdEncoding.DecodeString(s)
	isPNG := bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	isJPG := bytes.HasPrefix(b, []byte{255, 216, 255})
	if err != nil || (!isPNG && !isJPG) {
		return fmt.Errorf("%s: expected base64 PNG or JPEG", n.loc)
	}
	var pxW, pxH int
	if n.width == "" || n.height == "" {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return fmt.Errorf("%s: invalid image dimensions", n.loc)
		}
		pxW, pxH = cfg.Width, cfg.Height
	}
	return r.writeImage(n, b, s, isPNG, pxW, pxH)
}
func (r *renderer) writeImage(n *node, raw []byte, b64 string, isPNG bool, pxW, pxH int) error {
	width, height := n.width, n.height
	if width == "" && height == "" {
		width = "4cm"
	}
	if width == "" || height == "" {
		scale := func(size string, num, den int) string {
			unit := size[len(size)-2:]
			v, _ := strconv.ParseFloat(size[:len(size)-2], 64)
			return fmt.Sprintf("%.4f%s", v*float64(num)/float64(den), unit)
		}
		if width == "" {
			width = scale(height, pxW, pxH)
		} else {
			height = scale(width, pxH, pxW)
		}
	}
	if r.format == FormatDOCX {
		r.left -= len(raw)
		if r.left < 0 {
			return fmt.Errorf("output too large")
		}
		rID, mediaName, docPrID := r.docx.addImage(raw, isPNG)
		return r.write(docxDrawingXML(rID, mediaName, docPrID, dimensionToEMU(width), dimensionToEMU(height)))
	}
	if b64 == "" {
		b64 = base64.StdEncoding.EncodeToString(raw)
	}
	if err := r.write(`<draw:frame xmlns:draw="urn:oasis:names:tc:opendocument:xmlns:drawing:1.0" xmlns:svg="urn:oasis:names:tc:opendocument:xmlns:svg-compatible:1.0" xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0" xmlns:text="` + textNS + `" text:anchor-type="as-char" svg:width="` + width + `" svg:height="` + height + `"><draw:image><office:binary-data>`); err != nil {
		return err
	}
	if err := r.write(b64); err != nil {
		return err
	}
	return r.write(`</office:binary-data></draw:image></draw:frame>`)
}
