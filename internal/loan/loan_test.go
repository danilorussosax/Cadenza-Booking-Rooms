package loan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseDate(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	casi := []struct {
		in   string
		want string // istante UTC, "" = non valida
	}{
		{"2026-12-10", "2026-12-09T23:00:00Z"},
		{"20261210", "2026-12-09T23:00:00Z"},
		{"2026-12", "2026-11-30T23:00:00Z"},
		{"2026", "2025-12-31T23:00:00Z"},
		{"2026-07-10T10:30", "2026-07-10T08:30:00Z"},
		{"2026-07-10 10:30:15.123", "2026-07-10T08:30:15Z"},
		{"2026-07-10T1030", "2026-07-10T08:30:00Z"},
		{"2026-07-10T10:30:00Z", "2026-07-10T10:30:00Z"},
		{"2026-07-10T10:30:00+01:00", "2026-07-10T09:30:00Z"},
		{"2026-07-10T10:30-0130", "2026-07-10T12:00:00Z"},
		{"2026-07-10T24:00", "2026-07-10T22:00:00Z"},
		{"2026-02-31", "2026-03-02T23:00:00Z"}, // slitta come new Date
		{"2026-07-10T", "2026-07-09T22:00:00Z"},
		{"2026-13-01", ""},
		{"2026-W50-1", ""},
		{"2026-344", ""},
		{"202612", ""},
		{"2026-12-10T25:00", ""},
		{"domani", ""},
		{"", ""},
		{"2026-12-10T10:30:00+", ""},
	}
	for _, c := range casi {
		got, ok := ParseDate(c.in, rome)
		if c.want == "" {
			if ok || IsISO8601(c.in) {
				t.Errorf("%q: accettata (%v)", c.in, got)
			}
			continue
		}
		if !ok || !IsISO8601(c.in) {
			t.Errorf("%q: rifiutata", c.in)
			continue
		}
		if s := got.UTC().Format(time.RFC3339); s != c.want {
			t.Errorf("%q: %s, atteso %s", c.in, s, c.want)
		}
	}
}

func TestDaysBetweenEScadenza(t *testing.T) {
	d := func(s string) time.Time { v, _ := time.Parse("2006-01-02", s); return v }
	for _, c := range []struct {
		from, to string
		want     int
	}{
		{"2026-04-27", "2026-04-27", 1},
		{"2026-03-28", "2026-03-30", 3}, // cambio dell'ora
		{"2026-12-30", "2027-01-02", 4},
		{"2026-05-02", "2026-05-01", 1},
	} {
		if got := DaysBetween(d(c.from), d(c.to)); got != c.want {
			t.Errorf("DaysBetween(%s, %s) = %d, atteso %d", c.from, c.to, got, c.want)
		}
	}
	today := d("2026-12-10")
	if !IsOverdue(StatusActive, d("2026-12-09"), today) || IsOverdue(StatusActive, d("2026-12-10"), today) ||
		IsOverdue(StatusRequested, d("2026-12-01"), today) {
		t.Error("IsOverdue")
	}
	if got := DisplayStatus(StatusActive, d("2026-12-01"), today); got != StatusOverdue {
		t.Errorf("DisplayStatus = %q", got)
	}
	if got := durationLabel(d("2026-12-10"), d("2026-12-10")); got != "1 giorno" {
		t.Errorf("durationLabel = %q", got)
	}
	if got := DateLong(d("2026-12-15")); got != "martedì 15 dicembre 2026" {
		t.Errorf("DateLong = %q", got)
	}
}

func TestCourseIDs(t *testing.T) {
	got := CourseIDs([]byte(`[1, "2", 3.5, null, -4]`))
	want := []float64{1, 3.5, -4}
	if len(got) != len(want) {
		t.Fatalf("CourseIDs = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("CourseIDs = %v, atteso %v", got, want)
		}
	}
	if CourseIDs([]byte(`{"a":1}`)) != nil || CourseIDs(nil) != nil {
		t.Error("una lista non valida vale lista vuota")
	}
}

// TestModelliComeLa1x confronta i modelli predefiniti con quelli della 1.x,
// generati da Node in internal/api/mailadminapi/defaults_1x.json.
func TestModelliComeLa1x(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "api", "mailadminapi", "defaults_1x.json"))
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Defaults map[string]struct {
			Subject  string `json:"subject"`
			BodyHTML string `json:"bodyHtml"`
		} `json:"defaults"`
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	for kind, tpl := range LoanTemplates {
		want, ok := golden.Defaults[kind]
		if !ok {
			t.Errorf("%s: assente nella 1.x", kind)
			continue
		}
		if tpl.Subject != want.Subject {
			t.Errorf("%s: oggetto %q, 1.x %q", kind, tpl.Subject, want.Subject)
		}
		if tpl.BodyHTML != want.BodyHTML {
			t.Errorf("%s: corpo diverso dalla 1.x", kind)
		}
	}
	for kind := range golden.Defaults {
		if len(kind) > 5 && kind[:5] == "loan_" {
			if _, ok := LoanTemplates[kind]; !ok {
				t.Errorf("%s: modello della 1.x mancante", kind)
			}
		}
	}
}
