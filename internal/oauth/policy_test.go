package oauth

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

// golden è testdata/node_policy_golden.json, generato con il codice della
// 1.x da internal/api/authapi/testdata/gen/flows.js.
type golden struct {
	Domains []struct {
		List    *string  `json:"list"`
		Parsed  []string `json:"parsed"`
		Email   string   `json:"email"`
		Allowed bool     `json:"allowed"`
	} `json:"domains"`
	Roles []struct {
		Settings *struct {
			Direzione       *string `json:"groupDirezione"`
			Amministrazione *string `json:"groupAmministrazione"`
			Docenti         *string `json:"groupDocenti"`
			Studenti        *string `json:"groupStudenti"`
		} `json:"settings"`
		Custom bool     `json:"custom"`
		Groups []string `json:"groups"`
		Rules  []struct {
			Group    string `json:"groupDisplayName"`
			Role     string `json:"role"`
			Priority int32  `json:"priority"`
		} `json:"rules"`
		Role *string `json:"role"`
	} `json:"roles"`
}

func loadGolden(t *testing.T) golden {
	t.Helper()
	data, err := os.ReadFile("testdata/node_policy_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

// TestDominiComeLa1x confronta whitelist e controllo dei domini con
// lib/emailDomainPolicy.js.
func TestDominiComeLa1x(t *testing.T) {
	for _, c := range loadGolden(t).Domains {
		raw := ""
		if c.List != nil {
			raw = *c.List
		}
		parsed := ParseAllowedDomains(raw)
		want := c.Parsed
		if len(want) == 0 {
			want = nil
		}
		if !reflect.DeepEqual(parsed, want) {
			t.Errorf("ParseAllowedDomains(%q) = %q, 1.x %q", raw, parsed, c.Parsed)
		}
		if got := IsEmailAllowed(c.Email, parsed); got != c.Allowed {
			t.Errorf("IsEmailAllowed(%q, %q) = %v, 1.x %v", c.Email, raw, got, c.Allowed)
		}
	}
}

// TestRuoliComeLa1x confronta le regole predefinite e la risoluzione del
// ruolo dai gruppi M365 con lib/group-role-map.js.
func TestRuoliComeLa1x(t *testing.T) {
	for _, c := range loadGolden(t).Roles {
		var rules []Rule
		if c.Custom {
			for _, r := range c.Rules {
				rules = append(rules, Rule{Group: r.Group, Role: r.Role, Priority: r.Priority})
			}
		} else {
			var g GroupNames
			if s := c.Settings; s != nil {
				g = GroupNames{Direzione: s.Direzione, Amministrazione: s.Amministrazione, Docenti: s.Docenti, Studenti: s.Studenti}
			}
			rules = DefaultRules(g)
			if len(rules) != len(c.Rules) {
				t.Fatalf("DefaultRules(%+v): %d regole, 1.x %d", c.Settings, len(rules), len(c.Rules))
			}
			for i, r := range c.Rules {
				if rules[i] != (Rule{Group: r.Group, Role: r.Role, Priority: r.Priority}) {
					t.Errorf("DefaultRules regola %d = %+v, 1.x %+v", i, rules[i], r)
				}
			}
		}
		want := ""
		if c.Role != nil {
			want = *c.Role
		}
		// Divergenza voluta dalla 1.x: vince il ruolo più alto, non la
		// priority più bassa. Nel golden un solo caso ha priority
		// «invertite» (" docenti " → studente con priority 3 batteva
		// "Studenti" → docente con priority 3 per ordine): la 2.0 dà docente.
		if c.Custom && reflect.DeepEqual(c.Groups, []string{"Studenti", "DOCENTI"}) && want == RoleStudente {
			want = RoleDocente
		}
		if got := ResolveRole(c.Groups, rules); got != want {
			t.Errorf("ResolveRole(%q, custom=%v, %+v) = %q, 1.x %q", c.Groups, c.Custom, c.Settings, got, want)
		}
	}
}

// TestRuoloPiuAltoVince: chi è in più gruppi prende il ruolo più alto,
// qualunque sia la priority salvata.
func TestRuoloPiuAltoVince(t *testing.T) {
	rules := []Rule{
		{Group: "Studenti", Role: RoleStudente, Priority: 1},
		{Group: "Docenti", Role: RoleDocente, Priority: 2},
		{Group: "Direzione", Role: RoleAdmin, Priority: 9},
	}
	cases := map[string][]string{
		RoleAdmin:    {"studenti", "Direzione", "docenti"},
		RoleDocente:  {"Studenti", "Docenti"},
		RoleStudente: {"studenti", "Altro"},
		"":           {"Altro"},
	}
	for want, groups := range cases {
		if got := ResolveRole(groups, rules); got != want {
			t.Errorf("ResolveRole(%q) = %q, atteso %q", groups, got, want)
		}
	}
	if got := ResolveRole(nil, rules); got != "" {
		t.Errorf("ResolveRole senza gruppi = %q", got)
	}
}

func TestGroupSnapshotEDominioRifiutato(t *testing.T) {
	if got := GroupSnapshot([]string{" Docenti ", "STUDENTI"}); !reflect.DeepEqual(got, []string{" docenti ", "studenti"}) {
		t.Errorf("GroupSnapshot = %q", got)
	}
	for in, want := range map[string]string{"a@b.it": "b.it", "a@b@c.it": "c.it", "nessuna": "nessuna"} {
		if got := RejectedDomain(in); got != want {
			t.Errorf("RejectedDomain(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestSealer(t *testing.T) {
	s, err := NewSealer([]byte("segreto"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	f, err := NewFlow(Google, "e2e.localhost", "http://e2e.localhost/api/auth/google/callback", now)
	if err != nil {
		t.Fatal(err)
	}
	if f.State == "" || f.Nonce == "" || len(f.Verifier) < 43 || f.State == f.Nonce {
		t.Fatalf("flusso incompleto: %+v", f)
	}
	v, err := s.Seal(f)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Open(v, Google, "e2e.localhost", now.Add(time.Minute))
	if err != nil || got != f {
		t.Fatalf("Open = %+v, %v", got, err)
	}
	other, _ := NewSealer([]byte("altro"))
	for name, try := range map[string]func() error{
		"provider":   func() error { _, err := s.Open(v, Microsoft, "e2e.localhost", now); return err },
		"host":       func() error { _, err := s.Open(v, Google, "altro.localhost", now); return err },
		"scaduto":    func() error { _, err := s.Open(v, Google, "e2e.localhost", now.Add(FlowTTL)); return err },
		"alterato":   func() error { _, err := s.Open(v[:len(v)-2]+"AA", Google, "e2e.localhost", now); return err },
		"chiave":     func() error { _, err := other.Open(v, Google, "e2e.localhost", now); return err },
		"spazzatura": func() error { _, err := s.Open("%%%", Google, "e2e.localhost", now); return err },
	} {
		if err := try(); err == nil {
			t.Errorf("%s: flusso accettato", name)
		}
	}
}

func TestCheckMicrosoftIssuer(t *testing.T) {
	const tid = "11111111-2222-3333-4444-555555555555"
	tpl := "https://login.microsoftonline.com/{tenantid}/v2.0"
	iss := "https://login.microsoftonline.com/" + tid + "/v2.0"
	if err := checkMicrosoftIssuer(tpl, iss, tid, "common"); err != nil {
		t.Errorf("common: %v", err)
	}
	if err := checkMicrosoftIssuer(tpl, iss, tid, tid); err != nil {
		t.Errorf("tenant GUID: %v", err)
	}
	if err := checkMicrosoftIssuer(tpl, iss, tid, "99999999-2222-3333-4444-555555555555"); err == nil {
		t.Error("tenant diverso accettato")
	}
	if err := checkMicrosoftIssuer(tpl, "https://evil/"+tid+"/v2.0", tid, "common"); err == nil {
		t.Error("issuer estraneo accettato")
	}
	if err := checkMicrosoftIssuer(tpl, iss, "", "common"); err == nil {
		t.Error("tid mancante accettato")
	}
}

func TestEmailTrusted(t *testing.T) {
	for tenant, multi := range map[string]bool{
		"common": true, " Organizations ": true, "CONSUMERS": true, "": false,
		"11111111-2222-3333-4444-555555555555": false, "conservatorio.onmicrosoft.com": false,
	} {
		if got := IsMultiTenantAuthority(tenant); got != multi {
			t.Errorf("IsMultiTenantAuthority(%q) = %v", tenant, got)
		}
		if got := EmailTrusted(App{Provider: Microsoft, Tenant: tenant}, Profile{}); got == multi {
			t.Errorf("EmailTrusted Microsoft %q = %v", tenant, got)
		}
	}
	yes, no := true, false
	for _, c := range []struct {
		v    *bool
		want bool
	}{{nil, true}, {&yes, true}, {&no, false}} {
		if got := EmailTrusted(App{Provider: Google}, Profile{EmailVerified: c.v}); got != c.want {
			t.Errorf("EmailTrusted Google %v = %v", c.v, got)
		}
	}
	for v, want := range map[any]*bool{true: &yes, "false": &no, " TRUE ": &yes, "boh": nil, 1.0: nil} {
		got := claimBool(v)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("claimBool(%v) = %v", v, got)
		}
	}
	if claimBool(nil) != nil {
		t.Error("claimBool(nil)")
	}
}
