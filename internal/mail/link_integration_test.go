package mail_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenanturl"
)

// TestIntegrazioneLinkMailDueIstituti: lo stesso Mailer del core (BaseURL
// vuoto) dietro tenanturl.Middleware scrive link assoluti verso l'host
// dell'istituto della richiesta: https://<slug>.<dominio>, uno per istituto.
func TestIntegrazioneLinkMailDueIstituti(t *testing.T) {
	f := newFixture(t)
	mustExec(t, f.pool, `INSERT INTO mail_templates (kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt") VALUES
		('confirmation', 'Conferma', '<a href="{{baseUrl}}/prenotazioni">apri</a>', true, now(), now())`)
	domain, err := tenancy.ParseDomain("cadenza.it")
	if err != nil {
		t.Fatal(err)
	}
	origins, err := tenanturl.New(domain, "https", 0)
	if err != nil {
		t.Fatal(err)
	}
	m := &mail.Mailer{Now: newMailer().Now} // come in cmd/core: nessun BaseURL fisso

	casi := []struct{ slug, booking string }{{"monopoli", "base"}, {"bari", "lunga"}}
	for i, c := range casi {
		tn, err := tenancy.New(tenancy.Spec{ID: fmt.Sprintf("00000000-0000-4000-8000-00000000000%d", i+1), Slug: c.slug, Status: tenancy.StatusActive})
		if err != nil {
			t.Fatal(err)
		}
		h := origins.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			f.inTx(t, func(tx pgx.Tx) error {
				return m.BookingEmail(r.Context(), tx, f.bookings[c.booking], booking.MailConfirmation)
			})
		}))
		r := httptest.NewRequest(http.MethodPost, "https://"+c.slug+".cadenza.it/api/bookings", nil)
		h.ServeHTTP(httptest.NewRecorder(), r.WithContext(tenancy.NewContext(r.Context(), tn)))
	}

	rows := f.outbox(t)
	if len(rows) != 2 {
		t.Fatalf("%d righe", len(rows))
	}
	for _, c := range casi {
		key := fmt.Sprintf("booking:%d:confirmation", f.bookings[c.booking])
		found := false
		for _, r := range rows {
			if deref(r.IdempotencyKey) != key {
				continue
			}
			found = true
			want := `<a href="https://` + c.slug + `.cadenza.it/prenotazioni">`
			if !strings.Contains(r.BodyHTML, want) {
				t.Errorf("%s: link atteso %q in %q", c.slug, want, r.BodyHTML)
			}
		}
		if !found {
			t.Errorf("%s: riga %s assente", c.slug, key)
		}
	}
}
