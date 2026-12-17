package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
	"strings"
)

const (
	textNS       = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
	tableNS      = "urn:oasis:names:tc:opendocument:xmlns:table:1.0"
	pageBreakXML = `<text:p xmlns:text="` + textNS + `" text:style-name="ShredPDFPageBreak"/>`
)

func (t *Template) loadODT(seen map[string]bool, entries map[string][]byte, compile bool, reg registry) error {
	if string(entries["mimetype"]) != MimeTypeODT {
		return fmt.Errorf("expected ODT mimetype")
	}
	if !seen["content.xml"] {
		return fmt.Errorf("missing content.xml or mimetype")
	}
	t.format = FormatODT
	if !compile {
		return nil
	}
	if b := entries["META-INF/manifest.xml"]; len(b) > 0 {
		var err error
		t.manifest, err = withoutPreviews(b)
		if err != nil {
			return fmt.Errorf("manifest: %w", err)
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
			return err
		}
		if err := t.indexPart(name, root); err != nil {
			return err
		}
	}
	return nil
}

func (c *compiler) classifyODT(v xml.StartElement, n *node) error {
	switch v.Name.Space {
	case "urn:oasis:names:tc:opendocument:xmlns:office:1.0":
		if v.Name.Local == "automatic-styles" {
			n.kind = "automatic-styles"
		}
	case textNS:
		switch v.Name.Local {
		case "span":
			n.kind = "span"
		case "p", "h":
			c.paragraphs++
			n.kind = "paragraph"
			n.loc = c.loc()
		case "s":
			count := 1
			for _, a := range v.Attr {
				if a.Name.Local == "c" {
					count, _ = strconv.Atoi(a.Value)
				}
			}
			if count < 1 || count > 4096 {
				return fmt.Errorf("invalid space count")
			}
			n.kind = "space"
			n.name = strconv.Itoa(count)
		case "tab", "line-break":
			n.kind = "space"
			n.name = "1"
		}
	case tableNS:
		switch v.Name.Local {
		case "table":
			c.tables++
			c.rows = 0
		case "table-row":
			c.rows++
			c.cells = 0
			n.kind = "row"
		case "table-cell":
			c.cells++
		}
	}
	return nil
}

func (t *Template) renderODT(ctx context.Context, m map[string]any, strict bool) (Document, error) {
	var buf bytes.Buffer
	if t.inputSize > 0 {
		buf.Grow(t.inputSize)
	}
	z := zip.NewWriter(&buf)
	w, err := z.CreateRaw(&zip.FileHeader{
		Name:               "mimetype",
		Method:             zip.Store,
		CRC32:              crc32.ChecksumIEEE([]byte(MimeTypeODT)),
		CompressedSize64:   uint64(len(MimeTypeODT)),
		UncompressedSize64: uint64(len(MimeTypeODT)),
	})
	if err != nil {
		return nil, err
	}
	if _, err = io.WriteString(w, MimeTypeODT); err != nil {
		return nil, err
	}
	r := renderer{format: FormatODT, strict: strict, ctx: ctx, left: maxExpanded, steps: 2000000}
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
		if strings.HasPrefix(f.Name, "Thumbnails/") || f.Name == "mimetype" {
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
		if root := t.parts[f.Name]; root != nil {
			w, err := z.Create(f.Name)
			if err != nil {
				return nil, err
			}
			r.w = w
			if err = r.render(root, &scope{fields: t.fields, data: map[string]any{}, parent: &scope{data: m}}); err != nil {
				return nil, err
			}
			continue
		}
		if err = copyRawZipEntry(z, f, &r, &scratchPtr); err != nil {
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

func (r *renderer) odtText(s string) error {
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

func (r *renderer) odtImage(raw []byte, b64, width, height string) error {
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

// withoutPreviews strips Thumbnails/ entries from META-INF/manifest.xml while
// preserving original namespace prefixes, extensions and encryption metadata.
func withoutPreviews(data []byte) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	last := int64(0)
	for {
		start := d.InputOffset()
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		tag, ok := token.(xml.StartElement)
		if !ok || tag.Name.Local != "file-entry" {
			continue
		}
		for _, a := range tag.Attr {
			if a.Name.Local == "full-path" && strings.HasPrefix(a.Value, "Thumbnails/") {
				if err := d.Skip(); err != nil {
					return nil, err
				}
				out.Write(data[last:start])
				last = d.InputOffset()
				break
			}
		}
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}
