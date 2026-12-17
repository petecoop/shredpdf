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

A missing path printed on its own renders as empty text in non-strict mode. The null coalescing operator uses the fallback only for missing or null values. A zero, false or empty string is retained. The renderer escapes XML characters and preserves line breaks and tabs.

Use numbers, quoted strings, true, false and null in expressions. Supported operators include `+ - * /`, numeric comparisons, `== !=`, `and or not` and `??`. Filters bind more tightly than arithmetic. Use parentheses to filter a calculated result. String comparisons are case-sensitive.

### Missing values in filters

Filters still run in non-strict mode. `date` needs a date string. `number`, `round`, `percent` and `currency` need a number. All five fail on missing or null input. Put a fallback **before** the filter or skip the expression when the value is absent.

```text
{{ amount | default(0) | currency("GBP") }}
{{ (issued ?? "2000-01-01") | date("long") }}
{% if issued %}{{ issued | date("long") }}{% endif %}
```

A fallback after `date` runs too late. Neither `default` nor `??` replaces an empty string or repairs a malformed date. Text filters treat missing input as empty text, `length` returns zero and collection filters treat it as an empty array.

## Format with filters

Filters run from left to right. This example keeps active items, adds their prices and formats the total in pounds.

```text
{{ items | where("active", true) | sum("price") | currency("GBP") }}
```

The **Input** column describes the value to the left of the pipe (`|`). Put arguments in parentheses and quote literal strings. A *scalar* is a string, number, boolean or null.

| Filter | Input | Description | Example |
| --- | --- | --- | --- |
| `default` | Any value | Uses the fallback only for missing or null values. Keeps `0`, `false` and empty strings. | `ref \| default("Draft")` |
| `upper` | Scalar | Converts [text](#text-filters) to uppercase. | `name \| upper` |
| `lower` | Scalar | Converts [text](#text-filters) to lowercase. | `email \| lower` |
| `trim` | Scalar | Removes leading and trailing whitespace from [text](#text-filters). | `name \| trim` |
| `replace` | Scalar | Replaces every literal match in [text](#text-filters). The search string must be non-empty. | `ref \| replace("-", " ")` |
| `length` | Scalar or array | Counts Unicode code points in text or items in an array. | `items \| length` |
| `round` | Number | Returns a [rounded number](#numbers-and-percentages) for further calculations. Halfway values round away from zero. | `price \| round`<br>`price \| round(2)` |
| `number` | Number | Returns text with a [fixed number of decimal places](#numbers-and-percentages), including trailing zeros. | `12.5 \| number(2)` → `12.50` |
| `percent` | Number | Multiplies by 100 and formats the result as a [percentage](#numbers-and-percentages). | `0.126 \| percent` → `13%`<br>`0.126 \| percent(1)` → `12.6%` |
| `currency` | Number | Formats an amount using a [currency code and optional locale](#currency). | `price \| currency("GBP")`<br>`price \| currency("GBP", "en-GB")` |
| `date` | ISO date or RFC3339 timestamp string | Formats a date using a [style or pattern](#dates) and an optional locale. | `issued \| date("long")`<br>`issued \| date("long", "en-GB")` |
| `first` | Array | Returns the first item, or null if empty. | `tags \| first` |
| `last` | Array | Returns the last item, or null if empty. | `tags \| last` |
| `join` | Array of scalars | Joins the items as text using the supplied separator. | `tags \| join(", ")` |
| `sum` | Array of objects | Adds the [numeric property](#collections) on each item. An empty array gives zero. | `items \| sum("price")` |
| `where` | Array of objects | Keeps items whose [property](#collections) equals the supplied scalar, including its type. | `items \| where("active", true)` |
| `sort` | Array of numbers, strings or objects | Returns a sorted copy in ascending order. Values or [selected properties](#collections) must be all numbers or all strings. Ties keep their original order. | `tags \| sort`<br>`items \| sort("price")` |
| `group_by` | Array of objects | [Groups items](#collections) by a scalar property. Each group has `key` and `items`. Groups appear in first-seen order. | `items \| group_by("category")` |

### Text filters

The text filters convert scalars to text before processing them. When inferring a schema, ShredPDF assumes string inputs for `upper`, `lower`, `trim` and `replace` unless you [declare a different type](#declare-a-field).

### Numbers and percentages

For `round`, `number` and `percent`, use an integer from 0 to 15 for the decimal places. Only `number` requires this argument. The other two default to zero places.

Use `round` if you still need to do arithmetic. Use `number` or `percent` when you want to display the result as text. Numbers use float64. Calculate precision-sensitive financial amounts in your application.

### Currency

The first argument is an ISO 4217 currency code. It sets the number of decimal places. Japanese yen (`JPY`) use zero, British pounds (`GBP`) use two and Kuwaiti dinars (`KWD`) use three. An unknown code causes a render error.

The optional second argument is a locale, which specifies a language and optionally a region. It controls the currency symbol, its position and how digits are grouped and separated. The default is `en`. Changing the locale changes how the same amount appears.

```text
{{ 1234.5 | currency("EUR") }}         → €1,234.50
{{ 1234.5 | currency("EUR", "de") }}   → 1.234,50 €
```

These formatting rules come from [Unicode’s Common Locale Data & Rules (CLDR)](https://cldr.unicode.org/). You can look up currency codes and decimal places in [Unicode’s currency data](https://www.unicode.org/cldr/charts/latest/supplemental/detailed_territory_currency_information.html).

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

### Collections

`where`, `sort`, `group_by` and `sum` accept a dotted property name such as `"product.price"`. Use the same path you would write for one item, without the loop variable.

```text
{% for item in items | sort("product.price") %}
{{ item.product.name }} — {{ item.product.price | currency("GBP") }}
{% endfor %}
```

See [working with collections](/expressions/#working-with-collections) for an example that filters, sorts and groups items by category.

## Declare a field

Put each declaration in its own paragraph. Declarations disappear from rendered documents. Labels and types appear in inspection output.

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

Assignments affect following expressions in the current scope. Each loop iteration and conditional branch gets its own scope. The document body and separate parts containing headers and footers (`styles.xml` in ODT, `word/header*.xml` and `word/footer*.xml` in DOCX) are evaluated separately. Local names do not become form fields.

## Add a comment

```text
{# Update the payment wording before sending. #}
```

Comments are omitted from output. Keep the comment in one paragraph. The original template still contains its text.
