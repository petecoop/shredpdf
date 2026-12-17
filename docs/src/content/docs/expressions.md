---
title: Expression reference
description: Look up expression syntax, evaluation order, supported values and common template errors.
---

Use `{{ expression }}` to print a value. Use the same expressions in `if`, `set` and the collection part of a loop. See [values and fields](/values/) for the filter list and [control flow](/control-flow/) for blocks.

## Values and paths

```text
{{ customer.name }}
{{ customer["Company Name"] }}
{{ customer["postal-code"] }}
{{ customer["contact.email"] }}
{{ invoice.items[0].description ?? "No first item" }}
{{ matrix[1][0] }}
```

- Names start with an ASCII letter or underscore and can contain digits. Quoted keys preserve punctuation, spaces and dots. A quoted `"0"` is an object key.
- An unquoted numeric index is a non-negative integer starting at zero. Missing keys and out-of-range indexes produce null. Indexes on paths are literal. For a computed collection, assign it with `set` before indexing it.
- Literals include `true`, `false`, `null`, decimal numbers, single- or double-quoted strings and arrays such as `["paid", "settled"]`. Escape a matching quote or backslash with a backslash. Typographic curly quotes from Word or Writer work as delimiters.
- Print a scalar (text, number, boolean or null). Use `join` or a loop for arrays. Read a property of an object before printing it.
- To print the delimiters themselves, use `{{ "{{" }}` and `{{ "}}" }}`. Tags must fit within one paragraph. An expression may contain up to 256 tokens.

## Evaluation order

Higher rows bind more tightly. Operators on the same row associate from left to right. Parentheses override the order.

| Operators | Meaning |
| --- | --- |
| `.key`, `[0]`, `["key"]` | Read a path |
| `\|` | Apply a filter |
| `-` (unary), `not`, `!` | Negate a number or invert a condition |
| `*`, `/` | Multiply, divide |
| `+`, `-` | Add, subtract |
| `<`, `<=`, `>`, `>=` | Compare numbers |
| `==`, `!=`, `in` | Compare scalars or check membership in an array |
| `and`, `&&` | Both conditions hold |
| `or`, `\|\|` | At least one condition holds |
| `??` | Use a fallback for missing or null values |

```text
{{ (quantity * price) | currency("GBP") }}
{% if status in ["paid", "settled"] and not refunded %}Paid{% endif %}
{{ (quantity ?? 0) * (price ?? 0) }}
```

`quantity * price | currency("GBP")` formats the price first, leaving text where multiplication needs a number. A fallback after a calculation cannot catch errors inside it. Give each missing operand its own fallback.

Equality is case-sensitive and distinguishes types. `"1" == 1` is false. Arithmetic requires numbers. Division by zero and non-finite results are errors. Missing values, null, false, zero, empty text and empty collections are false in conditions. Logical operators return booleans and skip the right operand when the result is known.

`??` and `default` evaluate the fallback only when needed. Both preserve zero, false and empty text.

## Working with collections

```text
{% set active = items | where("active", true) | sort("name") %}
{{ active[0].name ?? "No active items" }}
{% for group in active | group_by("category") %}
{{ group.key ?? "Uncategorised" }}
{% for item in group.items %}
{{ item.name }} — {{ item.price | currency("GBP") }}
{% endfor %}
{% endfor %}
```

`where`, `sort`, `group_by` and `sum` accept a dotted property name such as `"product.price"`. Groups follow the first occurrence of each key. A missing key joins the null group. Each group contains `key` and `items`. Sorting leaves the input unchanged.

## Scope and validation

Assignments are visible to later expressions in the same scope. A branch or loop iteration can shadow an outer name. The previous binding returns after that scope ends. `loop`, `true`, `false`, `null`, `and`, `or`, `not` and `in` are reserved for local bindings.

`inspect` infers a shared schema for array items. It cannot guarantee an index exists or predict which branch, filter or group will run. Declare important input fields explicitly. `validate --data` checks the schema. Add `--strict` to also render the template in memory and catch errors in the selected branches.

## Common errors

| Message | What to check |
| --- | --- |
| `unclosed` or `unexpected` | Match both ends of a block at the same document level. Keep each tag in one paragraph. |
| `expected scalar` | Select a property, join a list or loop over the items. |
| `expects numbers` | Send JSON numbers without quotes. Apply formatting after arithmetic. |
| `missing value` | Supply the selected field, use a fallback or mark a genuinely optional field with `required=false`. |
| `unknown filter` | Check the spelling and which filters are available in your editor. |

For a location such as `word/document.xml paragraph 13 (table 1, row 2, cell 3)` (or `content.xml` in ODT), start with the table and cell. Paragraph counts include headings and paragraphs inside tables. Headers and footers live in `word/header*.xml` / `word/footer*.xml` for DOCX and `styles.xml` for ODT.
