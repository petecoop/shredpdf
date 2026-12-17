package engine

import "github.com/petecoop/shredpdf/internal/expr"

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

func expressionNode(e *expr.Expr) *Node {
	if e == nil {
		return nil
	}
	n := &Node{Kind: e.Op, Name: e.Name, Value: e.Value}
	for _, a := range e.Args {
		n.Children = append(n.Children, *expressionNode(a))
	}
	return n
}

func outline(nodes []*node, verbose bool) []Node {
	var result []Node
	for _, x := range nodes {
		children := outline(x.children, verbose)
		if x.value == nil && x.field == nil && x.kind != "pagebreak" && x.kind != "include" {
			result = append(result, children...)
			continue
		}
		n := Node{Kind: x.kind, Name: x.name, Expression: expressionNode(x.value), Children: children, Otherwise: outline(x.other, verbose)}
		if verbose {
			n.Location = x.loc
		}
		if x.field != nil {
			n.Name = x.field.path
		}
		result = append(result, n)
	}
	return result
}
func (t *Template) AST() map[string][]Node { return t.ast(true) }
func (t *Template) ast(verbose bool) map[string][]Node {
	out := map[string][]Node{}
	for name, root := range t.parts {
		out[name] = outline(root.children, verbose)
	}
	return out
}
