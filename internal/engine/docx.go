package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	wNS          = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	wStrictNS    = "http://purl.oclc.org/ooxml/wordprocessingml/main"
	wpNS         = "http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"
	aNS          = "http://schemas.openxmlformats.org/drawingml/2006/main"
	picNS        = "http://schemas.openxmlformats.org/drawingml/2006/picture"
	rNS          = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	pkgRelNS     = "http://schemas.openxmlformats.org/package/2006/relationships"
	imageRelType = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/image"

	docxPageBreakXML = `<w:p xmlns:w="` + wNS + `"><w:r><w:br w:type="page"/></w:r></w:p>`
)

func isWordNS(space string) bool {
	return space == wNS || space == wStrictNS
}

func (t *Template) loadDOCX(seen map[string]bool, entries map[string][]byte, compile bool, reg registry) error {
	if err := validateDocxXML(entries["[Content_Types].xml"], "Types"); err != nil {
		return fmt.Errorf("content types: %w", err)
	}
	t.format = FormatDOCX
	if !compile {
		return nil
	}
	t.contentTypes = entries["[Content_Types].xml"]
	t.cost += len(t.contentTypes)
	if b := entries["_rels/.rels"]; len(b) > 0 {
		cleaned, removed, err := withoutDocxThumbnail(b)
		if err != nil {
			return fmt.Errorf("relationships: %w", err)
		}
		t.rootRels = cleaned
		t.cost += len(t.rootRels)
		for _, p := range removed {
			t.skipFiles[p] = true
		}
	}
	partOrder, err := parseDocxParts(entries["word/_rels/document.xml.rels"], seen)
	if err != nil {
		return fmt.Errorf("document relationships: %w", err)
	}
	for _, part := range partOrder {
		b, ok := entries[part]
		if !ok {
			continue
		}
		c := &compiler{file: part, format: FormatDOCX, registry: reg}
		root, err := c.compile(b)
		if err != nil {
			return err
		}
		if c.maxDocPrID > t.maxDocPrID {
			t.maxDocPrID = c.maxDocPrID
		}
		if err := t.indexPart(part, root); err != nil {
			return err
		}
		if rb := entries[relsPathFor(part)]; len(rb) > 0 {
			maxID, err := scanMaxRId(rb)
			if err != nil {
				return fmt.Errorf("%s: %w", relsPathFor(part), err)
			}
			t.partRels[part] = rb
			t.partMaxRId[part] = maxID
			t.cost += len(rb)
		}
	}
	return nil
}

func (c *compiler) classifyDOCX(v xml.StartElement, n *node) {
	if v.Name.Local == "docPr" || v.Name.Local == "cNvPr" {
		for _, a := range v.Attr {
			if a.Name.Local == "id" {
				if id, err := strconv.Atoi(a.Value); err == nil && id > c.maxDocPrID {
					c.maxDocPrID = id
				}
			}
		}
	}
	if !isWordNS(v.Name.Space) {
		return
	}
	switch v.Name.Local {
	case "p":
		c.paragraphs++
		n.kind = "paragraph"
		n.loc = c.loc()
	case "pPr":
		n.kind = "pPr"
	case "r":
		n.kind = "run"
	case "rPr":
		n.kind = "rPr"
	case "t":
		n.kind = "wtext"
	case "proofErr":
		n.kind = "proofErr"
	case "tab", "cr":
		n.kind = "space"
		n.name = "1"
	case "br":
		brType := ""
		for _, a := range v.Attr {
			if a.Name.Local == "type" {
				brType = a.Value
			}
		}
		if brType == "" || brType == "textWrapping" {
			n.kind = "space"
			n.name = "1"
		}
	case "tbl":
		c.tables++
		c.rows = 0
	case "tr":
		c.rows++
		c.cells = 0
		n.kind = "row"
	case "tc":
		c.cells++
	}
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

func (r *renderer) docxImage(raw []byte, isPNG bool, width, height string) error {
	r.left -= len(raw)
	if r.left < 0 {
		return fmt.Errorf("output too large")
	}
	rID, mediaName, docPrID := r.docx.addImage(raw, isPNG)
	return r.write(docxDrawingXML(rID, mediaName, docPrID, dimensionToEMU(width), dimensionToEMU(height)))
}

// validateDocxXML verifies well-formed XML with the expected root element and no XML directives.
func validateDocxXML(data []byte, wantRoot string) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	roots := 0
	depth := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if depth == 0 {
				roots++
				if wantRoot != "" && v.Name.Local != wantRoot {
					return fmt.Errorf("expected root element %s", wantRoot)
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
	if roots != 1 {
		return fmt.Errorf("expected one XML root")
	}
	return nil
}

func relsPathFor(part string) string {
	dir, base := path.Split(part)
	return dir + "_rels/" + base + ".rels"
}

func resolveRelTarget(baseDir, target string) (string, bool) {
	if target == "" || strings.Contains(target, "\\") {
		return "", false
	}
	var resolved string
	if strings.HasPrefix(target, "/") {
		resolved = path.Clean(strings.TrimPrefix(target, "/"))
	} else {
		resolved = path.Clean(path.Join(baseDir, target))
	}
	if !fs.ValidPath(resolved) || resolved == "." {
		return "", false
	}
	return resolved, true
}

func isDocxTemplateRelType(relType string) bool {
	for _, suffix := range []string{"/relationships/header", "/relationships/footer", "/relationships/footnotes", "/relationships/endnotes"} {
		if strings.HasSuffix(relType, suffix) {
			return true
		}
	}
	return false
}

// parseDocxParts returns word/document.xml followed by linked headers, footers,
// footnotes, and endnotes present in the archive.
func parseDocxParts(rels []byte, seen map[string]bool) ([]string, error) {
	parts := []string{"word/document.xml"}
	if len(rels) == 0 {
		return parts, nil
	}
	d := xml.NewDecoder(bytes.NewReader(rels))
	added := map[string]bool{"word/document.xml": true}
	var extras []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if v.Name.Local != "Relationship" {
				continue
			}
			var relType, target, mode string
			for _, a := range v.Attr {
				switch a.Name.Local {
				case "Type":
					relType = a.Value
				case "Target":
					target = a.Value
				case "TargetMode":
					mode = a.Value
				}
			}
			if strings.EqualFold(mode, "External") || !isDocxTemplateRelType(relType) {
				continue
			}
			resolved, ok := resolveRelTarget("word", target)
			if !ok || !seen[resolved] || added[resolved] {
				continue
			}
			added[resolved] = true
			extras = append(extras, resolved)
		}
	}
	slices.Sort(extras)
	return append(parts, extras...), nil
}

