---
title: Values, filters and fields
description: Write expressions, format values with filters, declare input fields and use local variables.
---

## Read input data

Use double braces to output a value. A dot follows a path through nested objects. Quoted property keys are also supported. See the [expression reference](/expressions/) for indexing, precedence, membership and error handling.

```text
{{ customer.name }}
{{ customer["postal-code"] }}
{{ invoice.items[0].name ?? "No items" }}
{{ customer.phone ?? "No phone supplied" }}
{{ (line.quantity * line.price) | currency("GBP") }}
```

A missing path renders as empty text. The null coalescing operator uses the fallback only for missing or null values. A zero, false or empty string is retained. The renderer escapes XML characters and preserves line breaks and tabs.

Use numbers, quoted strings, true, false and null in expressions. Supported operators include `+ - * /`, numeric comparisons, `== !=`, `and or not` and `??`. Filters bind more tightly than arithmetic. Use parentheses to filter a calculated result. String comparisons are case-sensitive.

## Format with filters

Apply filters from left to right with a pipe. Quotes around string arguments are required.

| Expression | Result |
| --- | --- |
| `name \| upper` or `name \| lower` | Uppercase or lowercase text |
| `name \| trim` | Text without leading and trailing whitespace |
| `reference \| replace("-", " ")` | Text with every literal match replaced. The search string must be non-empty. |
| `amount \| round(2)` | Number rounded to 0–15 places, default 0. Halfway values round away from zero. |
| `rate \| percent(1)` | Text with 0–15 decimal places, default 0. A rate of 0.125 gives 12.5% with one place. |
| `tags \| first` or `tags \| last` | First or last item, or null for an empty array |
| `tags \| sort` or `items \| sort("price")` | New array in stable ascending order. Keys must all be numbers or all be strings. |
| `items \| group_by("category")` | Array of groups with `key` and `items`, in first-seen order |
| `name \| length` | Unicode characters, or item count for an array |
| `reference \| default("Draft")` | Fallback for null or missing values |
| `amount \| number(2)` | Fixed decimal places from 0 to 15 |
| `amount \| currency("GBP")` or `currency("EUR", "de")` | Any ISO 4217 currency, formatted for a locale (default `en`) |
| `issued \| date("long")` or `date("dd/MM/yyyy", "en-GB")` | ISO date or RFC3339 timestamp, formatted with a locale style or a pattern |
| `tags \| join(", ")` | Scalar array joined with a separator |
| `items \| sum("price")` | Sum of numeric fields |
| `items \| where("active", true)` | Items with a matching scalar property |

`currency` uses CLDR data. The currency code sets the decimal places: JPY has 0, GBP has 2 and KWD has 3. The optional locale, such as `de`, `fr-CA` or `en-IN`, sets the symbol, where it goes, the separators and the digit grouping. `1234.5 | currency("EUR", "de")` gives `1.234,50 €`. An unknown currency code is a render error.

Numbers use float64. Calculate precision-sensitive financial amounts in your application.

```text
{{ items | where("active", true) | sum("price") | currency("GBP") }}
```

### Dates

`date` takes a style or a pattern, then an optional locale that defaults to `en`. A style uses the locale's own layout, so it is the simplest way to get a correct date for each audience.

| Style | `en` | `en-GB` | `de` |
| --- | --- | --- | --- |
| `short` | 12/14/26 | 14/12/26 | 14.12.26 |
| `medium` | Dec 14, 2026 | 14 Dec 2026 | 14.12.2026 |
| `long` | December 14, 2026 | 14 December 2026 | 14. Dezember 2026 |
| `full` | Monday, December 14, 2026 | Monday, 14 December 2026 | Montag, 14. Dezember 2026 |

For a fixed layout, use the supported subset of [CLDR date patterns](https://unicode.org/reports/tr35/tr35-dates.html#Date_Field_Symbol_Table). The table lists common fields. Repeating a letter changes the width: `M` gives 3, `MM` gives 03, `MMM` gives Mar and `MMMM` gives March. Month and weekday names follow the locale.

| Field | Letters | Example |
| --- | --- | --- |
| Year | `y` `yy` `yyyy` | 2026, 26, 2026 |
| Quarter | `Q` `QQQ` | 4, Q4 |
| Month | `M` `MM` `MMM` `MMMM` | 3, 03, Mar, March |
| Day of month, day of year | `d` `dd`, `D` | 5, 05, 64 |
| Weekday | `EEE` `EEEE` | Thu, Thursday |
| Hour 0–23, 1–12 | `H` `HH`, `h` `hh` | 15, 3 |
| AM or PM | `a` | PM |
| Minute, second, fraction | `mm`, `ss`, `SSS` | 04, 05, 123 |
| Time zone offset | `Z`, `XXX` | +0100, +01:00 (`XXX` gives Z for UTC) |

Put literal words in single quotes and write `''` for an apostrophe. Any other unquoted letter is an error, so a misspelt pattern fails instead of printing the wrong text.

```text
{{ issued | date("dd/MM/yyyy") }}                    → 05/03/2026
{{ issued | date("EEEE d MMMM y 'at' HH:mm") }}      → Thursday 5 March 2026 at 15:04
{{ issued | date("d MMMM y", "fr") }}                → 5 mars 2026
{{ issued | date("full", "pt-BR") }}                 → quinta-feira, 5 de março de 2026
```

A regional locale such as `de-AT` falls back to its language, then to `en`. Times are shown in the offset of the timestamp you pass in.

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
