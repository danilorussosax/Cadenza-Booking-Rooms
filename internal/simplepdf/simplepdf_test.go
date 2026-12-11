package simplepdf

import (
	"bytes"
	"regexp"
	"strconv"
	"testing"
)

func TestHexEscapeWidth(t *testing.T) {
	if got := Hex("#ff8000"); got != (RGB{1, 128.0 / 255, 0}) {
		t.Errorf("Hex: %v", got)
	}
	if got := Hex("zz"); got != (RGB{}) {
		t.Errorf("Hex non valido: %v", got)
	}
	if got := Escape("a(b)\\ à – € ✓"); got != `a\(b\)\\ \340 \226 \200 ?` {
		t.Errorf("Escape: %q", got)
	}
	if w := TextWidth("Aà", 10, Oblique); w != TextWidth("Aa", 10, Regular) {
		t.Errorf("larghezze obliquo/normale: %v", w)
	}
	if got := Ellipsis("corto", 8, Regular, 100); got != "corto" {
		t.Errorf("Ellipsis: %q", got)
	}
	if got := Ellipsis("un testo decisamente troppo lungo", 8, Regular, 40); TextWidth(got, 8, Regular) > 40 || got[len(got)-3:] != "…" {
		t.Errorf("Ellipsis lungo: %q", got)
	}
}

// TestBytes: xref coerente; il font obliquo è in coda e solo se usato.
func TestBytes(t *testing.T) {
	for _, oblique := range []bool{false, true} {
		d := New("Titolo", "Autore")
		d.Text(10, 10, 12, Bold, RGB{}, "uno")
		d.NewPage()
		fill, stroke := Hex("#ffffff"), Hex("#000000")
		d.RoundedRect(10, 10, 100, 50, 6, &fill, &stroke, 0.5)
		d.FillCircle(50, 50, 5, stroke)
		d.FillRect(1, 1, 2, 2, stroke)
		d.StrokePolyline(1, stroke, 0, 0, 10, 10, 20, 0)
		if oblique {
			d.Text(10, 30, 9, Oblique, RGB{}, "due")
		}
		pdf := d.Bytes()
		if got := bytes.Contains(pdf, []byte("/Helvetica-Oblique")); got != oblique {
			t.Errorf("obliquo %v: presente %v", oblique, got)
		}
		m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(pdf)
		off, _ := strconv.Atoi(string(m[1]))
		entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(pdf[off:], -1)
		want := 9
		if oblique {
			want = 10
		}
		if len(entries) != want {
			t.Fatalf("%d oggetti, attesi %d", len(entries), want)
		}
		for i, e := range entries {
			pos, _ := strconv.Atoi(string(e[1]))
			if !bytes.HasPrefix(pdf[pos:], []byte(strconv.Itoa(i+1)+" 0 obj")) {
				t.Errorf("xref %d non punta all'oggetto", i+1)
			}
		}
	}
}
