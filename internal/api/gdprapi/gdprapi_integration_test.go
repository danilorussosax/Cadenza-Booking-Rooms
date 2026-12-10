package gdprapi_test

import (
	"context"
	"net/http"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/gdprapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
)

// TestIntegrazioneGDPR verifica ciò che il confronto con la 1.x non vede:
// header dell'export, limiter montato dopo l'autenticazione solo su export
// e cancellazione, catena di audit valida, foto profilo rimossa dopo il
// commit, due cancellazioni concorrenti.
func TestIntegrazioneGDPR(t *testing.T) {
	var limited atomic.Int32
	var photos []string
	var mu sync.Mutex
	env := confronto.NewGoEnv(t, func(mux *http.ServeMux, authn func(http.Handler) http.Handler) {
		life, err := lifecycle.New(lifecycle.Config{Validator: validate.New()})
		if err != nil {
			t.Fatal(err)
		}
		gdprapi.Register(mux, gdprapi.Deps{
			Authenticate: authn,
			Lifecycle:    life,
			GDPRLimiter: func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					limited.Add(1)
					next.ServeHTTP(w, r)
				})
			},
			RemoveProfilePhoto: func(_ context.Context, url string) error {
				mu.Lock()
				photos = append(photos, url)
				mu.Unlock()
				return nil
			},
		})
	}, seedGDPR)

	// Anonimo e admin non approvato non arrivano al limiter.
	env.Do(t, "GET", "/api/users/me/gdpr/export", "", nil)
	env.Do(t, "GET", "/api/users/me/gdpr/export", "pending", nil)
	env.Do(t, "GET", "/api/users/me/gdpr/consent", "studente", nil)
	if n := limited.Load(); n != 0 {
		t.Fatalf("limiter chiamato %d volte prima dell'export", n)
	}

	res := env.Do(t, "GET", "/api/users/me/gdpr/export", "studente", nil)
	if res.Status != 200 || limited.Load() != 1 {
		t.Fatalf("export: stato %d, limiter %d", res.Status, limited.Load())
	}
	if cd := res.Header.Get("Content-Disposition"); !regexp.MustCompile(`^attachment; filename="dati-personali-2-\d{13}\.json"$`).MatchString(cd) {
		t.Errorf("Content-Disposition %q", cd)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	if !regexp.MustCompile(`^\{\n  "generatedAt": `).Match(res.Body) {
		t.Errorf("export non indentato a 2 spazi: %.80s", res.Body)
	}

	// Due cancellazioni concorrenti: una sola anonimizza.
	var wg sync.WaitGroup
	statuses := make([]int, 2)
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses[i] = env.Do(t, "POST", "/api/users/me/gdpr/delete-request", "studente", nil).Status
		}()
	}
	wg.Wait()
	if !(statuses[0] == 200 && statuses[1] == 404 || statuses[0] == 404 && statuses[1] == 200) {
		t.Fatalf("cancellazioni concorrenti: %v, attesi 200 e 404", statuses)
	}
	if len(photos) != 1 || photos[0] != "/storage/user-2.webp" {
		t.Errorf("foto rimosse %v", photos)
	}
	var email string
	var active bool
	if err := env.Pool.QueryRow(context.Background(), `SELECT email, "isActive" FROM users WHERE id = 2 AND "deletedAt" IS NOT NULL`).Scan(&email, &active); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^deleted_2_[0-9a-f]{12}@anonymized\.invalid$`).MatchString(email) || active {
		t.Errorf("utente non anonimizzato: %s attivo=%v", email, active)
	}

	// La catena di audit (export + cancellazione) è valida.
	rep, err := audit.Verify(context.Background(), env.Pool, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK {
		t.Errorf("catena di audit non valida: %+v", rep.Issues)
	}
	var n int
	if err := env.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE "targetType" = 'gdpr'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("righe di audit GDPR %d, attese 2", n)
	}
}
