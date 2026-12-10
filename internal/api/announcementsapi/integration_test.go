package announcementsapi_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/announcementsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// TestIntegrazioneAvvisi: creazione con mail, reinvii concorrenti (le
// chiavi di idempotenza non duplicano nessuna riga), cancellazione.
func TestIntegrazioneAvvisi(t *testing.T) {
	now := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	env := confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
		announcementsapi.Register(mux, announcementsapi.Deps{
			Authenticate: authenticate, BaseURL: "https://aule.example.it/", Now: func() time.Time { return now },
		})
	}, seedAvvisi)
	ctx := context.Background()
	count := func(sql string) int {
		t.Helper()
		var n int
		if err := env.Pool.QueryRow(ctx, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	res := env.JSON(t, "POST", "/api/admin/announcements", "admin", map[string]any{
		"title": "Prova", "body": "Testo", "sendEmail": true, "expiresAt": "2026-07-01T10:00:00Z",
	}, http.StatusCreated)
	ann := res["announcement"].(map[string]any)
	if ann["publishedAt"] != "2026-06-15T10:00:00.000Z" || ann["createdBy"].(float64) != 1 {
		t.Fatalf("avviso: %v", ann)
	}
	// Destinatari di 'all': attivi, approvati, con email e avvisi accesi
	// (NULL non passa): admin 1, studente 2, docenti 3 e 5, pianista 6.
	if n := count(`SELECT count(*) FROM mail_outbox WHERE kind = 'announcement_published' AND priority = 9`); n != 5 {
		t.Fatalf("mail accodate: %d, attese 5", n)
	}
	var subject, html string
	if err := env.Pool.QueryRow(ctx, `SELECT subject, "bodyHtml" FROM mail_outbox WHERE "to" = 'pianista@test.local'`).Scan(&subject, &html); err != nil {
		t.Fatal(err)
	}
	if subject != "Avviso: Prova · Conservatorio" {
		t.Errorf("oggetto: %q", subject)
	}
	for _, want := range []string{"Ciao Pia,", "Testo", "mercoledì 1 luglio 2026", "Per disattivare le notifiche avvisi"} {
		if !strings.Contains(html, want) {
			t.Errorf("corpo senza %q", want)
		}
	}

	// Reinvii concorrenti: emailSentAt torna NULL e il broadcast riparte, ma
	// ogni destinatario resta con una sola riga.
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			r := env.Do(t, "POST", "/api/admin/announcements/11/resend", "admin", nil)
			if r.Status != http.StatusOK {
				t.Errorf("reinvio: %d %s", r.Status, r.Body)
			}
		})
	}
	wg.Wait()
	if n := count(`SELECT count(*) FROM mail_outbox`); n != 5 {
		t.Fatalf("mail dopo i reinvii: %d, attese 5", n)
	}
	if n := count(`SELECT count(*) FROM announcements WHERE id = 11 AND "emailSentAt" IS NOT NULL`); n != 1 {
		t.Fatal("emailSentAt non impostato")
	}

	// Feed: lo studente vede l'avviso nuovo e quelli per gli studenti.
	feed := env.JSON(t, "GET", "/api/announcements?limit=2", "studente", nil, http.StatusOK)
	if list := feed["announcements"].([]any); len(list) != 2 {
		t.Fatalf("feed: %v", list)
	}

	env.JSON(t, "DELETE", "/api/admin/announcements/11", "admin", nil, http.StatusOK)
	if n := count(`SELECT count(*) FROM announcements WHERE id = 11 AND "deletedAt" IS NOT NULL`); n != 1 {
		t.Fatal("cancellazione logica mancata")
	}
	if r := env.Do(t, "POST", "/api/admin/announcements/11/resend", "admin", nil); r.Status != http.StatusNotFound {
		t.Fatalf("reinvio di un cancellato: %d", r.Status)
	}
	if r := env.Do(t, "GET", "/api/admin/announcements", "pending", nil); r.Status != http.StatusForbidden {
		t.Fatalf("admin non approvato: %d", r.Status)
	}
}
