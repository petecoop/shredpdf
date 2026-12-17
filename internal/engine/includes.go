package engine

import (
	"encoding/xml"
	"fmt"
	"strings"
)

// Includes can only reference registered names. Escape all source text before
// parsing it, so fragments cannot insert arbitrary XML or archive references.
func (c *compiler) expand(n *node) error {
	if n.kind == "include" {
		source, ok := c.registry.includes[n.name]
		if !ok {
			return fmt.Errorf("%s: unknown include %q", n.loc, n.name)
		}
		if c.depth >= 12 || c.budget.left < len(source)+1 || c.budget.calls >= 256 {
			return fmt.Errorf("%s: recursive or oversized include %q", n.loc, n.name)
		}
		c.budget.calls++
		c.budget.left -= len(source) + 1
		var b strings.Builder
		if c.format == FormatDOCX {
			b.WriteString(`<root xmlns:w="` + wNS + `">`)
			for line := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(source, "\r\n", "\n"), "\n"), "\n") {
				b.WriteString(`<w:p xmlns:w="` + wNS + `"><w:r><w:t xml:space="preserve">`)
				xml.EscapeText(&b, []byte(line))
				b.WriteString(`</w:t></w:r></w:p>`)
			}
			b.WriteString("</root>")
		} else {
			b.WriteString(`<root xmlns:text="` + textNS + `">`)
			for line := range strings.SplitSeq(strings.TrimSuffix(strings.ReplaceAll(source, "\r\n", "\n"), "\n"), "\n") {
				b.WriteString("<text:p xmlns:text=\"" + textNS + "\">")
				xml.EscapeText(&b, []byte(line))
				b.WriteString("</text:p>")
			}
			b.WriteString("</root>")
		}
		child := compiler{file: "include " + n.name, format: c.format, registry: c.registry, depth: c.depth + 1, budget: c.budget}
		sub, err := child.compile([]byte(b.String()))
		if err != nil {
			return err
		}
		// Drop both the compiler container and the synthetic XML root.
		n.children = sub.children[0].children
		return nil
	}
	for _, branch := range [][]*node{n.children, n.other} {
		for _, x := range branch {
			if err := c.expand(x); err != nil {
				return err
			}
		}
	}
	return nil
}

type includeBudget struct{ left, calls int }