// withoutDocxThumbnail removes thumbnail relationships from _rels/.rels and
// returns any stripped thumbnail archive paths.
func withoutDocxThumbnail(data []byte) ([]byte, []string, error) {
	if len(data) == 0 {
		return nil, nil, nil
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	var removed []string
	last := int64(0)
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return nil, nil, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if v.Name.Local != "Relationship" {
				continue
			}
			var relType, target, mode string
			for _, a := range v.Attr {
				switch a.Name.Local {
				case "Type":
					relType = a.Value
				case "Target":
					target = a.Value
				case "TargetMode":
					mode = a.Value
				}
			}
			if !strings.EqualFold(mode, "External") && strings.HasSuffix(relType, "/relationships/metadata/thumbnail") {
				if err := d.Skip(); err != nil {
					return nil, nil, err
				}
				out.Write(data[last:start])
				last = d.InputOffset()
				if resolved, ok := resolveRelTarget("", target); ok {
					removed = append(removed, resolved)
				}
			}
		}
	}
	out.Write(data[last:])
	return out.Bytes(), removed, nil
}

func scanMaxRId(rels []byte) (int, error) {
	if len(rels) == 0 {
		return 0, nil
	}
	d := xml.NewDecoder(bytes.NewReader(rels))
	maxID := 0
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return 0, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if v.Name.Local != "Relationship" {
				continue
			}
			for _, a := range v.Attr {
				if a.Name.Local == "Id" && strings.HasPrefix(a.Value, "rId") {
					if n, err := strconv.Atoi(a.Value[3:]); err == nil && n > maxID {
						maxID = n
					}
				}
			}
		}
	}
	return maxID, nil
}

type docxMedia struct {
	path string
	data []byte
}

type docxRel struct {
	id     string
	target string
}

type docxRenderState struct {
	part       string
	nextDocPr  int
	nextMedia  int
	mediaNames map[string]bool
	media      []docxMedia
	partMaxRId map[string]int
	partRels   map[string][]docxRel
	needPNG    bool
	needJPG    bool
}

func (s *docxRenderState) addImage(img []byte, isPNG bool) (rID, mediaName string, docPrID int) {
	ext := "jpg"
	if isPNG {
		ext = "png"
		s.needPNG = true
	} else {
		s.needJPG = true
	}
	var fullPath string
	for {
		s.nextMedia++
		mediaName = fmt.Sprintf("shredpdf_%d.%s", s.nextMedia, ext)
		fullPath = "word/media/" + mediaName
		if !s.mediaNames[fullPath] {
			break
		}
	}
	s.mediaNames[fullPath] = true
	s.media = append(s.media, docxMedia{path: fullPath, data: img})

	if s.partMaxRId == nil {
		s.partMaxRId = map[string]int{}
	}
	s.partMaxRId[s.part]++
	rID = fmt.Sprintf("rId%d", s.partMaxRId[s.part])

	target := "media/" + mediaName
	if path.Dir(s.part) != "word" {
		target = "/word/media/" + mediaName
	}
	if s.partRels == nil {
		s.partRels = map[string][]docxRel{}
	}
	s.partRels[s.part] = append(s.partRels[s.part], docxRel{id: rID, target: target})

	s.nextDocPr++
	docPrID = s.nextDocPr
	return rID, mediaName, docPrID
}

