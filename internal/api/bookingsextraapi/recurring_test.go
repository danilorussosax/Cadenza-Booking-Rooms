package bookingsextraapi

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

var testRome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

func TestExpandDates(t *testing.T) {
	d := func(s string) civil { p, _ := time.Parse("2006-01-02", s); return civilOf(p) }
	cases := []struct {
		name string
		rl   rule
		want []string
	}{
		{"giornaliera ogni 2 giorni con esclusione",
			rule{Frequency: "daily", Interval: 2, StartDate: d("2027-03-01"), EndDate: d("2027-03-09"), ExcludeDates: []string{"2027-03-05"}},
			[]string{"2027-03-01", "2027-03-03", "2027-03-07", "2027-03-09"}},
		{"settimanale lunedì e mercoledì, ogni 2 settimane, inizio di martedì",
			rule{Frequency: "weekly", Interval: 2, ByWeekday: []string{"MO", "WE"}, StartDate: d("2027-03-02"), EndDate: d("2027-03-31")},
			[]string{"2027-03-03", "2027-03-15", "2027-03-17", "2027-03-29", "2027-03-31"}},
		// Settimana dal lunedì (locale 'it' della 1.x): la domenica d'inizio
		// chiude la prima settimana, la successiva valida è quella del 18.
		{"settimanale ogni 2 settimane, inizio di domenica",
			rule{Frequency: "weekly", Interval: 2, ByWeekday: []string{"MO", "WE"}, StartDate: d("2027-01-10"), EndDate: d("2027-01-30")},
			[]string{"2027-01-18", "2027-01-20"}},
	}
	for _, c := range cases {
		if got := expandDates(c.rl); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, atteso %v", c.name, got, c.want)
		}
	}
	long := rule{Frequency: "daily", Interval: 1, StartDate: d("2027-01-01"), EndDate: d("2027-12-31")}
	if n := len(expandDates(long)); n != maxOccurrences {
		t.Errorf("tetto: %d occorrenze", n)
	}
}

func TestExpandOccurrencesCambioOra(t *testing.T) {
	// Lezione delle 10 locali: prima e dopo il cambio d'ora di fine marzo
	// l'istante UTC cambia, l'ora locale no.
	rl := rule{Frequency: "weekly", Interval: 1, ByWeekday: []string{"FR"},
		StartDate: civil{2027, 3, 19}, EndDate: civil{2027, 4, 2}}
	occ, err := expandOccurrences(rl, configkit.JSON("2027-03-19T09:00:00.000Z"), configkit.JSON("2027-03-19T10:30:00.000Z"), testRome, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2027-03-19T09:00:00Z", "2027-03-26T09:00:00Z", "2027-04-02T08:00:00Z"}
	for i, o := range occ {
		if got := o.Start.UTC().Format(time.RFC3339); got != want[i] {
			t.Errorf("occorrenza %d: %s, attesa %s", i, got, want[i])
		}
		if o.End.Sub(o.Start) != 90*time.Minute {
			t.Errorf("durata %v", o.End.Sub(o.Start))
		}
	}
	// A cavallo della mezzanotte la fine è il giorno dopo.
	occ, _ = expandOccurrences(rl, configkit.JSON("2027-03-19T22:30:00.000Z"), configkit.JSON("2027-03-19T23:30:00.000Z"), testRome, time.Now())
	if occ[0].End.Sub(occ[0].Start) != time.Hour {
		t.Errorf("mezzanotte: %v → %v", occ[0].Start, occ[0].End)
	}
}

func TestDayjsParse(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{`"2027-03-01"`, "2027-02-28T23:00:00Z", true},
		{`"2027-03-01T10:00"`, "2027-03-01T09:00:00Z", true},
		{`"2027-03-01T10:00:00Z"`, "2027-03-01T10:00:00Z", true},
		{`"2027-03-01T10:00:00+02:00"`, "2027-03-01T08:00:00Z", true},
		{`"2027/03/01"`, "2027-02-28T23:00:00Z", true},
		{`1000`, "1970-01-01T00:00:01Z", true},
		{`null`, "", false},
		{`"domani"`, "", false},
		{`{}`, "", false},
	}
	for _, c := range cases {
		got, ok := dayjsParse(json.RawMessage(c.in), testRome, now)
		if ok != c.ok || (ok && got.UTC().Format(time.RFC3339) != c.want) {
			t.Errorf("dayjsParse(%s) = %v %v, atteso %s %v", c.in, got.UTC(), ok, c.want, c.ok)
		}
	}
	if d := dayjsDiffDays(time.Date(2027, 3, 29, 0, 0, 0, 0, testRome), time.Date(2027, 3, 27, 0, 0, 0, 0, testRome), testRome); d != 2 {
		t.Errorf("diff sul cambio d'ora: %d", d)
	}
}
