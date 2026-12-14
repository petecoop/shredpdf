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
