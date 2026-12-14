---
title: Values and fields
description: Write expressions, declare input fields and use local variables.
---

## Read input data

Use double braces to output a value. A dot follows a path through nested objects. Quoted property keys are also supported.

```text
{{ customer.name }}
{{ customer["name"] }}
{{ customer.phone ?? "No phone supplied" }}
{{ (line.quantity * line.price) | currency("GBP") }}
```

A missing path renders as empty text. The null coalescing operator uses the fallback only for missing or null values. A zero, false or empty string is retained. The renderer escapes XML characters and preserves line breaks and tabs.

Use numbers, quoted strings, true, false and null in expressions. Supported operators include `+ - * /`, numeric comparisons, `== !=`, `and or not` and `??`. Filters bind more tightly than arithmetic. Use parentheses to filter a calculated result. String comparisons are case-sensitive.

## Declare a field

Put each declaration in its own paragraph. Declarations disappear from rendered documents. Labels and types appear in the [playground](/server/#playground) and in inspection output.

```text
{% field customer.name type="text" label="Customer name" required=true %}
{% field invoice.discount type="number" default=0 %}
{% field invoice.paid type="boolean" required=false %}
```

Use global dotted paths. Field types are text, string, number, boolean, date, image and array. Literal defaults apply when the path is missing or null. Explicit types take priority over inference. References in conditionals are optional unless explicitly required. Validation is a separate operation.

## Calculate a local value

```text
{% set subtotal = quantity * price %}
{{ subtotal | number(2) }}
```

Assignments affect following expressions in the current scope. Each loop iteration and conditional branch gets its own scope. The body and the styles part containing headers and footers are evaluated separately. Local names do not become form fields.

## Add a comment

```text
{# Update the payment wording before sending. #}
```

Comments are omitted from output. Keep the comment in one paragraph. The original template still contains its text.

## Convert existing templates

If you are migrating from Blade-style templates, rewrite their directives as native expressions, including those in headers and footers. Directives starting with `@` are ordinary text to ShredPDF. Dollar-prefixed variables and arrow access are invalid inside expressions.

| Intent | Writer text |
| --- | --- |
| Output a value | `{{ invoice_address }}` |
| Repeat a row for every line | `{% row line in lines %}{{ loop.iteration }}. {{ line.name }}` |
| Output a value in another cell of that row | `{{ line.quantity }}` |
| Show a column heading conditionally | `{% if has_discounts %}List{% endif %}` |
| Mark a checkbox | `{% if correction_type == "Scrap" %}X{% endif %}` |
| Display a signature when present | `{% if signature %}{% image signature width="2cm" %}{% endif %}` |

Run `shredpdf inspect template.odt` to check the inferred fields. Render representative data and look for any remaining literal directives.
