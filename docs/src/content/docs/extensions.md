---
title: Custom extensions
description: Register Go filters, functions and trusted template fragments.
---

Each engine owns its registrations. Configure it before starting the server. Compiling a template captures the registered callbacks and text fragments. Other engines and package-level calls remain independent.

## Register a filter and a function

A filter receives the value on its left followed by the arguments in parentheses. A function receives only its explicit arguments.

```go
package documents

import (
    "fmt"
    "strings"

    "github.com/petecoop/shredpdf"
)

func NewEngine() (*shredpdf.Engine, error) {
    e := shredpdf.New()
    err := e.RegisterFilter("postcode", func(value any, args ...any) (any, error) {
        s, ok := value.(string)
        if !ok || len(args) != 0 {
            return nil, fmt.Errorf("postcode needs a string and no arguments")
        }
        return strings.ToUpper(strings.TrimSpace(s)), nil
    })
    if err != nil {
        return nil, err
    }
    err = e.RegisterFunction("company", func(args ...any) (any, error) {
        if len(args) != 0 {
            return nil, fmt.Errorf("company takes no arguments")
        }
        return "North Street Design", nil
    })
    if err != nil {
        return nil, err
    }
    err = e.RegisterInclude("terms", "Payment is due within {{ days ?? 30 }} days.")
    if err != nil {
        return nil, err
    }
    return e, nil
}
```

Call `e.Open(path)` or `e.Compile(bytes)` on the configured engine. The following template text uses all three extensions.

```text
{{ company() }}
{{ customer.postcode | postcode }}
{% include "terms" %}
```

## Callback contract

- Validate argument counts and types before indexing or converting. Unknown callback names fail during compilation. Errors returned by a callback include the source location during rendering.
- Treat inputs as read-only. Callbacks may run concurrently. Return the same value types used by JSON decoding, including float64, string, bool, nil, []any and map[string]any.
- Register only operations you would allow any template author to invoke. Use distinct names for custom filters and built-ins. Registration rejects duplicates.
- Include sources are plain UTF-8 template text, one paragraph per line. Markup is escaped. Nested includes are bounded and names resolve only through the registry.

## Include shared wording

Put this directive on a paragraph of its own.

```text
{% include "terms" %}
```

Create a UTF-8 file called `fragments/terms.txt`. Each line becomes a paragraph. It can contain expressions, including references to the surrounding loop item.

```text
Please pay within {{ days ?? 30 }} days.
Thank you, {{ customer.name }}.
```

```sh
shredpdf render contract.docx --includes fragments --data contract.json --output signed.docx
shredpdf serve --playground --includes fragments
```

The CLI registers the directory's top-level .txt files by basename at startup. Restart the server after editing them. Include names are literal strings. A template has no filesystem access. The Go API above can register fragments directly.
