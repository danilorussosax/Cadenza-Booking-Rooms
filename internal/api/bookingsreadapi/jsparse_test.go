package bookingsreadapi

import (
	"math"
	"testing"
	"time"
)

// I valori attesi vengono da Node 24 (V8) con TZ=Europe/Rome.

func TestParseJSDate(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	casi := []struct {
		in   string
		want string // "" = Invalid Date
	}{
		{"2026-01-01T10:00:00.000Z", "2026-01-01T10:00:00Z"},
		{"2026-02-30", "2026-03-02T00:00:00Z"},
		{"2026-04-31", "2026-05-01T00:00:00Z"},
		{"2026-01-01T10:00", "2026-01-01T09:00:00Z"},
		{"2026-01-01 10:00", "2026-01-01T09:00:00Z"},
		{"2026-07-01T10:00", "2026-07-01T08:00:00Z"},
		{"2026-01-01T10:00:00.123456Z", "2026-01-01T10:00:00.123Z"},
		{"+002026-01-01", "2026-01-01T00:00:00Z"},
		{"2026", "2026-01-01T00:00:00Z"},
		{"2026-01", "2026-01-01T00:00:00Z"},
		{"2026-01-01T24:00:00Z", "2026-01-02T00:00:00Z"},
		{"2026-01-01T10:00Z", "2026-01-01T10:00:00Z"},
		{"2026-01-01t10:00z", "2026-01-01T10:00:00Z"},
		{"2026-01-01T10:00+0100", "2026-01-01T09:00:00Z"},
		{"2026-01-01T10:00:00-02:30", "2026-01-01T12:30:00Z"},
		{"20260101", ""},
		{"2026-01-01T24:00:01Z", ""},
		{"2026-13-01", ""},
		{"2026-00-10", ""},
		{"2026-01-00", ""},
		{"2026-01-01T10:00+01", ""},
		{"2026-01-01T10:00:00.Z", ""},
		{"2026-01-01T10Z", ""},
		{"2026-01-01T10:00:60Z", ""},
		{"2026-01-01T10:60Z", ""},
		{"-000000-01-01", ""},
		{"+275761-01-01", ""},
		{"abc", ""},
		{"", ""},
	}
	for _, c := range casi {
		got, ok := parseJSDate(c.in, rome)
		switch {
		case c.want == "" && ok:
			t.Errorf("parseJSDate(%q) = %v, attesa data non valida", c.in, got)
		case c.want != "" && !ok:
			t.Errorf("parseJSDate(%q) non valida, atteso %s", c.in, c.want)
		case c.want != "":
			want, _ := time.Parse(time.RFC3339Nano, c.want)
			if !got.Equal(want) {
				t.Errorf("parseJSDate(%q) = %v, atteso %v", c.in, got.UTC(), want)
			}
		}
	}
}

func TestToInstant(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	casi := map[string]string{
		"2026-03-10":              "2026-03-09T23:00:00Z",
		" 2026-03-10 ":            "2026-03-09T23:00:00Z",
		"2026-07-10":              "2026-07-09T22:00:00Z",
		"2026-02-30":              "2026-03-01T23:00:00Z", // scivola come Date.UTC
		"2026-13-01":              "2026-12-31T23:00:00Z",
		"2026-03-10T08:30":        "2026-03-10T07:30:00Z",
		"2026-03-10 08:30:15.999": "2026-03-10T07:30:15Z",
		"2026-03-10T08:30:00Z":    "2026-03-10T08:30:00Z",
		"2026-00-10":              "2025-12-09T23:00:00Z",
		"2026-03-00":              "2026-02-27T23:00:00Z",
		"2026-03-10T25:00":        "2026-03-11T00:00:00Z",
	}
	for in, want := range casi {
		got, ok := toInstant(in, rome)
		w, _ := time.Parse(time.RFC3339, want)
		if !ok || !got.Equal(w) {
			t.Errorf("toInstant(%q) = %v %v, atteso %v", in, got.UTC(), ok, w)
		}
	}
	if _, ok := toInstant("domani", rome); ok {
		t.Error("toInstant(domani) valida")
	}
}

