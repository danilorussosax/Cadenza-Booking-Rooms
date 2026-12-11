package tenanturl

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

func mustDomain(t *testing.T, base string) tenancy.Domain {
	t.Helper()
	d, err := tenancy.ParseDomain(base)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestForSlug(t *testing.T) {
	for _, c := range []struct {
		base, scheme string
		port         int
		want         string
	}{
		{"cadenza.it", "https", 0, "https://monopoli.cadenza.it"},
		{"cadenza.it", "https", 443, "https://monopoli.cadenza.it"},
		{"cadenza.it", "https", 8443, "https://monopoli.cadenza.it:8443"},
		{"localhost", "http", 5173, "http://monopoli.localhost:5173"},
		{"localhost", "http", 80, "http://monopoli.localhost"},
	} {
		o, err := New(mustDomain(t, c.base), c.scheme, c.port)
		if err != nil {
			t.Fatal(err)
		}
		if got := o.ForSlug("monopoli"); got != c.want {
			t.Errorf("%+v: %q, atteso %q", c, got, c.want)
		}
	}
}

func TestNewRifiutaConfigurazioniNonValide(t *testing.T) {
	d := mustDomain(t, "cadenza.it")
	for _, c := range []struct {
		d      tenancy.Domain
		scheme string
		port   int
	}{{tenancy.Domain{}, "https", 0}, {d, "ftp", 0}, {d, "https", -1}, {d, "https", 70000}} {
		if _, err := New(c.d, c.scheme, c.port); err == nil {
			t.Errorf("%+v accettata", c)
		}
	}
}

func TestBaseContestoVinceSulRipiego(t *testing.T) {
	ctx := context.Background()
	if got := Base(ctx, "https://fisso.example.it/"); got != "https://fisso.example.it/" {
		t.Errorf("senza contesto il ripiego deve restare invariato: %q", got)
	}
	ctx = WithBase(ctx, "https://a.cadenza.it/")
	if got := Base(ctx, "https://fisso.example.it/"); got != "https://a.cadenza.it" {
		t.Errorf("Base = %q", got)
	}
	if WithBase(context.Background(), "") != context.Background() {
		t.Error("una base vuota non va inserita")
	}
}

func TestMiddlewareDueIstituti(t *testing.T) {
	o, err := New(mustDomain(t, "cadenza.it"), "https", 0)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	h := o.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen = append(seen, Base(r.Context(), "")+"|"+o.FromRequest(r))
	}))
	for _, slug := range []string{"monopoli", "bari", ""} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if slug != "" {
			tn, err := tenancy.New(tenancy.Spec{ID: "00000000-0000-4000-8000-00000000000" + string(rune('1'+len(seen))), Slug: slug, Status: tenancy.StatusActive})
			if err != nil {
				t.Fatal(err)
			}
			r = r.WithContext(tenancy.NewContext(r.Context(), tn))
		}
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	want := []string{"https://monopoli.cadenza.it|https://monopoli.cadenza.it", "https://bari.cadenza.it|https://bari.cadenza.it", "|"}
	for i := range want {
		if seen[i] != want[i] {
			t.Errorf("richiesta %d: %q, atteso %q", i, seen[i], want[i])
		}
	}
}
