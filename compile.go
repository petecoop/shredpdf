package shredpdf

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
)

const (
	textNS  = "urn:oasis:names:tc:opendocument:xmlns:text:1.0"
	tableNS = "urn:oasis:names:tc:opendocument:xmlns:table:1.0"
)

type node struct {
	rowStart, rowEnd                         *node
	field                                    *field
	kind, raw, end, loc, name, width, height string
	value                                    *expr
	children, other                          []*node
}
type compiler struct {
	registry
	format                                 Format
	depth                                  int
	budget                                 *includeBudget
	file                                   string
	paragraphs, tables, rows, cells, count int
	maxDocPrID                             int
}

func (c *compiler) loc() string {
	return fmt.Sprintf("%s paragraph %d (table %d, row %d, cell %d)", c.file, c.paragraphs, c.tables, c.rows, c.cells)
}
func (c *compiler) compile(data []byte) (*node, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	root := &node{kind: "xml"}
	stack := []*node{root}
	roots := 0
	for {
		start := d.InputOffset()
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.file, err)
		}
		raw := string(data[start:d.InputOffset()])
		parent := stack[len(stack)-1]
		c.count++
		if c.count > 500000 || len(stack) > 128 {
			return nil, fmt.Errorf("XML complexity limit exceeded")
		}
		n := &node{kind: "raw", raw: raw}
		switch v := t.(type) {
		case xml.Directive:
			return nil, fmt.Errorf("XML directives disabled")
		case xml.StartElement:
			if len(stack) == 1 {
				roots++
			}
			n.kind = "xml"
			if c.format == FormatDOCX {
				if v.Name.Local == "docPr" || v.Name.Local == "cNvPr" {
					for _, a := range v.Attr {
						if a.Name.Local == "id" {
							if id, err := strconv.Atoi(a.Value); err == nil && id > c.maxDocPrID {
								c.maxDocPrID = id
							}
						}
					}
				}
				if isWordNS(v.Name.Space) {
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
			} else {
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
							return nil, fmt.Errorf("invalid space count")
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
			}
			stack = append(stack, n)
		case xml.EndElement:
			parent.end = raw
			stack = stack[:len(stack)-1]
			continue
		case xml.CharData:
			if len(stack) == 1 && strings.TrimSpace(string(v)) != "" {
				return nil, fmt.Errorf("text outside root")
			}
			if c.format != FormatDOCX || parent.kind == "wtext" {
				n.kind = "text"
				n.name = string(v)
			}
		}
		parent.children = append(parent.children, n)
	}
	if roots != 1 {
		return nil, fmt.Errorf("expected one XML root")
	}
	if err := c.prepare(root, nil); err != nil {
		return nil, err
	}
	if c.budget == nil {
		c.budget = &includeBudget{left: 2 << 20}
	}
	if err := c.expand(root); err != nil {
		return nil, err
	}
	if c.depth > 0 {
		return root, nil
	}
	var styles *node
	needBreak := false
	var visit func(*node)
	visit = func(n *node) {
		if n.kind == "automatic-styles" {
			styles = n
		}
		if n.kind == "page" {
			needBreak = true
		}
		if n.kind == "pagebreak" {
			needBreak = true
			if c.format == FormatDOCX {
				n.raw = docxPageBreakXML
			} else {
				n.raw = pageBreakXML
			}
		}
		for _, x := range n.children {
			visit(x)
		}
		for _, x := range n.other {
			visit(x)
		}
	}
	visit(root)
	if needBreak && c.format != FormatDOCX {
		if styles == nil || styles.end == "" {
			return nil, fmt.Errorf("pagebreak requires automatic styles")
		}
		styles.children = append(styles.children, &node{raw: `<style:style xmlns:style="urn:oasis:names:tc:opendocument:xmlns:style:1.0" xmlns:fo="urn:oasis:names:tc:opendocument:xmlns:xsl-fo-compatible:1.0" style:name="ShredPDFPageBreak" style:family="paragraph"><style:paragraph-properties fo:break-before="page"/></style:style>`})
	}
	return root, nil
}

type run struct {
	n          *node
	start, end int
}

func collect(n *node, b *strings.Builder, runs *[]run) error {
	for _, x := range n.children {
		start := b.Len()
		switch x.kind {
		case "paragraph", "row", "pPr", "rPr", "proofErr":
			continue
		case "text":
			b.WriteString(x.name)
		case "space":
			count, _ := strconv.Atoi(x.name)
			b.WriteString(strings.Repeat(" ", count))
		default:
			if err := collect(x, b, runs); err != nil {
				return err
			}
			continue
		}
		if b.Len() > 2<<20 {
			return fmt.Errorf("paragraph too long")
		}
		*runs = append(*runs, run{x, start, b.Len()})
	}
	return nil
}

const pageBreakXML = `<text:p xmlns:text="` + textNS + `" text:style-name="ShredPDFPageBreak"/>`

