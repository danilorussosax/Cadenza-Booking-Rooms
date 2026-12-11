package oauthadminapi_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/oauthadminapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
)

// tabelleOAuth: i secret cifrati hanno un IV casuale, quindi nel database
// si confronta solo se ci sono; il testo in chiaro si confronta a parte.
var tabelleOAuth = []confronto.Table{
	{Name: "oauth_settings", Query: `SELECT to_jsonb(t) - 'googleClientSecretEncrypted' - 'microsoftClientSecretEncrypted'
		|| jsonb_build_object('googleSecretSet', t."googleClientSecretEncrypted" IS NOT NULL,
		                      'microsoftSecretSet', t."microsoftClientSecretEncrypted" IS NOT NULL)
		FROM oauth_settings t ORDER BY id`},
	{Name: "group_role_maps", Query: `SELECT to_jsonb(t) FROM group_role_maps t ORDER BY id`},
}

// gruppiNonDisponibili è il TenantGroups della 2.0 nel confronto: come la
// 1.x senza rete verso Microsoft, l'elenco non è disponibile.
type gruppiNonDisponibili struct{}

func (gruppiNonDisponibili) List(context.Context, string, string, string) ([]oauthadminapi.Group, error) {
	return nil, errors.New("non disponibile")
}

func settingsKey(t *testing.T) settingscrypt.Key {
	t.Helper()
	k, err := settingscrypt.DeriveKey([]byte(confronto.SettingsSecret))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// TestIntegrazioneConfronto1xOAuthAdmin confronta impostazioni OAuth e
// regole gruppo → ruolo con la 1.x vera, risposte e stato del database, per
// anonimo, studente, docente, admin e admin non approvato; alla fine
// verifica che i secret salvati dalle due versioni si decifrino uguali.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/oauthadminapi -run Confronto1x
func TestIntegrazioneConfronto1xOAuthAdmin(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	key := settingsKey(t)
	goEnv := confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		oauthadminapi.Register(mux, oauthadminapi.Deps{Authenticate: authn, SettingsKey: key, TenantGroups: gruppiNonDisponibili{}})
	}, confronto.SeedUsers)
	node := confronto.StartNode1x(t, confronto.SeedUsers)

	A, S, D, P := "admin", "studente", "docente", "pending"
	errore500 := confronto.Voluta{Reason: "500 senza \"detail\" (la 1.x rimanda il messaggio interno del database)", GoStatus: 500}
	volute := map[string]confronto.Voluta{
		"regole: priority oltre INTEGER": errore500,
		"regole: gruppo troppo lungo":    errore500,
	}
	regola := func(name string, role any, priority any) map[string]any {
		return map[string]any{"groupDisplayName": name, "role": role, "priority": priority}
	}
	troppe := make([]any, 101)
	for i := range troppe {
		troppe[i] = regola("G"+strings.Repeat("x", i), "docente", 1)
	}
	casi := []confronto.Case{
		// Permessi.
		{"anonimo", "GET", "/api/admin/oauth-settings", "", nil},
		{"studente", "GET", "/api/admin/oauth-settings", S, nil},
		{"docente", "PUT", "/api/admin/oauth-settings", D, map[string]any{"googleEnabled": true}},
		{"admin non approvato", "GET", "/api/admin/group-role-map", P, nil},
		{"studente: regole", "PUT", "/api/admin/group-role-map", S, map[string]any{"rules": []any{}}},

		// Regole senza impostazioni: predefinite.
		{"regole predefinite senza impostazioni", "GET", "/api/admin/group-role-map", A, nil},
		{"regole: mancanti", "PUT", "/api/admin/group-role-map", A, map[string]any{}},
		{"regole: non array", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": "x"}},
		{"regole: troppe", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": troppe}},
		{"regole: gruppo mancante", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("  ", "admin", 1)}}},
		{"regole: regola non oggetto", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{"Docenti"}}},
		{"regole: gruppo array vuoto", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{map[string]any{"groupDisplayName": []any{}, "role": "admin", "priority": 1}}}},
		{"regole: ruolo non valido", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "coordinatore", 1)}}},
		{"regole: ruolo mancante", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{map[string]any{"groupDisplayName": "Docenti", "priority": 1}}}},
		{"regole: ruolo array", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", []any{"admin", 2}, 1)}}},
		{"regole: priority zero", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "docente", 0)}}},
		{"regole: priority non numerica", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "docente", "abc")}}},
		{"regole: priority null", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "docente", nil)}}},
		{"regole: duplicato", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "docente", 1), regola(" docenti ", "admin", 2)}}},
		{"regole: priority oltre INTEGER", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Docenti", "docente", "99999999999")}}},
		{"regole: gruppo troppo lungo", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola(strings.Repeat("g", 201), "docente", 1)}}},
		{"regole: salva", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{
			regola(" Coordinamento ", "admin", " 3abc"),
			map[string]any{"groupDisplayName": 42, "role": "studente", "priority": 1.9, "groupId": map[string]any{"a": 1}},
			map[string]any{"groupDisplayName": "Docenti", "role": "docente", "priority": 1e21, "groupId": "abc-123"},
			map[string]any{"groupDisplayName": "Tutti", "role": "studente", "priority": []any{7}, "groupId": ""},
		}}},
		{"regole salvate", "GET", "/api/admin/group-role-map", A, nil},
		{"regole: sostituisci", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{regola("Direzione", "admin", 1)}}},
		{"regole: svuota", "PUT", "/api/admin/group-role-map", A, map[string]any{"rules": []any{}}},

		// Impostazioni: la GET crea la riga.
		{"impostazioni: prima lettura", "GET", "/api/admin/oauth-settings", A, nil},
		{"callback: schema ftp", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "ftp://x.it/cb", "googleEnabled": true}},
		{"callback: non URL", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "non un url"}},
		{"callback: javascript", "PUT", "/api/admin/oauth-settings", A, map[string]any{"microsoftCallbackUrl": "javascript:alert(1)"}},
		{"callback: senza host", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "http://"}},
		{"callback: host con spazio", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "https://a b.it/cb"}},
		{"callback: IPv4 non valido", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "http://1.2.3.999/cb"}},
		{"callback: porta non valida", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "http://x.it:99999/cb"}},
		{"callback: microsoft dopo google valido", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleCallbackUrl": "/cb", "microsoftCallbackUrl": "mailto:a@b.it"}},
		{"impostazioni: complete", "PUT", "/api/admin/oauth-settings", A, map[string]any{
			"googleEnabled": true, "googleClientId": " google-id ", "googleClientSecret": "segreto-g",
			"googleCallbackUrl": " https://aule.test/api/auth/google/callback ",
			"microsoftEnabled":  "true", "microsoftClientId": "ms-id", "microsoftClientSecret": "segreto-m",
			"microsoftCallbackUrl": "http:aule.test/cb", "microsoftTenant": "   ",
			"allowedEmailDomains": []any{"@Conservatorio.IT", " a.it;b.it", nil, 5, "a.it"},
			"groupGateEnabled":    true, "groupStudenti": " Allievi ", "groupDocenti": "", "groupDirezione": 7,
		}},
		{"impostazioni: solo segnaposto", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleClientSecret": "__unchanged__", "microsoftClientSecret": "__unchanged__"}},
		{"impostazioni: solo domini", "PUT", "/api/admin/oauth-settings", A, map[string]any{"allowedEmailDomains": "uno.it, due.it"}},
		{"impostazioni: domini invariati", "PUT", "/api/admin/oauth-settings", A, map[string]any{"allowedEmailDomains": "uno.it,due.it", "groupStudenti": "Allievi"}},
		{"impostazioni: domini numero", "PUT", "/api/admin/oauth-settings", A, map[string]any{"allowedEmailDomains": 5}},
		{"impostazioni: tenant e callback relativo", "PUT", "/api/admin/oauth-settings", A, map[string]any{"microsoftTenant": " contoso.onmicrosoft.com ", "microsoftCallbackUrl": " /api/auth/microsoft/callback", "googleCallbackUrl": ""}},
		{"impostazioni: lettura", "GET", "/api/admin/oauth-settings", A, nil},
		{"impostazioni: tipi sbagliati ignorati", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleEnabled": "false", "googleClientId": 5, "microsoftTenant": nil}},
		{"impostazioni: cancella secret google", "PUT", "/api/admin/oauth-settings", A, map[string]any{"googleClientSecret": ""}},
	}
	// Differenza voluta: la 2.0 aggiunge ai settings i campi dei gruppi Google
	// (chiave dell'account di servizio, mai impostata da questi casi).
	adatta := func(_ confronto.Case, v any) any {
		if m, ok := v.(map[string]any); ok {
			if st, ok := m["settings"].(map[string]any); ok {
				st["googleGroupsKeySet"] = false
				st["googleGroupsServiceEmail"] = ""
				st["googleGroupsAdminEmail"] = ""
			}
		}
		return v
	}
	confronto.Run(t, node, goEnv, tabelleOAuth, nil, casi, volute, adatta)

	// I secret salvati dalle due versioni si decifrano uguali con la chiave
	// del login OAuth.
	if a, b := plainSecrets(t, node.Pool, key), plainSecrets(t, goEnv.Pool, key); a != b {
		t.Errorf("secret in chiaro: 1.x %q, 2.0 %q", a, b)
	} else if a != "|segreto-m" {
		t.Errorf("secret in chiaro inattesi: %q", a)
	}
}

func plainSecrets(t *testing.T, pool *pgxpool.Pool, key settingscrypt.Key) string {
	t.Helper()
	var g, m *string
	if err := pool.QueryRow(context.Background(),
		`SELECT "googleClientSecretEncrypted", "microsoftClientSecretEncrypted" FROM oauth_settings WHERE id = 1`).Scan(&g, &m); err != nil {
		t.Fatal(err)
	}
	dec := func(p *string) string {
		if p == nil {
			return ""
		}
		s, ok := key.Decrypt(*p)
		if !ok {
			return "<non decifrabile>"
		}
		return s
	}
	return dec(g) + "|" + dec(m)
}
