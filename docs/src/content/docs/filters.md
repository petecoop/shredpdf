---
title: Filters and images
description: Format text and numbers, aggregate collections and insert images or codes.
---

## Built-in filters

Apply filters from left to right with a pipe. Quotes around string arguments are required.

| Expression | Result |
| --- | --- |
| `name \| upper` or `name \| lower` | Uppercase or lowercase text |
| `name \| length` | Unicode characters, or item count for an array |
| `reference \| default("Draft")` | Fallback for null or missing values |
| `amount \| number(2)` | Fixed decimal places from 0 to 15 |
| `amount \| currency("GBP")` | Two decimals and a GBP, EUR or USD symbol, or a currency code |
| `issued \| date("d/m/Y")` | Formatted ISO date or RFC3339 timestamp |
| `tags \| join(", ")` | Scalar array joined with a separator |
| `items \| sum("price")` | Sum of numeric fields |
| `items \| where("active", true)` | Items with a matching scalar property |

Date tokens are Y, m, d, H, i and s. Numbers use float64. Calculate precision-sensitive financial amounts in your application.

```text
{{ items | where("active", true) | sum("price") | currency("GBP") }}
```

## Images, QR and Code 128

```text
{% image company.logo width="40mm" %}
{% qr invoice.url width="3cm" %}
{% barcode product.sku width="65mm" height="18mm" %}
```

Images accept base64 PNG or JPEG, including data URLs. QR codes accept up to 2,000 bytes. Code 128 accepts up to 100 printable ASCII characters. Empty input inserts nothing. All three directives embed PNG or JPEG data without fetching external resources.

Use cm, mm, in or pt. One dimension preserves the aspect ratio. Two dimensions set a fixed size. The default width is 4 cm. Keep QR codes square and test printed codes at their final size.
