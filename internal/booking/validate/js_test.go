package validate

import (
	"math"
	"testing"
	"time"
)

// I valori attesi sono quelli di Node 24 (TZ=Europe/Rome).

func TestJSNumber(t *testing.T) {
	nan := math.NaN()
	casi := []struct {
		in   string
		want float64
	}{
		{"", 0}, {" 8", 8}, {" 8", 8}, {"08", 8}, {"8.5", 8.5}, {"1e1", 10},
		{"0x10", 16}, {"0b11", 3}, {"0o7", 7}, {".5", 0.5}, {"5.", 5}, {"+5", 5},
		{"Infinity", math.Inf(1)}, {"-Infinity", math.Inf(-1)},
		{"abc", nan}, {"-", nan}, {"1_0", nan}, {"-0x10", nan}, {"0x", nan}, {"inf", nan},
	}
	for _, c := range casi {
		got := jsNumber(c.in)
		if math.IsNaN(c.want) != math.IsNaN(got) || (!math.IsNaN(c.want) && got != c.want) {
			t.Errorf("jsNumber(%q) = %v, atteso %v", c.in, got, c.want)
		}
	}
}

func TestParseHHmm(t *testing.T) {
	casi := []struct {
		in   string
		want float64 // -1 = NaN
	}{
		{"08:00", 480}, {"8:5", 485}, {"22:00", 1320}, {"08:00:00", 480}, {"0x9:0", 540},
		{" 12:0", 720}, {"22", -1}, {"xx:yy", -1}, {"", -1},
	}
	for _, c := range casi {
		got := parseHHmm(c.in)
		if (c.want == -1) != math.IsNaN(got) || (c.want != -1 && got != c.want) {
			t.Errorf("parseHHmm(%q) = %v, atteso %v", c.in, got, c.want)
		}
	}
}

func TestJSToFixed1(t *testing.T) {
	casi := []struct {
		in   float64
		want string
	}{
		{0.25, "0.3"}, {0.35, "0.3"}, {1.05, "1.1"}, {26.75, "26.8"}, {0, "0.0"},
		{math.Copysign(0, -1), "0.0"}, {-0.25, "-0.3"}, {10, "10.0"}, {0.05, "0.1"},
		{0.15, "0.1"}, {1e21, "1e+21"}, {123.45, "123.5"}, {2.675, "2.7"},
		{float64(161) / 60, "2.7"}, {math.NaN(), "NaN"},
	}
	for _, c := range casi {
		if got := jsToFixed1(c.in); got != c.want {
			t.Errorf("(%v).toFixed(1) = %q, atteso %q", c.in, got, c.want)
		}
	}
}

func TestJSNumString(t *testing.T) {
	casi := []struct {
		in   float64
		want string
	}{
		{1.5, "1.5"}, {2, "2"}, {0.75, "0.75"}, {1e21, "1e+21"}, {1.5e-7, "1.5e-7"},
		{0.000001, "0.000001"}, {123456789012345680000, "123456789012345680000"},
		{-1e-7, "-1e-7"}, {math.Nextafter(0.3, 1), "0.30000000000000004"}, {math.NaN(), "NaN"},
		{math.Inf(1), "Infinity"}, {math.Copysign(0, -1), "0"},
	}
	for _, c := range casi {
		if got := jsNumString(c.in); got != c.want {
			t.Errorf("String(%v) = %q, atteso %q", c.in, got, c.want)
		}
	}
	if got := jsFloatStr(nil); got != "null" {
		t.Errorf("jsFloatStr(nil) = %q", got)
	}
	if got := jsIntStr(nil); got != "null" {
		t.Errorf("jsIntStr(nil) = %q", got)
	}
}

func TestJSRound(t *testing.T) {
	casi := []struct{ in, want float64 }{
		{2.5, 3}, {-2.5, -2}, {0.49999999999999994, 0}, {90, 90}, {1.5 * 60, 90}, {0.75 * 60, 45},
	}
	for _, c := range casi {
		if got := jsRound(c.in); got != c.want {
			t.Errorf("Math.round(%v) = %v, atteso %v", c.in, got, c.want)
		}
	}
}

