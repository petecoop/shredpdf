package shredpdf

// Writer can give each delimiter, directive and value a different text style.
// Lift control markers out of style wrappers before pairing them. Reopen a
// span on each side so a skipped branch can never leave an unmatched XML tag.
func control(n *node) bool {
	switch n.kind {
	case "if", "elseif", "for", "page", "endpage", "empty", "else", "endif", "endfor":
		return n.children == nil
	}
	return false
}

func inline(nodes []*node) []*node {
	var out []*node
	for _, x := range nodes {
		switch x.kind {
		case "patch":
			out = append(out, x.children...)
		case "span":
			children := inline(x.children)
			start := 0
			emit := func(end int) {
				if start == end {
					return
				}
				part := *x
				part.children = children[start:end]
				out = append(out, &part)
			}
			for j, c := range children {
				if control(c) {
					emit(j)
					out = append(out, c)
					start = j + 1
				}
			}
			if start == 0 && len(children) == 0 {
				// Keep genuine empty spans; remove ones whose text was consumed by a marker.
				if len(x.children) == 0 {
					out = append(out, x)
				}
			} else {
				emit(len(children))
			}
		default:
			out = append(out, x)
		}
	}
	return out
}

// A block can start just before a heading and finish just after a value
// several paragraphs later. Move only unmatched edge markers to the parent.
func edges(p *node) (before, after []*node) {
	p.children = inline(p.children)
	balance := 0
	for _, x := range p.children {
		if !control(x) {
			continue
		}
		switch x.kind {
		case "if", "for":
			balance++
		case "endif", "endfor":
			balance--
		}
	}
	for len(p.children) > 0 && balance != 0 {
		j := len(p.children) - 1
		first, last := p.children[0], p.children[j]
		if balance > 0 && control(first) && (first.kind == "if" || first.kind == "for") {
			before = append(before, first)
			p.children = p.children[1:]
			balance--
		} else if balance < 0 && control(last) && (last.kind == "endif" || last.kind == "endfor") {
			after = append([]*node{last}, after...)
			p.children = p.children[:j]
			balance++
		} else {
			break
		}
	}
	return before, after
}

// Word splits template markers across <w:r><w:t> runs and injects spellcheck
// <w:proofErr> elements. Unwrap patched <w:t> elements so values, line breaks,
// tabs, and drawings sit directly inside <w:r>, and split <w:r> around inline
// control markers while keeping <w:rPr> as the first child of each piece.
func inlineDocx(nodes []*node) []*node {
	var out []*node
	for _, x := range nodes {
		switch x.kind {
		case "proofErr":
			continue
		case "patch":
			out = append(out, x.children...)
		case "wtext":
			patched := false
			for _, c := range x.children {
				if c.kind == "patch" {
					patched = true
					break
				}
			}
			if !patched {
				out = append(out, x)
				continue
			}
			for _, c := range x.children {
				if c.kind != "patch" {
					out = append(out, c)
					continue
				}
				for _, g := range c.children {
					if g.kind == "raw" {
						if g.raw != "" {
							out = append(out, &node{kind: "raw", raw: `<w:t xmlns:w="` + wNS + `" xml:space="preserve">` + g.raw + `</w:t>`})
						}
					} else {
						out = append(out, g)
					}
				}
			}
		case "run":
			touched := false
			var rPr *node
			var rawContent []*node
			for _, c := range x.children {
				if c.kind == "rPr" {
					rPr = c
					continue
				}
				if c.kind == "patch" {
					touched = true
				} else if c.kind == "wtext" {
					for _, gc := range c.children {
						if gc.kind == "patch" {
							touched = true
							break
						}
					}
				}
				rawContent = append(rawContent, c)
			}
			if !touched {
				out = append(out, x)
				continue
			}
			children := inlineDocx(rawContent)
			start := 0
			emit := func(end int) {
				if start == end {
					return
				}
				part := *x
				if rPr != nil {
					part.children = make([]*node, 0, 1+end-start)
					part.children = append(part.children, rPr)
					part.children = append(part.children, children[start:end]...)
				} else {
					part.children = children[start:end]
				}
				out = append(out, &part)
			}
			for j, c := range children {
				if control(c) {
					emit(j)
					out = append(out, c)
					start = j + 1
				}
			}
			emit(len(children))
		case "paragraph", "row", "pPr", "rPr":
			out = append(out, x)
		default:
			if len(x.children) == 0 {
				out = append(out, x)
				continue
			}
			children := inlineDocx(x.children)
			hasControl := false
			for _, c := range children {
				if control(c) {
					hasControl = true
					break
				}
			}
			if !hasControl {
				x.children = children
				out = append(out, x)
				continue
			}
			start := 0
			emit := func(end int) {
				if start == end {
					return
				}
				part := *x
				part.children = children[start:end]
				out = append(out, &part)
			}
			for j, c := range children {
				if control(c) {
					emit(j)
					out = append(out, c)
					start = j + 1
				}
			}
			emit(len(children))
		}
	}
	return out
}

func edgesDocx(p *node) (before, after []*node) {
	p.children = inlineDocx(p.children)
	balance := 0
	for _, x := range p.children {
		if !control(x) {
			continue
		}
		switch x.kind {
		case "if", "for":
			balance++
		case "endif", "endfor":
			balance--
		}
	}
	firstIdx := 0
	for firstIdx < len(p.children) && p.children[firstIdx].kind == "pPr" {
		firstIdx++
	}
	for firstIdx < len(p.children) && balance != 0 {
		j := len(p.children) - 1
		first, last := p.children[firstIdx], p.children[j]
		if balance > 0 && control(first) && (first.kind == "if" || first.kind == "for") {
			before = append(before, first)
			p.children = append(p.children[:firstIdx], p.children[firstIdx+1:]...)
			balance--
		} else if balance < 0 && control(last) && (last.kind == "endif" || last.kind == "endfor") {
			after = append([]*node{last}, after...)
			p.children = p.children[:j]
			balance++
		} else {
			break
		}
	}
	return before, after
}
