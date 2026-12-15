---
title: Conditions and loops
description: Select content and repeat blocks.
---

## Select a branch

```text
{% if invoice.paid %}
Paid in full
{% elseif invoice.overdue %}
Payment overdue
{% else %}
Payment due {{ invoice.due }}
{% endif %}
```

Only the first matching branch runs. Missing values, null, false, zero, empty strings and empty collections are false in conditions. Use a single line for an inline condition such as `{% if taxable %}VAT included{% endif %}`.

For blocks of content, put opening and closing tags in separate paragraphs at the same document level. Keep both ends inside the same cell when writing a block within a table.

## Repeat a block

```text
{% for item in items | where("active", true) %}
{{ loop.iteration }}. {{ item.name }}
{% empty %}
No active items
{% endfor %}
```

A missing or empty array selects the optional empty branch. The loop exposes `loop.index` starting at zero, `loop.iteration` starting at one, and the booleans `loop.first` and `loop.last`. Nested loops have their own metadata. Use [row and page directives](/tables/) when the document structure itself should repeat.