func TestJSONArray(t *testing.T) {
	casi := []struct {
		raw     string
		isArray bool
		hasDoc  bool // contiene "docente"
		has1    bool // contiene il numero 1
	}{
		{`["docente","admin"]`, true, true, false},
		{`[1, 2]`, true, false, true},
		{`["1"]`, true, false, false},
		{`[1.0]`, true, false, true},
		{`"docente"`, false, false, false},
		{`"[1,2]"`, false, false, false},
		{`null`, false, false, false},
		{``, false, false, false},
		{`{"a":1}`, false, false, false},
		{`[]`, true, false, false},
	}
	for _, c := range casi {
		arr, ok := jsonArray([]byte(c.raw))
		if ok != c.isArray {
			t.Errorf("jsonArray(%s): array=%v, atteso %v", c.raw, ok, c.isArray)
		}
		if got := includesString(arr, "docente"); got != c.hasDoc {
			t.Errorf("includes(%s, 'docente') = %v", c.raw, got)
		}
		if got := includesNumber(arr, 1); got != c.has1 {
			t.Errorf("includes(%s, 1) = %v", c.raw, got)
		}
	}
}

func TestMinutesDiff(t *testing.T) {
	base := time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC)
	casi := []struct {
		d    time.Duration
		want int64
	}{
		{time.Hour, 60}, {time.Hour + 59*time.Second, 60}, {-time.Hour - 59*time.Second, -60},
		{59*time.Second + 999*time.Millisecond + 999_999, 0}, {time.Minute - time.Nanosecond, 0},
	}
	for _, c := range casi {
		if got := minutesDiff(base.Add(c.d), base); got != c.want {
			t.Errorf("minutesDiff(+%v) = %d, atteso %d", c.d, got, c.want)
		}
	}
}

func TestAddDaysJS(t *testing.T) {
	casi := []struct{ in, want string }{
		// 02:30 del 27/3 → 02:30 del 28/3 non esiste: 03:30 CEST.
		{"2027-03-27T01:30:00Z", "2027-03-28T01:30:00Z"},
		// 02:30 CEST del 30/10 → 02:30 del 31/10 è doppia: la prima (CEST).
		{"2027-10-30T00:30:00Z", "2027-10-31T00:30:00Z"},
		{"2027-10-29T23:30:00Z", "2027-10-30T23:30:00Z"},
		{"2027-10-31T01:30:00Z", "2027-11-01T01:30:00Z"},
		{"2027-03-27T09:00:00Z", "2027-03-28T08:00:00Z"}, // stessa ora locale, giorno di 23 h
	}
	for _, c := range casi {
		in, _ := time.Parse(time.RFC3339, c.in)
		want, _ := time.Parse(time.RFC3339, c.want)
		if got := addDaysJS(in, 1, romeLoc); !got.Equal(want) {
			t.Errorf("dayjs(%s).add(1,'day') = %s, atteso %s", c.in, got.UTC().Format(time.RFC3339), c.want)
		}
	}
}

func TestWallTimeAmbiguaESaltata(t *testing.T) {
	ny := mustLoadLocation("America/New_York")
	casi := []struct {
		loc  *time.Location
		y    int
		mo   time.Month
		d, h int
		want string
	}{
		{romeLoc, 2027, 3, 28, 2, "2027-03-28T01:00:00Z"},  // saltata → 03:00 CEST
		{romeLoc, 2027, 10, 31, 2, "2027-10-31T00:00:00Z"}, // doppia → la prima
		{ny, 2027, 3, 14, 2, "2027-03-14T07:00:00Z"},
		{ny, 2027, 11, 7, 1, "2027-11-07T05:00:00Z"},
		{romeLoc, 2027, 1, 32, 0, "2027-01-31T23:00:00Z"}, // normalizzazione del giorno
	}
	for i, c := range casi {
		got := wallTime(c.y, c.mo, c.d, c.h, 0, 0, 0, c.loc)
		if s := got.UTC().Format(time.RFC3339); s != c.want {
			t.Errorf("caso %d: %s, atteso %s", i, s, c.want)
		}
	}
}
