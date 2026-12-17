package engine

import "github.com/petecoop/shredpdf/internal/expr"

// Sample returns fresh example input for editing. Inference cannot guarantee
// that the result satisfies runtime expressions or custom filters.
func (i Inspection) Sample() map[string]any {
	if i.Schema == nil {
		return map[string]any{}
	}
	images := map[string]bool{}
	for _, v := range i.Variables {
		if v.Type == "image" {
			images[v.Path] = true
		}
	}
	return i.Schema.sampleObject("", images)
}

func (s *Schema) sampleObject(path string, images map[string]bool) map[string]any {
	out := make(map[string]any, len(s.Properties))
	for key, child := range s.Properties {
		name := key
		if path != "" {
			name = path + expr.Property(key)
		}
		out[key] = child.sample(name, images)
	}
	return out
}

func (s *Schema) sample(path string, images map[string]bool) any {
	if s == nil {
		return ""
	}
	if s.Default != nil {
		return s.Default
	}
	switch s.Type {
	case "object":
		return s.sampleObject(path, images)
	case "array":
		if s.Items == nil {
			return []any{}
		}
		return []any{s.Items.sample(path+"[]", images)}
	case "number":
		return float64(1)
	case "boolean":
		return false
	case "string":
		if s.Format == "date" {
			return "2000-01-01"
		}
	}
	if images[path] {
		return ""
	}
	if s.Title != "" {
		return s.Title
	}
	return ""
}
