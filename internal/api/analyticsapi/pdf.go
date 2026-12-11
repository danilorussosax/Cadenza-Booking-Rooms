package analyticsapi

import (
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/simplepdf"
)

// Report PDF (services/analyticsPdf.js della 1.x, con pdfkit): stessa
// pagina A4 con margine 32, stesse sezioni nello stesso ordine e con le
// stesse coordinate (intestazione con il periodo, quattro KPI, heatmap 7×24,
// trend delle ultime 8 settimane, top 10 aule e utenti affiancate, piè di
// pagina), stessi colori Tailwind. Il layout qui sotto usa le coordinate di
// pdfkit (origine in alto a sinistra, y verso il basso, testo posizionato
// dal bordo superiore della riga) e le converte per simplepdf.

var (
	pdfBgEmeraldSoft = simplepdf.Hex("#d1fae5")
	pdfBgAmberSoft   = simplepdf.Hex("#fef3c7")
	pdfBgRoseSoft    = simplepdf.Hex("#ffe4e6")
	pdfBgSkySoft     = simplepdf.Hex("#e0f2fe")
	pdfBgViolet50    = simplepdf.Hex("#f5f3ff")
	pdfEmerald       = simplepdf.Hex("#059669")
	pdfAmber         = simplepdf.Hex("#d97706")
	pdfRose          = simplepdf.Hex("#e11d48")
	pdfSky           = simplepdf.Hex("#0284c7")
	pdfViolet        = simplepdf.Hex("#9333ea")
	pdfText          = simplepdf.Hex("#0f172a")
	pdfTextMuted     = simplepdf.Hex("#64748b")
	pdfTextSubtle    = simplepdf.Hex("#94a3b8")
	pdfBorder        = simplepdf.Hex("#e2e8f0")
	pdfBorderSoft    = simplepdf.Hex("#f1f5f9")
	pdfCardBg        = simplepdf.Hex("#ffffff")
)

// heatmapScale è la scala rose-50 … rose-700 della heatmap.
var heatmapScale = [8]simplepdf.RGB{
	simplepdf.Hex("#fff1f2"), simplepdf.Hex("#ffe4e6"), simplepdf.Hex("#fecdd3"), simplepdf.Hex("#fda4af"),
	simplepdf.Hex("#fb7185"), simplepdf.Hex("#f43f5e"), simplepdf.Hex("#e11d48"), simplepdf.Hex("#be123c"),
}

// heatmapColor è heatmapColor della 1.x: 0 = vuoto, poi 7 gradini lineari.
func heatmapColor(value, maxValue int64) simplepdf.RGB {
	if maxValue == 0 || value <= 0 {
		return heatmapScale[0]
	}
	idx := int(math.Ceil(float64(value) / float64(maxValue) * 7))
	return heatmapScale[max(1, min(7, idx))]
}

const (
	pdfMargin = 32.0
	// pdfAscender è l'ascendente di Helvetica (AFM): pdfkit posiziona la
	// linea di base a y + ascendente × dimensione.
	pdfAscender = 0.718
)

// page è il documento con le coordinate di pdfkit.
type page struct{ d *simplepdf.Doc }

type textOpts struct {
	width    float64 // 0 = nessuna larghezza
	align    string  // "", "center", "right"
	ellipsis bool
}

func (p page) text(s string, x, y, size float64, f simplepdf.Font, c simplepdf.RGB, o textOpts) {
	if s == "" {
		return // pdfkit non scrive nulla per una stringa vuota
	}
	if o.width > 0 {
		if o.ellipsis {
			s = simplepdf.Ellipsis(s, size, f, o.width)
		}
		switch o.align {
		case "center":
			x += (o.width - simplepdf.TextWidth(s, size, f)) / 2
		case "right":
			x += o.width - simplepdf.TextWidth(s, size, f)
		}
	}
	p.d.Text(x, simplepdf.PageH-y-pdfAscender*size, size, f, c, s)
}

func (p page) rect(x, y, w, h float64, c simplepdf.RGB) {
	p.d.FillRect(x, simplepdf.PageH-y-h, w, h, c)
}

func (p page) roundedRect(x, y, w, h, r float64, fill simplepdf.RGB) {
	p.d.RoundedRect(x, simplepdf.PageH-y-h, w, h, r, &fill, nil, 0)
}

func (p page) circle(cx, cy, r float64, c simplepdf.RGB) {
	p.d.FillCircle(cx, simplepdf.PageH-cy, r, c)
}

// card è drawCard: rettangolo arrotondato bianco con il bordo.
func (p page) card(x, y, w, h float64) {
	fill, stroke := pdfCardBg, pdfBorder
	p.d.RoundedRect(x, simplepdf.PageH-y-h, w, h, 6, &fill, &stroke, 0.5)
}

func (p page) cardTitle(x, y float64, title, subtitle string, subtitleDY float64) {
	p.text(title, x+14, y+10, 13, simplepdf.Bold, pdfText, textOpts{})
	p.text(subtitle, x+14, y+subtitleDY, 8, simplepdf.Regular, pdfTextMuted, textOpts{})
}

