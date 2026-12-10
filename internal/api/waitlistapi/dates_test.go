package waitlistapi

import (
	"encoding/json"
	"testing"
	"time"
)

func TestJSDate(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	casi := []struct {
		in   string
		want string // "" = Invalid Date
	}{
		{`"2026-12-11T13:00:00.000Z"`, "2026-12-11T13:00:00Z"},
		{`"2026-12-11T14:00"`, "2026-12-11T13:00:00Z"},
		{`"2026-12-11 14:00:30"`, "2026-12-11T13:00:30Z"},
		{`"2026-12-11T14:00:00+02:00"`, "2026-12-11T12:00:00Z"},
		{`"2026-12-11"`, "2026-12-11T00:00:00Z"},
		{`"2026-02-30"`, ""},
		{`"domani"`, ""},
		{`1765458000000`, "2025-12-11T13:00:00Z"},
		{`true`, ""},
		{`{}`, ""},
	}
	for _, c := range casi {
		got, ok := jsDate(json.RawMessage(c.in), rome)
		if c.want == "" {
			if ok {
				t.Errorf("%s: atteso Invalid Date, ottenuto %v", c.in, got)
			}
			continue
		}
		if !ok || got.UTC().Format(time.RFC3339) != c.want {
			t.Errorf("%s: %v %v, atteso %s", c.in, got.UTC(), ok, c.want)
		}
	}
}
