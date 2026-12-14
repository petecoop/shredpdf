package shredpdf

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
)

// Preserve the original namespace prefixes, extensions and encryption metadata.
func withoutPreviews(data []byte) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var out bytes.Buffer
	last := int64(0)
	for {
		start := d.InputOffset()
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		tag, ok := token.(xml.StartElement)
		if !ok || tag.Name.Local != "file-entry" {
			continue
		}
		for _, a := range tag.Attr {
			if a.Name.Local == "full-path" && strings.HasPrefix(a.Value, "Thumbnails/") {
				if err := d.Skip(); err != nil {
					return nil, err
				}
				out.Write(data[last:start])
				last = d.InputOffset()
				break
			}
		}
	}
	out.Write(data[last:])
	return out.Bytes(), nil
}