func TestNumeriComeJavaScript(t *testing.T) {
	numberCasi := map[string]float64{
		" 5 ": 5, "0x10": 16, "1e2": 100, "5.0": 5, "5.5": 5.5, "": 0, "+5": 5, "-5": -5,
		"0b11": 3, "0o7": 7, "0X1F": 31, " 5": 5, "5.": 5, ".5": 0.5,
	}
	for in, want := range numberCasi {
		if got := jsNumberOf(in); got != want {
			t.Errorf("Number(%q) = %v, atteso %v", in, got, want)
		}
	}
	for _, in := range []string{"1_0", "-0x10", "abc", "0x", "0xZ", "1e", "5 5"} {
		if got := jsNumberOf(in); !math.IsNaN(got) {
			t.Errorf("Number(%q) = %v, atteso NaN", in, got)
		}
	}
	if !math.IsInf(jsNumberOf("Infinity"), 1) || !math.IsInf(jsNumberOf("-Infinity"), -1) {
		t.Error("Number(Infinity)")
	}

	intCasi := map[string]int64{" 12abc": 12, "1e3": 1, "-3": -3, "0x10": 0, "+7": 7, " 9": 9}
	for in, want := range intCasi {
		if got, ok := jsParseInt(in); !ok || got != want {
			t.Errorf("parseInt(%q) = %v %v, atteso %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"abc", ".5", "", "-"} {
		if _, ok := jsParseInt(in); ok {
			t.Errorf("parseInt(%q) valido, atteso NaN", in)
		}
	}
	if got, _ := jsParseInt("99999999999999999999999"); got != math.MaxInt64 {
		t.Errorf("parseInt oltre int64 = %d", got)
	}

	floatCasi := map[string]float64{" 12abc": 12, "1e3": 1000, ".5": 0.5, "-.5e1x": -5, "+7": 7}
	for in, want := range floatCasi {
		if got := jsParseFloat(in); got != want {
			t.Errorf("parseFloat(%q) = %v, atteso %v", in, got, want)
		}
	}
	if !math.IsInf(jsParseFloat("1e400"), 1) || !math.IsNaN(jsParseFloat("abc")) {
		t.Error("parseFloat(1e400 / abc)")
	}
}

func TestParsePagination(t *testing.T) {
	casi := []struct {
		limit, offset []string
		wantL, wantO  int
	}{
		{nil, nil, 100, 0},
		{[]string{"5"}, []string{"10"}, 5, 10},
		{[]string{"0"}, nil, 100, 0},
		{[]string{"-3"}, []string{"-1"}, 100, 0},
		{[]string{"0.5"}, nil, 100, 0},
		{[]string{"2.7"}, nil, 2, 0},
		{[]string{"9999"}, []string{"999999"}, 500, 100000},
		{[]string{"abc"}, []string{"abc"}, 100, 0},
		{[]string{"Infinity"}, nil, 100, 0},
		{[]string{"1e2"}, []string{"1e3"}, 100, 1},
		{[]string{"5", "6"}, []string{"7", "8"}, 100, 7},
		{[]string{""}, []string{""}, 100, 0},
		{[]string{"20abc"}, []string{" 3x"}, 20, 3},
	}
	for _, c := range casi {
		l, o := parsePagination(c.limit, c.offset)
		if l != c.wantL || o != c.wantO {
			t.Errorf("parsePagination(%q, %q) = %d, %d; attesi %d, %d", c.limit, c.offset, l, o, c.wantL, c.wantO)
		}
	}
}

func TestParseBookingID(t *testing.T) {
	ok := map[string]int32{"5": 5, " 7 ": 7, "0x10": 16, "1e2": 100, "5.0": 5, "2147483647": 2147483647}
	for in, want := range ok {
		if got, valid := parseBookingID(in); !valid || got != want {
			t.Errorf("parseBookingID(%q) = %d %v, atteso %d", in, got, valid, want)
		}
	}
	for _, in := range []string{"0", "-1", "5.5", "abc", "", "Infinity", "2147483648", "1e20", "pending"} {
		if _, valid := parseBookingID(in); valid {
			t.Errorf("parseBookingID(%q) valido", in)
		}
	}
}

func TestOreEArrotondamenti(t *testing.T) {
	if got := round1(90); got != 1.5 {
		t.Errorf("round1(90) = %v", got)
	}
	if got := round1(3); got != 0.1 { // Math.round(0.5) = 1
		t.Errorf("round1(3) = %v", got)
	}
	if got := round1(-3); got != 0 { // Math.round(-0.5) = -0
		t.Errorf("round1(-3) = %v", got)
	}
	if got := remaining(4, 5.5); got != 0 {
		t.Errorf("remaining(4, 5.5) = %v", got)
	}
	if got := remaining(10, 0.3); got != 9.7 {
		t.Errorf("remaining(10, 0.3) = %v", got)
	}
	if jsRound(0.49999999999999994) != 0 || jsRound(-2.5) != -2 || jsRound(2.5) != 3 {
		t.Error("jsRound diverso da Math.round")
	}
	b, _ := jsNumber(math.Copysign(0, -1)).MarshalJSON()
	if string(b) != "0" {
		t.Errorf("-0 serializzato %s", b)
	}
}

func TestSettimanaEGiornoIstituzionali(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	// Domenica 29 marzo 2026, giorno del cambio d'ora, alle 00:30 UTC (01:30 a Roma).
	now := time.Date(2026, 3, 29, 0, 30, 0, 0, time.UTC)
	if got := startOfISOWeek(now, rome); !got.Equal(time.Date(2026, 3, 22, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("inizio settimana %v", got.UTC())
	}
	if got := endOfISOWeek(now, rome); !got.Equal(time.Date(2026, 3, 29, 21, 59, 59, 999e6, time.UTC)) {
		t.Errorf("fine settimana %v", got.UTC())
	}
	if got := startOfDay(now, rome); !got.Equal(time.Date(2026, 3, 28, 23, 0, 0, 0, time.UTC)) {
		t.Errorf("inizio giorno %v", got.UTC())
	}
	// Domenica 25 ottobre 2026, ritorno all'ora solare.
	autumn := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	if got := startOfISOWeek(autumn, rome); !got.Equal(time.Date(2026, 10, 18, 22, 0, 0, 0, time.UTC)) {
		t.Errorf("inizio settimana d'autunno %v", got.UTC())
	}
	if got := endOfISOWeek(autumn, rome); !got.Equal(time.Date(2026, 10, 25, 22, 59, 59, 999e6, time.UTC)) {
		t.Errorf("fine settimana d'autunno %v", got.UTC())
	}
	if got := todayISO(time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC), rome); got != "2026-03-10" {
		t.Errorf("todayISO = %s", got)
	}
}
