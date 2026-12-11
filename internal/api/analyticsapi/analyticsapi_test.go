package analyticsapi

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/simplepdf"
)

func TestParseRange(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 11, 9, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		q, from, to string
	}{
		{"", "2026-11-10T23:00:00.000Z", "2026-12-11T22:59:59.999Z"},
		{"dateTo=2026-03-31", "2026-02-28T23:00:00.000Z", "2026-03-31T21:59:59.999Z"},
		{"dateFrom=2020-01-01&dateTo=2026-03-31", "2025-03-29T23:00:00.000Z", "2026-03-31T21:59:59.999Z"},
		{"dateFrom=2026-03-01T23:30%2B00:00&dateTo=2026-03-02", "2026-03-01T23:00:00.000Z", "2026-03-02T22:59:59.999Z"},
		{"dateFrom=2026-04-01&dateTo=2026-03-31", "", ""},
		{"dateFrom=x", "", ""},
		{"dateTo=a&dateTo=b", "", ""},
	} {
		q, _ := url.ParseQuery(c.q)
		rg, ok := parseRange(q, rome, now)
		if c.from == "" {
			if ok {
				t.Errorf("%q: valido, atteso errore (%v)", c.q, rg)
			}
			continue
		}
		if !ok || isoString(rg.From) != c.from || isoString(rg.To) != c.to {
			t.Errorf("%q: %v %s %s, atteso %s %s", c.q, ok, isoString(rg.From), isoString(rg.To), c.from, c.to)
		}
	}
}

func TestIsoStringENumeri(t *testing.T) {
	if got := isoString(time.Date(12000, 1, 2, 3, 4, 5, 6e6, time.UTC)); got != "+012000-01-02T03:04:05.006Z" {
		t.Errorf("anno esteso: %s", got)
	}
	for m, want := range map[float64]float64{153: 2.6, 123: 2.1, 51: 0.9, 25.5: 0.4, 0: 0} {
		if got := minutesToHours(m); got != want {
			t.Errorf("minutesToHours(%v) = %v, atteso %v", m, got, want)
		}
	}
	if got := noShowRatePct(2, 12); got != 16.7 {
		t.Errorf("noShowRatePct = %v", got)
	}
	if got := noShowRatePct(1, 0); got != 0 {
		t.Errorf("noShowRatePct senza prenotazioni = %v", got)
	}
}

func TestHeatmapColor(t *testing.T) {
	for _, c := range []struct {
		v, maxV int64
		idx     int
	}{{0, 5, 0}, {1, 0, 0}, {1, 100, 1}, {5, 5, 7}, {3, 7, 3}, {4, 7, 4}} {
		if got := heatmapColor(c.v, c.maxV); got != heatmapScale[c.idx] {
			t.Errorf("heatmapColor(%d, %d) = %v, atteso il gradino %d", c.v, c.maxV, got, c.idx)
		}
	}
}

func TestCSVRecord(t *testing.T) {
	var b strings.Builder
	writeCSVRecord(&b, []string{"1", "", "a,b", `x"y`, "riga\nnuova", "semplice"})
	if want := "1,,\"a,b\",\"x\"\"y\",\"riga\nnuova\",semplice\n"; b.String() != want {
		t.Errorf("%q, atteso %q", b.String(), want)
	}
}

// TestRenderPDF: senza dati, con i messaggi «nessuna prenotazione» in
// obliquo, e un nome lungo accorciato con i puntini.
func TestRenderPDF(t *testing.T) {
	loc := time.UTC
	rg := dateRange{From: time.Date(2026, 3, 1, 0, 0, 0, 0, loc), To: time.Date(2026, 3, 31, 23, 59, 59, 0, loc)}
	var buf bytes.Buffer
	data := Analytics{TopRooms: []TopRoom{}, TopUsers: []TopUser{}, Trend: []TrendWeek{}}
	if err := renderPDF(&buf, data, rg, loc, rg.To); err != nil {
		t.Fatal(err)
	}
	pdf := buf.Bytes()
	for _, want := range []string{"Nessuna prenotazione nel periodo.", "01 mar 2026 – 31 mar 2026", "Generato il 31/03/2026 23:59", "0%"} {
		if !bytes.Contains(pdf, []byte(simplepdf.Escape(want))) {
			t.Errorf("PDF senza %q", want)
		}
	}
	if !bytes.Contains(pdf, []byte("/Helvetica-Oblique")) {
		t.Error("manca il font obliquo")
	}

	long := "Auditorium della sede centrale con un nome lunghissimo"
	data.TopRooms = []TopRoom{{RoomID: 1, Name: &long, Hours: 2}}
	buf.Reset()
	if err := renderPDF(&buf, data, rg, loc, rg.To); err != nil {
		t.Fatal(err)
	}
	short := simplepdf.Ellipsis(long, 8, simplepdf.Regular, 80)
	if !strings.HasSuffix(short, "…") || !bytes.Contains(buf.Bytes(), []byte(simplepdf.Escape(short))) {
		t.Errorf("nome non accorciato: %q", short)
	}
}
