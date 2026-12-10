package mailadminapi_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/mailadminapi"
)

func newEnv(t *testing.T, sender mailadminapi.Sender) *confronto.GoEnv {
	t.Helper()
	return confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		mailadminapi.Register(mux, mailadminapi.Deps{
			Authenticate: authn, SettingsSecret: []byte(confronto.SettingsSecret), Sender: sender, Location: rome,
		})
	}, confronto.SeedUsers)
}

// TestIntegrazionePasswordSMTPMaiNelleRisposte: la password si salva cifrata
// (decifrabile con la chiave delle impostazioni) e nessuna risposta la
// contiene, né in chiaro né cifrata.
func TestIntegrazionePasswordSMTPMaiNelleRisposte(t *testing.T) {
	env := newEnv(t, nil)
	const pw = "Password-Segretissima-42"
	bodies := []string{}
	res := env.Do(t, "PUT", "/api/admin/mail-settings", "admin", map[string]any{
		"host": "smtp.x.it", "password": pw, "isEnabled": true, "username": "u",
	})
	if res.Status != 200 {
		t.Fatalf("PUT: %d %s", res.Status, res.Body)
	}
	bodies = append(bodies, string(res.Body))
	bodies = append(bodies, string(env.Do(t, "GET", "/api/admin/mail-settings", "admin", nil).Body))
	health := env.Do(t, "GET", "/api/admin/mail-outbox/health", "admin", nil)
	bodies = append(bodies, string(health.Body))

	var blob string
	if err := env.Pool.QueryRow(context.Background(), `SELECT "passwordEncrypted" FROM mail_settings WHERE id = 1`).Scan(&blob); err != nil {
		t.Fatal(err)
	}
	key, _ := mailadminapi.DeriveKey([]byte(confronto.SettingsSecret))
	if got, ok := mailadminapi.Decrypt(blob, key); !ok || got != pw {
		t.Fatalf("password salvata non decifrabile: %q %v", got, ok)
	}
	for _, b := range bodies {
		if strings.Contains(b, pw) || strings.Contains(b, blob) || strings.Contains(b, "passwordEncrypted") {
			t.Fatalf("password nella risposta: %s", b)
		}
	}
	if !strings.Contains(bodies[0], `"passwordSet":true`) {
		t.Errorf("passwordSet assente: %s", bodies[0])
	}
	// Senza Sender la verifica fallisce in modo esplicito.
	if !strings.Contains(string(health.Body), mailadminapi.ErrSenderUnavailable.Error()) {
		t.Errorf("salute senza Sender: %s", health.Body)
	}
}

func TestIntegrazioneModelliConcorrentiEKindSconosciuti(t *testing.T) {
	env := newEnv(t, nil)
	var wg sync.WaitGroup
	statuses := make([]int, 6)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = env.Do(t, "GET", "/api/admin/mail-templates", "admin", nil).Status
		}()
	}
	wg.Wait()
	for i, s := range statuses {
		if s != 200 {
			t.Errorf("richiesta %d: stato %d", i, s)
		}
	}
	var n int
	if err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM mail_templates`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 20 {
		t.Errorf("modelli creati: %d, attesi 20", n)
	}
	for _, kind := range []string{"constructor", "toString", "__proto__"} {
		if res := env.Do(t, "GET", "/api/admin/mail-templates/"+kind, "admin", nil); res.Status != 404 {
			t.Errorf("%s: stato %d", kind, res.Status)
		}
	}
}

func TestIntegrazionePermessiPosta(t *testing.T) {
	env := newEnv(t, nil)
	for who, want := range map[string]int{"": 401, "studente": 403, "docente": 403, "pending": 403, "admin": 200} {
		if res := env.Do(t, "GET", "/api/admin/mail-outbox", who, nil); res.Status != want {
			t.Errorf("%q: stato %d, atteso %d (%s)", who, res.Status, want, res.Body)
		}
	}
	res := env.JSON(t, "GET", "/api/admin/mail-outbox/counts", "pending", nil, 403)
	if res["code"] != "ACCOUNT_PENDING" {
		t.Errorf("admin non approvato: %v", res)
	}
}