func dimensionToEMU(size string) int64 {
	unit := size[len(size)-2:]
	v, _ := strconv.ParseFloat(size[:len(size)-2], 64)
	var mult float64
	switch unit {
	case "cm":
		mult = 360000
	case "mm":
		mult = 36000
	case "in":
		mult = 914400
	case "pt":
		mult = 12700
	default:
		mult = 360000
	}
	emu := int64(math.Round(v * mult))
	if emu < 1 {
		emu = 1
	}
	return emu
}

func docxDrawingXML(rID, name string, docPrID int, cx, cy int64) string {
	return fmt.Sprintf(
		`<w:drawing xmlns:w="%s" xmlns:wp="%s" xmlns:a="%s" xmlns:pic="%s" xmlns:r="%s">`+
			`<wp:inline distT="0" distB="0" distL="0" distR="0">`+
			`<wp:extent cx="%d" cy="%d"/>`+
			`<wp:effectExtent l="0" t="0" r="0" b="0"/>`+
			`<wp:docPr id="%d" name="Picture %d"/>`+
			`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
			`<a:graphic><a:graphicData uri="%s">`+
			`<pic:pic>`+
			`<pic:nvPicPr><pic:cNvPr id="%d" name="%s"/><pic:cNvPicPr/></pic:nvPicPr>`+
			`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
			`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
			`</pic:pic>`+
			`</a:graphicData></a:graphic>`+
			`</wp:inline></w:drawing>`,
		wNS, wpNS, aNS, picNS, rNS,
		cx, cy,
		docPrID, docPrID,
		picNS,
		docPrID, name,
		rID,
		cx, cy,
	)
}

func appendDocxRels(existing []byte, added []docxRel) ([]byte, error) {
	if len(added) == 0 {
		return existing, nil
	}
	var snippet strings.Builder
	for _, rel := range added {
		fmt.Fprintf(&snippet, `<Relationship Id="%s" Type="%s" Target="%s"/>`, rel.id, imageRelType, rel.target)
	}
	if len(existing) == 0 {
		return []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="` + pkgRelNS + `">` + snippet.String() + `</Relationships>`), nil
	}
	return insertBeforeRootEnd(existing, snippet.String(), "Relationships")
}

func ensureDocxContentTypes(existing []byte, needPNG, needJPG bool) ([]byte, error) {
	if !needPNG && !needJPG {
		return existing, nil
	}
	d := xml.NewDecoder(bytes.NewReader(existing))
	hasPNG, hasJPG := false, false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if v.Name.Local != "Default" {
				continue
			}
			for _, a := range v.Attr {
				if a.Name.Local == "Extension" {
					switch strings.ToLower(a.Value) {
					case "png":
						hasPNG = true
					case "jpg":
						hasJPG = true
					}
				}
			}
		}
	}
	var snippet strings.Builder
	if needPNG && !hasPNG {
		snippet.WriteString(`<Default Extension="png" ContentType="image/png"/>`)
	}
	if needJPG && !hasJPG {
		snippet.WriteString(`<Default Extension="jpg" ContentType="image/jpeg"/>`)
	}
	if snippet.Len() == 0 {
		return existing, nil
	}
	return insertBeforeRootEnd(existing, snippet.String(), "Types")
}

// insertBeforeRootEnd injects XML fragments just before the root closing tag,
// expanding a self-closing root element if needed.
func insertBeforeRootEnd(data []byte, snippet, rootLocal string) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	var rootStartEnd, rootEndStart int64 = -1, -1
	var rootTag string
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if depth == 0 && v.Name.Local == rootLocal {
				rootStartEnd = d.InputOffset()
				rootTag = string(data[start:rootStartEnd])
			}
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 && v.Name.Local == rootLocal {
				rootEndStart = start
			}
		}
	}
	if rootEndStart < 0 {
		return nil, fmt.Errorf("missing root element %s", rootLocal)
	}
	var out bytes.Buffer
	if rootEndStart == rootStartEnd && strings.HasSuffix(rootTag, "/>") {
		name := rootLocal
		if i := strings.IndexAny(rootTag[1:], " \t\r\n/>"); i > 0 {
			name = rootTag[1 : 1+i]
		}
		out.Write(data[:rootStartEnd-2])
		out.WriteByte('>')
		out.WriteString(snippet)
		out.WriteString("</" + name + ">")
		out.Write(data[rootStartEnd:])
		return out.Bytes(), nil
	}
	out.Write(data[:rootEndStart])
	out.WriteString(snippet)
	out.Write(data[rootEndStart:])
	return out.Bytes(), nil
}
