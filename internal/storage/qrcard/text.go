package qrcard

import (
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

var (
	//go:embed fonts/Inter-Regular.ttf
	interRegular []byte
	//go:embed fonts/Inter-Bold.ttf
	interBold []byte
)

type fonts struct{ regular, bold *opentype.Font }

// loadFonts analizza i font incorporati una volta sola.
var loadFonts = sync.OnceValues(func() (*fonts, error) {
	r, err := opentype.Parse(interRegular)
	if err != nil {
		return nil, fmt.Errorf("qrcard: font regolare: %w", err)
	}
	b, err := opentype.Parse(interBold)
	if err != nil {
		return nil, fmt.Errorf("qrcard: font grassetto: %w", err)
	}
	return &fonts{regular: r, bold: b}, nil
})

// textBox è un riquadro di testo (textLayer della 1.x): il testo va a capo
// sulle parole (o sui caratteri, per una parola più lunga della riga), è
// centrato verticalmente e, salvo alignLeft, orizzontalmente; se non entra
// il corpo scende di 2 px alla volta fino a 16.
type textBox struct {
	left, top, width, height, size int
	bold, alignLeft                bool
	color                          color.RGBA
}

const minFontSize = 16

func drawText(dst *image.RGBA, f *fonts, text string, b textBox) error {
	ft := f.regular
	if b.bold {
		ft = f.bold
	}
	var (
		face   font.Face
		lines  []string
		lineH  int
		ascent fixed.Int26_6
	)
	for size := b.size; size >= minFontSize; size -= 2 {
		fc, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
		if err != nil {
			return err
		}
		m := fc.Metrics()
		face, ascent = fc, m.Ascent
		lineH = (m.Ascent + m.Descent).Ceil()
		lines = wrap(fc, text, b.width)
		if len(lines)*lineH <= b.height {
			break
		}
	}
	total := len(lines) * lineH
	if total > b.height {
		return ErrTextTooLong
	}
	top := b.top + (b.height-total+1)/2
	d := font.Drawer{Dst: dst, Src: image.NewUniform(b.color), Face: face}
	for i, line := range lines {
		x := b.left
		if !b.alignLeft {
			x += (b.width - font.MeasureString(face, line).Ceil() + 1) / 2
		}
		d.Dot = fixed.Point26_6{X: fixed.I(x), Y: fixed.I(top+i*lineH) + ascent}
		d.DrawString(line)
	}
	return nil
}

// wrap divide text in righe larghe al più width pixel (wrap 'word-char' di
// Pango): "\n" separa i paragrafi, le righe si spezzano sugli spazi e una
// parola più larga della riga si spezza fra i caratteri.
func wrap(face font.Face, text string, width int) []string {
	fits := func(s string) bool { return font.MeasureString(face, s).Ceil() <= width }
	var lines []string
	for par := range strings.SplitSeq(text, "\n") {
		line := ""
		for _, word := range strings.Fields(par) {
			cand := word
			if line != "" {
				cand = line + " " + word
			}
			if fits(cand) {
				line = cand
				continue
			}
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			if fits(word) {
				line = word
				continue
			}
			for _, r := range word {
				if c := line + string(r); fits(c) || line == "" {
					line = c
				} else {
					lines = append(lines, line)
					line = string(r)
				}
			}
		}
		lines = append(lines, line)
	}
	return lines
}
