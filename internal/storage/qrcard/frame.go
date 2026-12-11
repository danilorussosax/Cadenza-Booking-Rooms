package qrcard

import (
	"image"
	"image/color"
	"math"

	"golang.org/x/image/vector"
)

// drawFrame disegna l'SVG di sfondo della 1.x:
//
//	<rect x="28" y="28" width="1344" height="1944" rx="52" fill="white" stroke="#172b43" stroke-width="5"/>
//	<line x1="170" y1="1460" x2="1230" y2="1460" stroke="#cbd5e1" stroke-width="2"/>
//	<rect x="90" y="1760" width="1220" height="175" rx="26" fill="#fff8e8" stroke="#cba54a" stroke-width="2"/>
//	<path d="M175 1797 L132 1872 L218 1872 Z" fill="#f4c24d" stroke="#765619" stroke-width="3" stroke-linejoin="round"/>
//
// Ogni contorno è l'area fra due tracciati percorsi in versi opposti: il
// rasterizzatore somma le aree con segno, quindi l'interno si annulla.
func drawFrame(dst *image.RGBA) {
	fill(dst, ink, func(z *vector.Rasterizer) { strokeRoundRect(z, 28, 28, 1344, 1944, 52, 5) })
	fill(dst, divider, func(z *vector.Rasterizer) { rect(z, 170, 1459, 1230, 1461) })
	fill(dst, noteFill, func(z *vector.Rasterizer) { roundRect(z, 90, 1760, 1220, 175, 26, false) })
	fill(dst, noteStroke, func(z *vector.Rasterizer) { strokeRoundRect(z, 90, 1760, 1220, 175, 26, 2) })
	tri := [3][2]float32{{175, 1797}, {132, 1872}, {218, 1872}}
	fill(dst, warnFill, func(z *vector.Rasterizer) { polygon(z, tri[:]) })
	fill(dst, warnStroke, func(z *vector.Rasterizer) { strokePolygonRound(z, tri[:], 3) })
}

func fill(dst *image.RGBA, c color.RGBA, path func(z *vector.Rasterizer)) {
	b := dst.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	path(z)
	z.Draw(dst, b, image.NewUniform(c), image.Point{})
}

func rect(z *vector.Rasterizer, x0, y0, x1, y1 float32) {
	z.MoveTo(x0, y0)
	z.LineTo(x1, y0)
	z.LineTo(x1, y1)
	z.LineTo(x0, y1)
	z.ClosePath()
}

// kappa approssima un quarto di cerchio con una cubica.
const kappa = 0.5522847498

// roundRect traccia un rettangolo con angoli di raggio r, in senso orario
// (reverse: antiorario).
func roundRect(z *vector.Rasterizer, x, y, w, h, r float32, reverse bool) {
	r = min(r, w/2, h/2)
	k := r * kappa
	x1, y1 := x+w, y+h
	if !reverse {
		z.MoveTo(x+r, y)
		z.LineTo(x1-r, y)
		z.CubeTo(x1-r+k, y, x1, y+r-k, x1, y+r)
		z.LineTo(x1, y1-r)
		z.CubeTo(x1, y1-r+k, x1-r+k, y1, x1-r, y1)
		z.LineTo(x+r, y1)
		z.CubeTo(x+r-k, y1, x, y1-r+k, x, y1-r)
		z.LineTo(x, y+r)
		z.CubeTo(x, y+r-k, x+r-k, y, x+r, y)
	} else {
		z.MoveTo(x+r, y)
		z.CubeTo(x+r-k, y, x, y+r-k, x, y+r)
		z.LineTo(x, y1-r)
		z.CubeTo(x, y1-r+k, x+r-k, y1, x+r, y1)
		z.LineTo(x1-r, y1)
		z.CubeTo(x1-r+k, y1, x1, y1-r+k, x1, y1-r)
		z.LineTo(x1, y+r)
		z.CubeTo(x1, y+r-k, x1-r+k, y, x1-r, y)
	}
	z.ClosePath()
}

// strokeRoundRect è il contorno di spessore sw centrato sul bordo.
func strokeRoundRect(z *vector.Rasterizer, x, y, w, h, r, sw float32) {
	half := sw / 2
	roundRect(z, x-half, y-half, w+sw, h+sw, r+half, false)
	roundRect(z, x+half, y+half, w-sw, h-sw, max(r-half, 0), true)
}

func polygon(z *vector.Rasterizer, pts [][2]float32) {
	z.MoveTo(pts[0][0], pts[0][1])
	for _, p := range pts[1:] {
		z.LineTo(p[0], p[1])
	}
	z.ClosePath()
}

// strokePolygonRound è il contorno di spessore sw con giunzioni arrotondate:
// un quadrilatero per lato e un cerchio per vertice, tutti nello stesso
// verso, così le sovrapposizioni si uniscono invece di annullarsi.
func strokePolygonRound(z *vector.Rasterizer, pts [][2]float32, sw float32) {
	half := sw / 2
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		dx, dy := b[0]-a[0], b[1]-a[1]
		l := float32(math.Hypot(float64(dx), float64(dy)))
		nx, ny := -dy/l*half, dx/l*half
		quad := [][2]float32{{a[0] + nx, a[1] + ny}, {b[0] + nx, b[1] + ny}, {b[0] - nx, b[1] - ny}, {a[0] - nx, a[1] - ny}}
		if signedArea(quad) < 0 {
			quad[1], quad[3] = quad[3], quad[1]
		}
		polygon(z, quad)
		circle(z, a[0], a[1], half)
	}
}

func signedArea(pts [][2]float32) float32 {
	var s float32
	for i, a := range pts {
		b := pts[(i+1)%len(pts)]
		s += a[0]*b[1] - b[0]*a[1]
	}
	return s / 2
}

// circle traccia un cerchio in senso orario (nelle coordinate con y verso
// il basso, come roundRect non invertito).
func circle(z *vector.Rasterizer, cx, cy, r float32) {
	k := r * kappa
	z.MoveTo(cx, cy-r)
	z.CubeTo(cx+k, cy-r, cx+r, cy-k, cx+r, cy)
	z.CubeTo(cx+r, cy+k, cx+k, cy+r, cx, cy+r)
	z.CubeTo(cx-k, cy+r, cx-r, cy+k, cx-r, cy)
	z.CubeTo(cx-r, cy-k, cx-k, cy-r, cx, cy-r)
	z.ClosePath()
}
