---
title: Tables and pages
description: Repeat rows, groups of rows and page-sized sections.
---

## One row per item

Create a table with a header and one example row. Put the row marker inside the first cell. It applies to every cell in the row.

| Description | Quantity | Total |
| --- | --- | --- |
| `{% row item in invoice.items %}{{ item.name }}` | `{{ item.quantity }}` | `{{ item.quantity * item.price }}` |

An empty array removes the example row. Keep the header outside the repeated row.

## Several rows per item

Use a rows block for a product line followed by optional specifications. Put the following markers in two adjacent table rows.

| First cell | Second cell |
| --- | --- |
| `{% rows line in lines %}{{ line.name }}` | `{{ line.price }}` |
| `{% rowif line.note %}Specification` | `{{ line.note }}{% endrows %}` |

The group includes the opening and closing rows. Both must be siblings in the same table section. The second row disappears for items without a note. Use `{% paragraphif customer.note %}{{ customer.note }}` to conditionally remove just a paragraph.

## Start each item on a new page

```text
{% page customer in customers %}
Dear {{ customer.name }}
Your reference is {{ customer.reference }}.
{% empty %}
No recipients
{% endpage %}
```

Put `page` and `endpage` in their own paragraphs. The renderer inserts a page break between iterations. A long letter can naturally span multiple pages. For an explicit break, place `{% pagebreak %}` in its own paragraph. In ODT templates, both features require an expanded automatic styles section, normally present in documents saved by Writer.