var markers = regexp.MustCompile(`\{[{%#]`)
var loopRE = regexp.MustCompile(`^([a-zA-Z_]\w*)\s+in\s+(.+)$`)
var dimension = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?(?:cm|mm|in|pt)$`)

// Normalize Writer's typographic delimiters only outside literal text.
// Keep byte offsets in the original paragraph for patching styled runs.
func tagText(s, delim string) (string, int) {
	var b strings.Builder
	var quote rune
	escaped := false
	for i, r := range s {
		if quote != 0 {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == quote || (quote == '\'' && r == '’') || (quote == '"' && r == '”') {
				r = quote
				quote = 0
			}
		} else {
			if strings.HasPrefix(s[i:], delim) {
				return strings.TrimSpace(b.String()), i
			}
			switch r {
			case '‘', '’':
				r = '\''
			case '“', '”':
				r = '"'
			case '\u00a0':
				r = ' '
			}
			if r == '\'' || r == '"' {
				quote = r
			}
		}
		b.WriteRune(r)
	}
	return "", -1
}
func (c *compiler) token(s string) (*node, int, error) {
	if s[:2] == "{#" {
		end := strings.Index(s[2:], "#}")
		if end < 0 {
			return nil, 0, fmt.Errorf("unclosed comment")
		}
		return &node{kind: "comment"}, end + 4, nil
	}
	kind, delim := "out", "}}"
	if s[:2] == "{%" {
		kind, delim = "", "%}"
	}
	arg, i := tagText(s[2:], delim)
	if i < 0 {
		return nil, 0, fmt.Errorf("unclosed %s", s[:2])
	}
	end := i + 4

	if kind == "" {
		fields := strings.Fields(arg)
		if len(fields) == 0 {
			return nil, 0, fmt.Errorf("empty directive")
		}
		kind = fields[0]
		arg = strings.TrimSpace(arg[len(kind):])
	}
	n := &node{kind: kind}
	switch kind {
	case "include":
		e, err := parse(arg)
		if err != nil || e.op != "literal" {
			return nil, 0, fmt.Errorf("include requires a quoted name")
		}
		name, ok := e.value.(string)
		if !ok || name == "" {
			return nil, 0, fmt.Errorf("include requires a quoted name")
		}
		n.name = name
		return n, end, nil
	case "set":
		name, val, ok := strings.Cut(arg, "=")
		n.name = strings.TrimSpace(name)
		if !ok || !binding(n.name) {
			return nil, 0, fmt.Errorf("expected set name = expression with a non-reserved name")
		}
		arg = val
	case "field":
		var err error
		n.field, err = parseField(arg)
		return n, end, err
	case "pagebreak":
		if arg != "" {
			return nil, 0, fmt.Errorf("pagebreak takes no options")
		}
		return n, end, nil
	case "else", "empty", "endif", "endfor", "endrows", "endpage":
		if arg != "" {
			return nil, 0, fmt.Errorf("unexpected arguments for %s", kind)
		}
		return n, end, nil
	case "for", "row", "rows", "page":
		a := loopRE.FindStringSubmatch(arg)
		if a == nil || !binding(a[1]) {
			return nil, 0, fmt.Errorf("expected a non-reserved name in collection")
		}
		n.name = a[1]
		arg = a[2]
		if kind == "row" {
			n.kind = "repeat"
		}
	case "image", "qr", "barcode":
		// Read dimensions backwards so quoted keys and filter arguments can contain spaces.
		for {
			split := strings.LastIndexAny(arg, " \t\n")
			if split < 0 {
				break
			}
			opt := arg[split+1:]
			if !strings.HasPrefix(opt, "width=") && !strings.HasPrefix(opt, "height=") {
				break
			}
			arg = strings.TrimSpace(arg[:split])
			key, v, ok := strings.Cut(opt, "=")
			if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
				v = v[1 : len(v)-1]
			}
			if !ok || !dimension.MatchString(v) {
				return nil, 0, fmt.Errorf("invalid image dimension %q", opt)
			}
			switch {
			case key == "width" && n.width == "":
				n.width = v
			case key == "height" && n.height == "":
				n.height = v
			default:
				return nil, 0, fmt.Errorf("duplicate or unknown image option %q", key)
			}
		}
	case "if", "elseif", "out", "rowif", "paragraphif":
	default:
		return nil, 0, fmt.Errorf("unknown directive %q", kind)
	}
	e, err := c.parse(arg)
	n.value = e
	return n, end, err
}
func literal(s string) *node {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return &node{kind: "raw", raw: b.String()}
}
func (c *compiler) paragraph(p, row *node) (bool, error) {
	var b strings.Builder
	var runs []run
	if err := collect(p, &b, &runs); err != nil {
		return false, err
	}
	s := b.String()
	cursor, idx := 0, 0
	touched := false
	// Patch only affected runs. Delimiters, identifiers and operators may each span several nodes.
	for cursor < len(s) {
		m := markers.FindStringIndex(s[cursor:])
		if m == nil {
			break
		}
		touched = true
		start := cursor + m[0]
		t, size, err := c.token(s[start:])
		if err != nil {
			return false, fmt.Errorf("%s: %w", p.loc, err)
		}
		t.loc = p.loc
		end := start + size
		switch t.kind {
		case "rows", "endrows":
			if row == nil {
				return false, fmt.Errorf("%s: %s outside a row", p.loc, t.kind)
			}
			target := &row.rowStart
			if t.kind == "endrows" {
				target = &row.rowEnd
			}
			if *target != nil {
				return false, fmt.Errorf("%s: duplicate %s", p.loc, t.kind)
			}
			*target = t
			t = nil
		case "repeat", "rowif", "paragraphif":
			target := row
			if t.kind == "paragraphif" {
				target = p
			}
			if target == nil {
				return false, fmt.Errorf("%s: row directive outside table", p.loc)
			}
			if target.value != nil {
				return false, fmt.Errorf("%s: duplicate structural directive", p.loc)
			}
			target.value = t.value
			target.name = t.name
			target.loc = p.loc
			t = nil
		case "field", "pagebreak", "include", "page", "endpage":
			if strings.TrimSpace(s[:start]) != "" || strings.TrimSpace(s[end:]) != "" {
				return false, fmt.Errorf("%s: %s needs its own paragraph", p.loc, t.kind)
			}
			*p = *t
			return true, nil
		case "if", "elseif", "for", "empty", "else", "endif", "endfor", "set", "comment":
			if strings.TrimSpace(s[:start]) == "" && strings.TrimSpace(s[end:]) == "" {
				*p = *t
				return true, nil
			}
		}
		for idx < len(runs) && runs[idx].end <= start {
			idx++
		}
		for idx < len(runs) && runs[idx].start < end {
			r := &runs[idx]
			x := r.n
			if x.kind != "patch" {
				x.kind = "patch"
				x.raw = ""
				x.end = ""
				x.children = nil
			}
			if r.start < start {
				x.children = append(x.children, literal(s[r.start:start]))
			}
			if t != nil {
				x.children = append(x.children, t)
				t = nil
			}
			if r.end > end {
				r.start = end
				break
			}
			r.start = r.end
			idx++
		}
		cursor = end
	}
	for _, r := range runs {
		if r.n.kind == "patch" && r.start < r.end {
			r.n.children = append(r.n.children, literal(s[r.start:r.end]))
		}
	}
	return touched, nil
}
func (c *compiler) prepare(n, row *node) error {
	if n.kind == "row" {
		row = n
	}
	var children []*node
	for _, x := range n.children {
		var before, after []*node
		if x.kind == "paragraph" {
			touched, err := c.paragraph(x, row)
			if err != nil {
				return err
			}
			if x.kind == "paragraph" {
				if c.format == FormatDOCX {
					if touched {
						before, after = edgesDocx(x)
					}
				} else {
					before, after = edges(x)
				}
			}
		}
		if err := c.prepare(x, row); err != nil {
			return err
		}
		if x.rowStart != nil {
			children = append(children, x.rowStart)
		}
		children = append(children, before...)
		children = append(children, x)
		children = append(children, after...)
		if x.rowEnd != nil {
			children = append(children, x.rowEnd)
		}
	}
	n.children = children
	var err error
	n.children, err = group(n.children)
	if err != nil {
		return err
	}
	if (n.kind == "row" || n.kind == "paragraph") && n.value != nil {
		body := *n
		body.value = nil
		n.kind = "if"
		if n.name != "" {
			n.kind = "for"
		}
		n.raw = ""
		n.end = ""
		n.children = []*node{&body}
	}
	return nil
}
func group(nodes []*node) ([]*node, error) {
	type frame struct {
		parent    *[]*node
		block     *node
		alternate bool
		branches  int
	}
	var out []*node
	dst := &out
	var stack []frame
	for _, n := range nodes {
		switch n.kind {
		case "if", "for", "page", "rows":
			*dst = append(*dst, n)
			if n.children != nil {
				continue
			}
			if len(stack) >= 64 {
				return nil, fmt.Errorf("%s: nesting too deep", n.loc)
			}
			stack = append(stack, frame{parent: dst, block: n})
			dst = &n.children
		case "else", "elseif", "empty", "endif", "endfor", "endpage", "endrows":
			if len(stack) == 0 {
				return nil, fmt.Errorf("%s: unexpected %s", n.loc, n.kind)
			}
			f := &stack[len(stack)-1]
			if n.kind == "elseif" && f.block.kind == "if" && !f.alternate {
				f.branches++
				if f.branches > 64 {
					return nil, fmt.Errorf("%s: too many branches", n.loc)
				}
				n.kind = "if"
				f.block.other = []*node{n}
				f.block = n
				dst = &n.children
				continue
			}
			if !f.alternate && ((n.kind == "else" && f.block.kind == "if") || (n.kind == "empty" && (f.block.kind == "for" || f.block.kind == "page"))) {
				f.alternate = true
				dst = &f.block.other
				continue
			}
			if n.kind != "end"+f.block.kind {
				return nil, fmt.Errorf("%s: unexpected %s", n.loc, n.kind)
			}
			dst = f.parent
			stack = stack[:len(stack)-1]
		default:
			*dst = append(*dst, n)
		}
	}
	if len(stack) > 0 {
		n := stack[len(stack)-1].block
		return nil, fmt.Errorf("%s: unclosed %s", n.loc, n.kind)
	}
	return out, nil
}