func (p page) empty(x, y float64) {
	p.text("Nessuna prenotazione nel periodo.", x+14, y+50, 9, simplepdf.Oblique, pdfTextSubtle, textOpts{})
}

// num è un numero come String(n) in JavaScript.
func num(f configkit.Float) string { return configkit.JSNumberString(float64(f)) }

// renderPDF scrive il report del periodo.
func renderPDF(w io.Writer, data Analytics, rg dateRange, loc *time.Location, now time.Time) error {
	p := page{d: simplepdf.New("Statistiche di utilizzo", "Cadenza")}
	width := simplepdf.PageW
	usable := width - pdfMargin*2

	// Intestazione.
	x, y := pdfMargin, pdfMargin
	p.text("Statistiche di utilizzo", x, y, 22, simplepdf.Bold, pdfText, textOpts{})
	p.text("Cadenza — report analytics", x, y+28, 10, simplepdf.Regular, pdfTextMuted, textOpts{})
	rangeLabel := formatDDMMM(rg.From.In(loc), true) + " – " + formatDDMMM(rg.To.In(loc), true)
	pillW := simplepdf.TextWidth(rangeLabel, 9, simplepdf.Bold) + 16
	{
		px := width - pdfMargin - pillW
		tw := simplepdf.TextWidth(rangeLabel, 9, simplepdf.Regular)
		w, h := tw+12, 9.0+6
		p.roundedRect(px, y, w, h, h/2, pdfBgRoseSoft)
		p.text(rangeLabel, px+6, y+3, 9, simplepdf.Regular, pdfRose, textOpts{})
	}
	p.text("Generato il "+now.In(loc).Format("02/01/2006 15:04"), width-pdfMargin-200, y+22, 8, simplepdf.Regular, pdfTextSubtle,
		textOpts{width: 200, align: "right"})
	y += 50

	// KPI.
	{
		const gap, cardH = 8.0, 70.0
		cardW := (usable - gap*3) / 4
		s := data.Summary
		cards := []struct {
			label, value string
			bg, accent   simplepdf.RGB
		}{
			{"Confermate", fmt.Sprint(s.ConfirmedBookings), pdfBgEmeraldSoft, pdfEmerald},
			{"Auto-cancellate", fmt.Sprint(s.GhostedBookings), pdfBgAmberSoft, pdfAmber},
			{"No-show rate", num(s.NoShowRatePct) + "%", pdfBgRoseSoft, pdfRose},
			{"Totale create", fmt.Sprint(s.TotalCreated), pdfBgSkySoft, pdfSky},
		}
		for i, c := range cards {
			cx := pdfMargin + float64(i)*(cardW+gap)
			p.card(cx, y, cardW, cardH)
			p.roundedRect(cx+10, y+14, 32, 32, 6, c.bg)
			p.circle(cx+26, y+30, 6, c.accent)
			p.text(strings.ToUpper(c.label), cx+50, y+16, 7, simplepdf.Regular, pdfTextMuted, textOpts{})
			p.text(c.value, cx+50, y+30, 22, simplepdf.Bold, pdfText, textOpts{})
		}
		y += cardH + 12
	}

	// Heatmap.
	{
		const titleH, cellH, labelW = 44.0, 14.0, 36.0
		cardH := titleH + 12 + 7*cellH + 14
		p.card(pdfMargin, y, usable, cardH)
		p.cardTitle(pdfMargin, y, "Heatmap occupazione (giorni × ore)", "Tonalità intensa = più prenotazioni in quella fascia", 28)
		innerX := pdfMargin + 14 + labelW
		innerY := y + titleH + 12
		cellW := (usable - 28 - labelW) / 24
		var maxCount int64
		for _, row := range data.Heatmap {
			for _, c := range row {
				maxCount = max(maxCount, c.Count)
			}
		}
		for h := 0; h < 24; h += 3 {
			p.text(fmt.Sprintf("%02d", h), innerX+float64(h)*cellW, innerY-9, 6, simplepdf.Regular, pdfTextSubtle, textOpts{width: cellW})
		}
		for d, label := range []string{"Lun", "Mar", "Mer", "Gio", "Ven", "Sab", "Dom"} {
			p.text(label, pdfMargin+14, innerY+float64(d)*cellH+3, 7, simplepdf.Regular, pdfTextMuted, textOpts{width: labelW - 4})
			for h := range 24 {
				p.rect(innerX+float64(h)*cellW, innerY+float64(d)*cellH, cellW-0.6, cellH-0.6, heatmapColor(data.Heatmap[d][h].Count, maxCount))
			}
		}
		y += cardH + 10
	}

	// Trend.
	{
		const cardH = 110.0
		p.card(pdfMargin, y, usable, cardH)
		p.cardTitle(pdfMargin, y, "Trend ultime 8 settimane", "Ore prenotate aggregate per inizio settimana", 26)
		if len(data.Trend) == 0 {
			p.empty(pdfMargin, y)
		} else {
			innerX, innerY := pdfMargin+30, y+42
			innerW, innerH := usable-50, 50.0
			maxHours := 1.0
			for _, t := range data.Trend {
				maxHours = max(maxHours, float64(t.Hours))
			}
			stepX := 0.0
			if len(data.Trend) > 1 {
				stepX = innerW / float64(len(data.Trend)-1)
			}
			p.d.StrokeLine(innerX, simplepdf.PageH-(innerY+innerH), innerX+innerW, simplepdf.PageH-(innerY+innerH), 0.6, pdfBorderSoft)
			pts := make([]float64, 0, 2*len(data.Trend))
			for i, t := range data.Trend {
				px := innerX + float64(i)*stepX
				py := innerY + (innerH - float64(t.Hours)/maxHours*innerH)
				pts = append(pts, px, simplepdf.PageH-py)
			}
			p.d.StrokePolyline(1.5, pdfViolet, pts...)
			for i, t := range data.Trend {
				px := innerX + float64(i)*stepX
				py := innerY + (innerH - float64(t.Hours)/maxHours*innerH)
				p.circle(px, py, 2.2, pdfViolet)
				if len(data.Trend) <= 8 || i%2 == 0 {
					label := t.WeekStart
					if ws, err := time.Parse("2006-01-02", t.WeekStart); err == nil {
						label = formatDDMMM(ws, false)
					}
					p.text(label, px-14, innerY+innerH+4, 6, simplepdf.Regular, pdfTextSubtle, textOpts{width: 28, align: "center"})
				}
			}
		}
		y += cardH + 10
	}

	// Top 10 aule e utenti affiancate.
	cardW := (usable - 10) / 2
	topCardH := func(n int) float64 { return 38 + float64(max(min(10, n), 1))*16 + 10 }
	{
		p.card(pdfMargin, y, cardW, topCardH(len(data.TopRooms)))
		p.cardTitle(pdfMargin, y, "Top 10 aule", "Per ore prenotate nel periodo", 26)
		if len(data.TopRooms) == 0 {
			p.empty(pdfMargin, y)
		} else {
			maxHours := 1.0
			for _, r := range data.TopRooms {
				maxHours = max(maxHours, float64(r.Hours))
			}
			const labelW = 80.0
			barX := pdfMargin + 14 + labelW + 6
			barW := cardW - (14 + labelW + 6 + 50)
			for i, r := range data.TopRooms[:min(10, len(data.TopRooms))] {
				ry := y + 40 + float64(i)*16
				name := "—"
				if r.Name != nil {
					name = *r.Name
				}
				p.text(name, pdfMargin+14, ry+2, 8, simplepdf.Regular, pdfText, textOpts{width: labelW, ellipsis: true})
				p.rect(barX, ry+2, barW, 9, pdfBorderSoft)
				p.rect(barX, ry+2, float64(r.Hours)/maxHours*barW, 9, pdfSky)
				p.text(num(r.Hours)+" h", barX+barW+4, ry+2, 8, simplepdf.Bold, pdfText, textOpts{width: 40})
			}
		}
	}
	{
		left := pdfMargin + cardW + 10
		p.card(left, y, cardW, topCardH(len(data.TopUsers)))
		p.cardTitle(left, y, "Top 10 utenti", "Anonimo nei report condivisi — uso interno admin", 26)
		if len(data.TopUsers) == 0 {
			p.empty(left, y)
		} else {
			for i, u := range data.TopUsers[:min(10, len(data.TopUsers))] {
				uy := y + 40 + float64(i)*16
				p.circle(left+22, uy+7, 7, pdfBgViolet50)
				p.text(fmt.Sprint(i+1), left+17, uy+4, 8, simplepdf.Bold, pdfViolet, textOpts{width: 12, align: "center"})
				name := strings.TrimFunc(deref(u.LastName)+" "+deref(u.FirstName), isJSSpace)
				if name == "" {
					name = "—"
				}
				p.text(name, left+36, uy+1, 8, simplepdf.Regular, pdfText, textOpts{width: cardW - 96, ellipsis: true})
				sub := deref(u.Role)
				if m, ok := u.Matricola.(*string); ok && m != nil && *m != "" {
					sub = *m + " · " + sub
				}
				p.text(sub, left+36, uy+9, 6, simplepdf.Regular, pdfTextMuted, textOpts{width: cardW - 96, ellipsis: true})
				p.text(num(u.Hours)+" h", left+cardW-60, uy+4, 8, simplepdf.Bold, pdfText, textOpts{width: 50, align: "right"})
			}
		}
	}

	// Piè di pagina.
	p.text("Documento generato automaticamente da Cadenza — uso interno.", pdfMargin, simplepdf.PageH-pdfMargin-14, 7,
		simplepdf.Regular, pdfTextSubtle, textOpts{width: usable, align: "center"})

	_, err := w.Write(p.d.Bytes())
	return err
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
