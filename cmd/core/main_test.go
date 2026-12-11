package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/web"
)

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

// noConns fa fallire il test se una rotta di piattaforma chiede il DB.
type noConns struct{ t *testing.T }

func (n noConns) Acquire(context.Context, uuid.UUID) (httpx.TenantConn, error) {
	n.t.Error("connessione al DB chiesta da una rotta che non ne ha bisogno")
	return nil, errors.New("nessun DB")
}

func testRoutes(t *testing.T, db pinger, ui ...*web.Handler) http.Handler {
	t.Helper()
	d, err := tenancy.ParseDomain("localhost")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tenancy.NewStaticRegistry(d)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test")})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := httpx.NewStack(httpx.Options{
		Registry: reg,
		Tenancy:  tenancy.Options{Domain: d},
		Conns:    noConns{t},
		Auth:     svc,
	})
	if err != nil {
		t.Fatal(err)
	}
	fs, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return routes(routeDeps{
		Stack: stack, Auth: svc, DB: db, SettingsSecret: []byte("segreto-impostazioni-di-test"),
		Files:   storage.NewFiles(fs, storage.Options{}),
		Backups: &backup.Service{Config: config.Backup{Dir: t.TempDir()}},
		Web:     firstOrNil(ui),
	})
}

func TestRoutes(t *testing.T) {
	cases := []struct {
		method, host, path string
		want               int
		code               string // code atteso nella busta d'errore JSON
	}{
		{http.MethodGet, "", "/api/health", http.StatusOK, ""},
		// Le sonde rispondono su qualunque host, anche sconosciuto.
		{http.MethodGet, "ignoto.localhost", "/api/health", http.StatusOK, ""},
		{http.MethodGet, "ignoto.localhost", "/api/ready", http.StatusOK, ""},
		{http.MethodPost, "", "/api/health", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		{http.MethodGet, "", "/api/rotta-che-non-esiste", http.StatusNotFound, "NOT_FOUND"},
		{http.MethodGet, "", "/api", http.StatusNotFound, "NOT_FOUND"},
		{http.MethodDelete, "", "/prenotazioni", http.StatusNotFound, "NOT_FOUND"},
	}
	// Senza e con l'interfaccia web: le API rispondono uguali.
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	ui, err := web.New(web.Options{Dir: dist})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []http.Handler{testRoutes(t, fakePinger{}), testRoutes(t, fakePinger{}, ui)} {
		checkRoutes(t, h, cases)
	}
	// Con l'interfaccia, le GET fuori da /api ricevono la SPA.
	rec := httptest.NewRecorder()
	testRoutes(t, fakePinger{}, ui).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/prenotazioni/1", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "<!doctype html>" || rec.Header().Get("Cache-Control") != web.CacheIndex {
		t.Errorf("SPA: %d %q %q", rec.Code, rec.Body, rec.Header().Get("Cache-Control"))
	}
}

func firstOrNil(ui []*web.Handler) *web.Handler {
	if len(ui) == 0 {
		return nil
	}
	return ui[0]
}

func checkRoutes(t *testing.T, h http.Handler, cases []struct {
	method, host, path string
	want               int
	code               string
}) {
	t.Helper()
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(c.method, c.path, nil)
		if c.host != "" {
			req.Host = c.host
		}
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, rec.Code, c.want)
		}
		if c.code == "" {
			continue
		}
		var body struct{ Error, Code string }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Errorf("%s %s: risposta non JSON: %q", c.method, c.path, rec.Body.String())
			continue
		}
		if body.Code != c.code || body.Error == "" {
			t.Errorf("%s %s: busta = %+v, want code %s", c.method, c.path, body, c.code)
		}
	}
}

// /api/ready ha la forma della 1.x (e2e/contract/platform.spec.ts) e non
// espone il messaggio del driver.
func TestReadiness(t *testing.T) {
	type body struct {
		Status string
		Checks map[string]struct {
			OK        bool   `json:"ok"`
			LatencyMs *int64 `json:"latencyMs"`
			Error     string `json:"error"`
		}
		Timestamp string
	}
	read := func(db pinger) (int, body, string) {
		rec := httptest.NewRecorder()
		testRoutes(t, db).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/ready", nil))
		var b body
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
			t.Fatalf("risposta non JSON: %q", rec.Body.String())
		}
		return rec.Code, b, rec.Body.String()
	}

	code, b, _ := read(fakePinger{})
	if code != http.StatusOK || b.Status != "ready" || !b.Checks["database"].OK ||
		b.Checks["database"].LatencyMs == nil || b.Timestamp == "" {
		t.Errorf("ready = %d %+v", code, b)
	}
	code, b, raw := read(fakePinger{err: errors.New("dial tcp: password=segreta")})
	if code != http.StatusServiceUnavailable || b.Status != "not_ready" || b.Checks["database"].OK ||
		b.Checks["database"].Error != "database_unreachable" {
		t.Errorf("not ready = %d %+v", code, b)
	}
	if strings.Contains(raw, "segreta") {
		t.Errorf("messaggio del driver esposto: %s", raw)
	}
}
