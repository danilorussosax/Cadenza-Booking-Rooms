package bookingsapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseISO(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Skip("tzdata assente")
	}
	ok := map[string]time.Time{
		"2026-12-10T08:30:00.000Z":  time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC),
		"2026-12-10T08:30:00Z":      time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC),
		"2026-12-10T09:30:00+01:00": time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC),
		"2026-12-10T09:30+0100":     time.Date(2026, 12, 10, 8, 30, 0, 0, time.UTC),
		"2026-12-10 09:30:15.5":     time.Date(2026, 12, 10, 9, 30, 15, 500_000_000, rome),
		"20261210T093000Z":          time.Date(2026, 12, 10, 9, 30, 0, 0, time.UTC),
		"2026-12-10":                time.Date(2026, 12, 10, 0, 0, 0, 0, rome),
		"2026-12":                   time.Date(2026, 12, 1, 0, 0, 0, 0, rome),
		"2026":                      time.Date(2026, 1, 1, 0, 0, 0, 0, rome),
		"2026-12-10T24:00:00Z":      time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
	}
	for s, want := range ok {
		got, valid := parseISO(s, rome)
		if !valid || !got.Equal(want) {
			t.Errorf("%q: %v %v, atteso %v", s, got, valid, want)
		}
	}
	for _, s := range []string{"", "domani", "2026-13-01", "2026-12-10T25:00Z", "202612", "2026-12-10T08:30:00.Z",
		"2026-12-10T08:30:00+25:00", "2026-1210", "2026-W50", "12/10/2026", "2026-12-10T08:30:00Zx"} {
		if _, valid := parseISO(s, rome); valid {
			t.Errorf("%q: atteso non valido", s)
		}
	}
}

func TestJSNumber(t *testing.T) {
	cases := map[string]struct {
		n  float64
		ok bool
	}{
		`null`: {0, true}, `true`: {1, true}, `false`: {0, true}, `12`: {12, true}, `"  12 "`: {12, true},
		`""`: {0, true}, `"+5"`: {5, true}, `"0x10"`: {16, true}, `"12abc"`: {0, false}, `[]`: {0, true},
		`[7]`: {7, true}, `[1,2]`: {0, false}, `{}`: {0, false}, `"1e3"`: {1000, true},
	}
	for raw, want := range cases {
		n, ok := jsNumber(json.RawMessage(raw))
		if ok != want.ok || (ok && n != want.n) {
			t.Errorf("Number(%s) = %v %v, atteso %v %v", raw, n, ok, want.n, want.ok)
		}
	}
	if _, ok := jsInteger(json.RawMessage(`1.5`)); ok {
		t.Error("1.5 non è intero")
	}
}

func TestIsInt(t *testing.T) {
	for s, want := range map[string]bool{"1": true, "+1": true, "-3": true, "0": true, "007": false, "1.0": false, "": false, "a": false, "+": false} {
		if isInt(s) != want {
			t.Errorf("isInt(%q) != %v", s, want)
		}
	}
}

func TestValidateFieldArray(t *testing.T) {
	b := body{"roomId": json.RawMessage(`[1,"x"]`), "type": json.RawMessage(`null`)}
	errs := validateField(b, "roomId", required, isInt)
	if len(errs) != 1 || string(errs[0].Value) != `"x"` {
		t.Fatalf("array: %+v", errs)
	}
	if errs := validateField(b, "type", optional, isIn("prova")); len(errs) != 1 {
		t.Fatal("optional() non salta null")
	}
	if errs := validateField(b, "type", optionalNull, isIn("prova")); len(errs) != 0 {
		t.Fatal("optional({nullable:true}) salta null")
	}
}

func TestTruncateUTF16(t *testing.T) {
	if got := truncateUTF16("ab😀c", 3); got != "ab" {
		t.Fatalf("%q", got)
	}
	if got := truncateUTF16("abc", 255); got != "abc" {
		t.Fatalf("%q", got)
	}
}
