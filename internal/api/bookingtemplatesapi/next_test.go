package bookingtemplatesapi

import (
	"testing"
	"time"
)

func TestNextOccurrence(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	// Giovedì 10 dicembre 2026, 11:00 a Roma.
	from := time.Date(2026, 12, 10, 11, 0, 0, 0, rome)
	casi := []struct {
		dow, start, dur int32
		want            string
	}{
		{4, 12 * 60, 60, "2026-12-10T12:00:00+01:00"}, // oggi, più tardi
		{4, 11 * 60, 60, "2026-12-17T11:00:00+01:00"}, // oggi, adesso: la settimana dopo
		{4, 9 * 60, 30, "2026-12-17T09:00:00+01:00"},  // oggi, già passato
		{5, 8*60 + 30, 90, "2026-12-11T08:30:00+01:00"},
		{3, 0, 15, "2026-12-16T00:00:00+01:00"},
	}
	for _, c := range casi {
		s, e := NextOccurrence(c.dow, c.start, c.dur, from, rome)
		if s.Format(time.RFC3339) != c.want || e.Sub(s) != time.Duration(c.dur)*time.Minute {
			t.Errorf("giorno %d alle %d: %s–%s, atteso %s", c.dow, c.start, s.Format(time.RFC3339), e.Format(time.RFC3339), c.want)
		}
	}
	// Attraverso il cambio dell'ora: domenica 28 marzo 2027 → domenica 4 aprile.
	s, _ := NextOccurrence(0, 10*60, 60, time.Date(2027, 3, 28, 11, 0, 0, 0, rome), rome)
	if s.Format(time.RFC3339) != "2027-04-04T10:00:00+02:00" {
		t.Errorf("cambio dell'ora: %s", s.Format(time.RFC3339))
	}
}
