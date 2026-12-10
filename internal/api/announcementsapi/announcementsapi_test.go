package announcementsapi

import (
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

func TestNormalizeAudience(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{`null`, `{"kind":"all"}`},
		{``, `{"kind":"all"}`},
		{`"all"`, `{"kind":"all"}`},
		{`[1]`, `{"kind":"all"}`},
		{`{"kind":"role","value":"docente"}`, `{"kind":"role","value":"docente"}`},
		{`{"kind":"role","value":"bidello"}`, `{"kind":"all"}`},
		{`{"kind":"course","value":"3"}`, `{"kind":"course","value":3}`},
		{`{"kind":"course","value":true}`, `{"kind":"course","value":1}`},
		{`{"kind":"course","value":[7]}`, `{"kind":"course","value":7}`},
		{`{"kind":"building","value":2.5}`, `{"kind":"all"}`},
		{`{"kind":"building","value":0}`, `{"kind":"all"}`},
		{`{"kind":"building"}`, `{"kind":"all"}`},
		{`{"kind":"altro","value":1}`, `{"kind":"all"}`},
	}
	for _, c := range cases {
		if got := string(NormalizeAudience(json.RawMessage(c.in)).JSON()); got != c.want {
			t.Errorf("%s: %s, atteso %s", c.in, got, c.want)
		}
	}
}

func TestAudienceMatches(t *testing.T) {
	course := int64(3)
	stud := auth.User{Role: auth.RoleStudente, CourseID: &course}
	if !NormalizeAudience(json.RawMessage(`{"kind":"course","value":3}`)).MatchesUser(stud) {
		t.Error("corso 3 deve valere per lo studente del corso 3")
	}
	if NormalizeAudience(json.RawMessage(`{"kind":"building","value":3}`)).MatchesUser(stud) {
		t.Error("un avviso di edificio non entra nel feed")
	}
	b := NormalizeAudience(json.RawMessage(`{"kind":"building","value":3}`))
	three, four, nan := 3.0, 4.0, math.NaN()
	if !b.MatchesKiosk(nil) || !b.MatchesKiosk(&three) || b.MatchesKiosk(&four) || b.MatchesKiosk(&nan) {
		t.Error("kiosk: edificio")
	}
	if NormalizeAudience(json.RawMessage(`{"kind":"role","value":"docente"}`)).MatchesKiosk(nil) {
		t.Error("kiosk: un ruolo non vale")
	}
}

func TestJSDate(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	cases := []struct {
		in   string
		want string // "" = non valida
	}{
		{`"2026-03-01"`, "2026-03-01T00:00:00Z"},
		{`"2026-03"`, "2026-03-01T00:00:00Z"},
		{`"2026-03-01T10:00"`, "2026-03-01T09:00:00Z"},
		{`"2026-07-01 10:00:00.5"`, "2026-07-01T08:00:00.5Z"},
		{`"2026-03-01T10:00:00.123456Z"`, "2026-03-01T10:00:00.123Z"},
		{`"2026-03-01T10:00:00+02:00"`, "2026-03-01T08:00:00Z"},
		{`"2026-02-30"`, "2026-03-02T00:00:00Z"},
		{`"2026-02-32"`, ""},
		{`"2026-03-01T24:00"`, "2026-03-01T23:00:00Z"},
		{`"domani"`, ""},
		{`1767225600000`, "2026-01-01T00:00:00Z"},
		{`{}`, ""},
		{`["2026-03-01"]`, "2026-03-01T00:00:00Z"},
	}
	for _, c := range cases {
		got, ok := JSDate(json.RawMessage(c.in), rome)
		switch {
		case c.want == "" && ok:
			t.Errorf("%s: valida (%v), attesa non valida", c.in, got)
		case c.want != "" && (!ok || got.Format(time.RFC3339Nano) != c.want):
			t.Errorf("%s: %v %v, atteso %s", c.in, got.Format(time.RFC3339Nano), ok, c.want)
		}
	}
}

func TestParseLimit(t *testing.T) {
	for in, want := range map[string]int{
		``: 50, `"abc"`: 50, `"0"`: 50, `"2.9"`: 2, `"-4"`: 1, `"0.5"`: 1, `"1000"`: 100,
		`"7abc"`: 7, `" 8"`: 8, `"Infinity"`: 50, `["3"]`: 50, `3`: 3,
	} {
		if got := parseLimit(json.RawMessage(in), 50, 100); got != want {
			t.Errorf("parseLimit(%s) = %d, atteso %d", in, got, want)
		}
	}
}

// TestModelloComeLa1x confronta il modello predefinito con quello di
// services/mailTemplateDefaults.js (serve node; senza, il test è saltato).
func TestModelloComeLa1x(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato")
	}
	wd, _ := os.Getwd()
	file := filepath.Join(wd, "..", "..", "..", "backend", "services", "mailTemplateDefaults.js")
	out, err := exec.Command(nodeBin, "-e",
		`process.stdout.write(JSON.stringify(require(process.argv[1]).DEFAULTS.announcement_published))`, file).Output()
	if err != nil {
		t.Fatalf("node: %v", err)
	}
	var want struct{ Subject, BodyHTML string }
	var raw struct {
		Subject  string `json:"subject"`
		BodyHTML string `json:"bodyHtml"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatal(err)
	}
	want.Subject, want.BodyHTML = raw.Subject, raw.BodyHTML
	if defaultTemplate.Subject != want.Subject {
		t.Errorf("oggetto:\n2.0 %q\n1.x %q", defaultTemplate.Subject, want.Subject)
	}
	if defaultTemplate.BodyHTML != want.BodyHTML {
		t.Errorf("corpo diverso:\n2.0 %q\n1.x %q", defaultTemplate.BodyHTML, want.BodyHTML)
	}
}
