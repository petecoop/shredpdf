package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg" // registers JPEG for image.DecodeConfig
	_ "image/png"  // registers PNG for image.DecodeConfig
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/petecoop/shredpdf/internal/expr"
)

var copyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, 32<<10)
		return &b
	},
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
	m, err := expr.Normalize(data)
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
	return t.renderODT(ctx, m, strict)
}

func copyRawZipEntry(z *zip.Writer, f *zip.File, r *renderer, scratchPtr **[]byte) error {
	r.left -= int(f.UncompressedSize64)
	if r.left < 0 {
		return fmt.Errorf("output too large")
	}
	if f.FileInfo().IsDir() {
		_, err := z.Create(f.Name)
		return err
	}
	if *scratchPtr == nil {
		*scratchPtr = copyBufPool.Get().(*[]byte)
	}
	raw, err := f.OpenRaw()
	if err != nil {
		return err
	}
	header := f.FileHeader
	dest, err := z.CreateRaw(&header)
	if err != nil {
		return err
	}
	_, err = io.CopyBuffer(dest, raw, **scratchPtr)
	return err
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

// scope binds input data beneath a fresh level for template-level set directives.
func (t *Template) scope(data map[string]any) *expr.Scope {
	return (&expr.Scope{Data: data, Optional: t.optional}).Child(map[string]any{})
}

func (r *renderer) render(n *node, s *expr.Scope) error {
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
		v, err := n.value.Evaluate(s, required)
		if err != nil {
			return fmt.Errorf("%s: %w", n.loc, err)
		}
		switch n.kind {
		case "set":
			s.Data[n.name] = v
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
				s = s.Child(map[string]any{})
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
				child := s.Child(map[string]any{n.name: item, "loop": map[string]any{"index": float64(i), "iteration": float64(i + 1), "first": i == 0, "last": i == len(items)-1}})
				for _, x := range children {
					if err := r.render(x, child); err != nil {
						return err
					}
				}
			}
			return nil
		case "if":
			s = s.Child(map[string]any{})
			if !expr.Truth(v) {
				children = n.other
			}
		case "out", "image", "qr", "barcode":
			str, err := expr.Scalar(v)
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
			return r.odtText(str)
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
		return r.docxImage(raw, isPNG, width, height)
	}
	return r.odtImage(raw, b64, width, height)
}
