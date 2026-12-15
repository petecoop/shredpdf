package shredpdf

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/qr"
)

// Draw at an integral number of pixels per module, with a white quiet zone.
func codePNG(kind, value string) (string, int, int, error) {
	var code barcode.Barcode
	var err error
	if kind == "qr" {
		if len(value) > 2000 {
			return "", 0, 0, fmt.Errorf("QR data exceeds 2000 bytes")
		}
		code, err = qr.Encode(value, qr.M, qr.Auto)
	} else {
		if len(value) > 100 {
			return "", 0, 0, fmt.Errorf("Code 128 data exceeds 100 bytes")
		}
		for _, r := range value {
			if r < 32 || r > 126 {
				return "", 0, 0, fmt.Errorf("Code 128 requires printable ASCII")
			}
		}
		code, err = code128.Encode(value)
	}
	if err != nil {
		return "", 0, 0, err
	}
	width, height := code.Bounds().Dx()*4, code.Bounds().Dy()*4
	margin := 16
	if kind == "barcode" {
		height = 200
		margin = 40
	}
	scaled, err := barcode.Scale(code, width, height)
	if err != nil {
		return "", 0, 0, err
	}
	totalW, totalH := width+2*margin, height+2*margin
	img := image.NewGray(image.Rect(0, 0, totalW, totalH))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(margin, margin, width+margin, height+margin), scaled, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", 0, 0, err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), totalW, totalH, nil
}
