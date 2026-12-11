// Package qrtest legge il QR di un cartello: serve ai test (della 2.0 e del
// confronto con la 1.x) per verificare che il QR stampato sia leggibile e
// porti l'URL atteso. Non va importato dal codice di produzione.
package qrtest

import (
	"image"
	"image/draw"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// Decode legge il QR di img: prima l'immagine intera, poi il solo riquadro
// del QR di un cartello (QR_LEFT/QR_TOP/QR_SIZE della 1.x).
func Decode(img image.Image) (string, error) {
	text, err := decode(img)
	if err == nil {
		return text, nil
	}
	const left, top, size = 240, 500, 920
	r := image.Rect(left, top, left+size, top+size)
	if !r.In(img.Bounds()) {
		return "", err
	}
	crop := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(crop, crop.Bounds(), img, r.Min, draw.Src)
	return decode(crop)
}

func decode(img image.Image) (string, error) {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", err
	}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true})
	if err != nil {
		return "", err
	}
	return res.GetText(), nil
}
