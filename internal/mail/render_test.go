package mail

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// golden è testdata/node_golden.json, generato da testdata/gen/gen.js con il
// codice della 1.x.
type golden struct {
	Templates map[string]struct {
		Subject  string `json:"subject"`
		BodyHTML string `json:"bodyHtml"`
	} `json:"templates"`
	Ctx    map[string]any `json:"ctx"`
	Render []struct {
		Template string `json:"template"`
		HTML     string `json:"html"`
		Text     string `json:"text"`
	} `json:"render"`
	Dates []struct {
		TZ        string            `json:"tz"`
		Start     time.Time         `json:"start"`
		End       time.Time         `json:"end"`
		DateLong  string            `json:"dateLong"`
		DateShort string            `json:"dateShort"`
		TimeRange string            `json:"timeRange"`
		Duration  string            `json:"duration"`
		Now       map[string]string `json:"now"`
	} `json:"dates"`
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	raw, err := os.ReadFile("testdata/node_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestDefaultsComeLa1x(t *testing.T) {
	g := loadGolden(t)
	if len(g.Templates) != len(Defaults) {
		t.Fatalf("kind: golden %d, Go %d", len(g.Templates), len(Defaults))
	}
	for kind, want := range g.Templates {
		got, ok := Defaults[kind]
		if !ok {
			t.Errorf("%s: manca nei Defaults", kind)
			continue
		}
		if got.Subject != want.Subject {
			t.Errorf("%s: oggetto\n go:   %q\n node: %q", kind, got.Subject, want.Subject)
		}
		if got.BodyHTML != want.BodyHTML {
			t.Errorf("%s: corpo diverso\n%s", kind, firstDiff(got.BodyHTML, want.BodyHTML))
		}
	}
}

func TestRenderComeLa1x(t *testing.T) {
	g := loadGolden(t)
	for _, c := range g.Render {
		if got := RenderHTML(c.Template, g.Ctx); got != c.HTML {
			t.Errorf("RenderHTML(%q)\n go:   %q\n node: %q", c.Template, got, c.HTML)
		}
		if got := RenderText(c.Template, g.Ctx); got != c.Text {
			t.Errorf("RenderText(%q)\n go:   %q\n node: %q", c.Template, got, c.Text)
		}
	}
}

func TestRenderEscapeESegnapostoMancanti(t *testing.T) {
	ctx := Context{
		"user": Context{"firstName": `<script>alert("x")</script> & l'altro`},
		"room": Context{"name": "", "floor": "  "},
	}
	cases := []struct{ tpl, html, text string }{
		{"Ciao {{user.firstName}}", "Ciao &lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt; &amp; l&#39;altro", `Ciao <script>alert("x")</script> & l'altro`},
		{"{{!user.firstName}}", `<script>alert("x")</script> & l'altro`, `<script>alert("x")</script> & l'altro`},
		{"[{{user.lastName}}][{{manca.del.tutto}}][{{room.name}}]", "[][][]", "[][][]"},
		{"{{#if room.floor}}piano{{/if}}{{#if room.name}}aula{{/if}}{{#if user}}utente{{/if}}", "utente", "utente"},
	}
	for _, c := range cases {
		if got := RenderHTML(c.tpl, ctx); got != c.html {
			t.Errorf("RenderHTML(%q) = %q, atteso %q", c.tpl, got, c.html)
		}
		if got := RenderText(c.tpl, ctx); got != c.text {
			t.Errorf("RenderText(%q) = %q, atteso %q", c.tpl, got, c.text)
		}
	}
}

func TestDateComeLa1x(t *testing.T) {
	g := loadGolden(t)
	for _, d := range g.Dates {
		loc, err := time.LoadLocation(d.TZ)
		if err != nil {
			t.Fatal(err)
		}
		ctx := BookingContext(Recipient{}, BookingData{Start: d.Start, End: d.End}, nil, loc, d.Start, "", nil)
		b := ctx["booking"].(Context)
		now := ctx["now"].(Context)
		got := map[string]any{
			"dateLong": b["dateLong"], "dateShort": b["dateShort"], "timeRange": b["timeRange"],
			"duration": b["duration"], "now.dateTime": now["dateTime"], "now.date": now["date"], "now.time": now["time"],
		}
		want := map[string]any{
			"dateLong": d.DateLong, "dateShort": d.DateShort, "timeRange": d.TimeRange,
			"duration": d.Duration, "now.dateTime": d.Now["dateTime"], "now.date": d.Now["date"], "now.time": d.Now["time"],
		}
		for k := range want {
			if got[k] != want[k] {
				t.Errorf("%s %s %s: %s = %q, node %q", d.TZ, d.Start.Format(time.RFC3339), d.End.Format(time.RFC3339), k, got[k], want[k])
			}
		}
	}
}

func TestBookingContextValoriMancanti(t *testing.T) {
	rome, _ := time.LoadLocation("Europe/Rome")
	start := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	tipo := "sconosciuto"
	zero := int32(0)
	ctx := BookingContext(Recipient{FirstName: "Ada"}, BookingData{
		Start: start, End: start.Add(time.Hour), Type: &tipo,
		Room: &RoomData{Name: "Aula 1", Floor: "Terra", Capacity: &zero},
	}, &InstituteData{Name: ""}, rome, start, "https://aule.example/", map[string]string{"x": "y"})

	tpl := "{{institute.name}}|{{institute.copyright}}|{{booking.type}}|{{room.capacity}}|{{building.name}}|{{baseUrl}}|{{extra.x}}|{{booking.purpose}}"
	want := "Cadenza|" + DefaultCopyright + "|sconosciuto||" + "|https://aule.example|y|"
	if got := RenderText(tpl, ctx); got != want {
		t.Errorf("contesto\n got:  %q\n want: %q", got, want)
	}
}

func TestTooLong(t *testing.T) {
	cases := []struct {
		s    string
		n    int
		want bool
	}{
		{"abc", 3, false},
		{"abcd", 3, true},
		{"abc   ", 3, false},
		{"àèì", 3, false},
		{"àèìò", 3, true},
	}
	for _, c := range cases {
		if got := tooLong(c.s, c.n); got != c.want {
			t.Errorf("tooLong(%q, %d) = %v", c.s, c.n, got)
		}
	}
}

// firstDiff mostra il primo punto in cui due stringhe divergono.
func firstDiff(a, b string) string {
	n := min(len(a), len(b))
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	from := max(0, i-60)
	return " go:   " + strings.ReplaceAll(a[from:min(len(a), i+60)], "\n", `\n`) +
		"\n node: " + strings.ReplaceAll(b[from:min(len(b), i+60)], "\n", `\n`)
}
