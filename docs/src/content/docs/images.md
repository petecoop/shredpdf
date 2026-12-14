---
title: Images
description: Insert images, QR codes and Code 128 barcodes.
---

## Images, QR and Code 128

```text
{% image company.logo width="40mm" %}
{% qr invoice.url width="3cm" %}
{% barcode product.sku width="65mm" height="18mm" %}
```

Images accept base64 PNG or JPEG, including data URLs. QR codes accept up to 2,000 bytes. Code 128 accepts up to 100 printable ASCII characters. Empty input inserts nothing. All three directives embed PNG or JPEG data without fetching external resources.

Use cm, mm, in or pt. One dimension preserves the aspect ratio. Two dimensions set a fixed size. The default width is 4 cm. Keep QR codes square and test printed codes at their final size.
