package authapi

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// flowsGolden è testdata/node_flows_golden.json (testdata/gen/flows.js),
// prodotto con il codice della 1.x.
type flowsGolden struct {
	NormalizeEmail [][3]any `json:"normalizeEmail"`
	IsLength       [][3]any `json:"isLength"`
	ResetTemplate  struct {
		Subject  string `json:"subject"`
		BodyHTML string `json:"bodyHtml"`
	} `json:"passwordResetTemplate"`
}

func loadFlowsGolden(t *testing.T) flowsGolden {
	t.Helper()
	data, err := os.ReadFile("testdata/node_flows_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g flowsGolden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestNormalizeEmailComeValidator(t *testing.T) {
	for _, c := range loadFlowsGolden(t).NormalizeEmail {
		in, valid := c[0].(string), c[1].(bool)
		if got := isEmail(in); got != valid {
			t.Errorf("isEmail(%q) = %v, 1.x %v", in, got, valid)
		}
		got, ok := normalizeEmail(in)
		want, wantOK := c[2].(string)
		if ok != wantOK || got != want {
			t.Errorf("normalizeEmail(%q) = %q, %v; 1.x %v", in, got, ok, c[2])
		}
	}
}

func TestIsLengthComeValidator(t *testing.T) {
	for _, c := range loadFlowsGolden(t).IsLength {
		s := c[0].(string)
		if got := validatorLength(s) >= 10; got != c[1].(bool) {
			t.Errorf("isLength(%q, min 10) = %v, 1.x %v", s, got, c[1])
		}
		if got := validatorLength(s) <= 10; got != c[2].(bool) {
			t.Errorf("isLength(%q, max 10) = %v, 1.x %v", s, got, c[2])
		}
	}
}

func TestModelloResetComeLa1x(t *testing.T) {
	g := loadFlowsGolden(t).ResetTemplate
	if resetDefault.Subject != g.Subject {
		t.Errorf("oggetto: %q, 1.x %q", resetDefault.Subject, g.Subject)
	}
	if resetDefault.BodyHTML != g.BodyHTML {
		t.Errorf("corpo diverso dalla 1.x")
	}
}

func TestIsEmailComeValidator(t *testing.T) {
	data, err := os.ReadFile("testdata/isemail_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]any
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := isEmail(c[0].(string)); got != c[1].(bool) {
			t.Errorf("isEmail(%q) = %v, 1.x %v", c[0], got, c[1])
		}
	}
}

// TestParseRegistration copre i validatori di POST /register: ordine degli
// errori, messaggi, valori prima e dopo il trim.
func TestParseRegistration(t *testing.T) {
	body := func(s string) map[string]json.RawMessage {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	_, errs := parseRegistration(body(`{}`))
	var got []string
	for _, e := range errs {
		got = append(got, e.Path+":"+e.Msg+":"+string(e.Value))
	}
	want := []string{
		"email:Invalid value:",
		"password:Password di almeno 10 caratteri:",
		"password:La password deve contenere almeno una maiuscola e un numero:",
		"firstName:Invalid value:",
		"lastName:Invalid value:",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("errori di {}:\n%q\natteso\n%q", got, want)
	}

	reg, errs := parseRegistration(body(`{"email":" A@b.it","password":"Password12","firstName":"  ` +
		strings.Repeat("x", 101) + `","lastName":" Rossi ","matricola":null,"courseId":"0","role":null}`))
	got = nil
	for _, e := range errs {
		got = append(got, e.Path+":"+string(e.Value))
	}
	// L'email con lo spazio non è valida; firstName oltre i 100 dopo il
	// trim; role null non è fra quelli ammessi.
	if len(got) != 3 || got[0] != `email:" A@b.it"` || !strings.HasPrefix(got[1], `firstName:"xxx`) || got[2] != "role:null" {
		t.Errorf("errori: %q", got)
	}
	if reg.lastName != "Rossi" || !reg.courseTruthy || reg.matricola != "" {
		t.Errorf("valori sanificati: %+v", reg)
	}
}

func TestConsumeChallenge(t *testing.T) {
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	h := &handler{now: func() time.Time { return now }, cfg: Config{TwoFAMaxAttempts: 3}}
	hash, err := auth.HashPassword("123456", 4)
	if err != nil {
		t.Fatal(err)
	}
	rec := func(extra string) []byte {
		return []byte(`{"hash":"` + hash + `","expiresAt":"2026-12-10T09:05:00.000Z"` + extra + `,"purpose":"login"}`)
	}
	cases := []struct {
		name     string
		stored   []byte
		code     string
		ok       bool
		reason   string
		attempts string // "" = sfida scartata
	}{
		{"nessuna sfida", nil, "123456", false, "NO_CHALLENGE", ""},
		{"stringa", []byte(`"x"`), "123456", false, "NO_CHALLENGE", ""},
		{"array", []byte(`[]`), "123456", false, "EXPIRED", ""},
		{"scaduta", []byte(`{"hash":"x","expiresAt":"2026-12-10T08:59:59.999Z","attempts":0}`), "123456", false, "EXPIRED", ""},
		{"data illeggibile non scade", []byte(`{"hash":"` + hash + `","expiresAt":"boh"}`), "123456", true, "OK", ""},
		{"formato", rec(`,"attempts":0`), "12 34 5", false, "INVALID_FORMAT", `"attempts":1`},
		{"spazi tollerati", rec(`,"attempts":0`), " 123 456 ", true, "OK", ""},
		{"errato", rec(`,"attempts":1`), "654321", false, "BAD_CODE", `"attempts":2`},
		{"errato alla soglia", rec(`,"attempts":2`), "654321", false, "TOO_MANY_ATTEMPTS", ""},
		{"già oltre", rec(`,"attempts":3`), "123456", false, "TOO_MANY_ATTEMPTS", ""},
		{"senza attempts", rec(``), "000000", false, "BAD_CODE", `"purpose":"login","attempts":1}`},
	}
	for _, c := range cases {
		res := h.consumeChallenge(c.stored, c.code)
		if res.ok != c.ok || res.reason != c.reason {
			t.Errorf("%s: %v %s, attesi %v %s", c.name, res.ok, res.reason, c.ok, c.reason)
		}
		if c.attempts == "" && res.updated != nil {
			t.Errorf("%s: sfida non scartata: %s", c.name, res.updated)
		}
		if c.attempts != "" && !strings.Contains(string(res.updated), c.attempts) {
			t.Errorf("%s: sfida aggiornata %s, attesa con %s", c.name, res.updated, c.attempts)
		}
	}
}
