package engine

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/petecoop/shredpdf/internal/expr"
)

// ValidationError identifies one invalid input by its JSON path.
type ValidationError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e ValidationError) Error() string {
	if e.Message == "is required" {
		return e.Path + " " + e.Message
	}
	return e.Path + ": " + e.Message
}

// ValidationErrors lists schema failures in path order, with arrays in input order.
type ValidationErrors []ValidationError

func (errs ValidationErrors) Error() string {
	var b strings.Builder
	for i, e := range errs {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(e.Error())
	}
	return b.String()
}

// Bound the Cartesian product of many required fields and many empty rows.
const maxIssues = 1000

func (s *Schema) validate(data any, path string) error {
	issues := s.check(data, path, nil)
	if len(issues) == 0 {
		return nil
	}
	if len(issues) > maxIssues {
		issues[maxIssues] = ValidationError{"$", "additional validation errors omitted"}
	}
	return issues
}

func (s *Schema) check(data any, path string, issues ValidationErrors) ValidationErrors {
	ok := true
	switch s.Type {
	case "object":
		var obj map[string]any
		obj, ok = data.(map[string]any)
		if ok {
			// Avoid scanning every optional property for each sparse array item.
			keys := slices.Clone(s.Required)
			for key, value := range obj {
				if value != nil && s.Properties[key] != nil {
					if _, required := slices.BinarySearch(s.Required, key); !required {
						keys = append(keys, key)
					}
				}
			}
			slices.Sort(keys)
			for _, key := range keys {
				if len(issues) > maxIssues {
					break
				}
				value := obj[key]
				if value != nil {
					issues = s.Properties[key].check(value, path+expr.Property(key), issues)
				} else {
					issues = append(issues, ValidationError{path + expr.Property(key), "is required"})
				}
			}
		}
	case "array":
		var list []any
		list, ok = data.([]any)
		if ok && s.Items != nil {
			for j, v := range list {
				if len(issues) > maxIssues {
					break
				}
				issues = s.Items.check(v, fmt.Sprintf("%s[%d]", path, j), issues)
			}
		}
	case "boolean":
		_, ok = data.(bool)
	case "number":
		_, ok = data.(float64)
	case "string":
		var value string
		value, ok = data.(string)
		if ok && s.Format == "date" {
			if _, err := time.Parse("2006-01-02", value); err != nil {
				if _, err = time.Parse(time.RFC3339, value); err != nil {
					return append(issues, ValidationError{path, "expected date"})
				}
			}
		}
	}
	if !ok {
		issues = append(issues, ValidationError{path, "expected " + s.Type})
	}
	return issues
}

// RenderError wraps a failure while producing a document.
type RenderError struct{ Err error }

func (e *RenderError) Error() string { return e.Err.Error() }
func (e *RenderError) Unwrap() error { return e.Err }
