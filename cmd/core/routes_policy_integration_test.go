package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/backup"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/httpx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Copertura delle rotte (ADR-001): per ogni rotta del core si misura CHI
// passa dalla guardia di accesso e lo si confronta con un file di riferimento
// (testdata/routes_policy.txt). Una rotta nuova, o una guardia cambiata, fa
// fallire il test finché il file non viene aggiornato di proposito
// (UPDATE_ROUTES_POLICY=1): nessuna rotta resta senza una guardia dichiarata.
//
// Le identità provate sono: nessuna, studente, docente senza ruoli, un
// utente con UN SOLO permesso per ciascun permesso concedibile, e l'admin.
// Passa la guardia chi non riceve 401 né il 403 «permessi insufficienti» di
// access.Require; cosa risponda poi l'handler non conta qui.

const denied = "Accesso negato: permessi insufficienti"

type probeConn struct{ c *pgxpool.Conn }

func (p probeConn) DB() tenantdb.DBTX { return p.c }
func (p probeConn) Release()          { p.c.Release() }

type probeConns struct{ pool *pgxpool.Pool }

func (p probeConns) Acquire(ctx context.Context, _ uuid.UUID) (httpx.TenantConn, error) {
	c, err := p.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	return probeConn{c}, nil
}

var pathParam = regexp.MustCompile(`\{[^}]*\}`)

// concretePath trasforma un pattern di ServeMux in un percorso richiamabile.
func concretePath(pattern string) (method, path string) {
	method = http.MethodGet
	if m, p, ok := strings.Cut(pattern, " "); ok {
		method, pattern = m, p
	}
	path = pathParam.ReplaceAllStringFunc(pattern, func(s string) string {
		if s == "{$}" {
			return ""
		}
		if strings.HasSuffix(s, "...}") {
			return "x"
		}
		return "1"
	})
	return method, path
}

// policyOf descrive chi passa: public, auth, admin o perm:<permessi>.
func TestIntegrazionePoliticaDelleRotte(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()

	// --- dati: istituto, utenti, un ruolo per permesso ------------------------
	grantable := []access.Perm{}
	for _, p := range access.Catalog() {
		if access.Grantable(p) {
			grantable = append(grantable, p)
		}
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	mustExec(`INSERT INTO institutes (id, name, city, timezone, "initialSetupLinkTtlDays", "createdAt", "updatedAt")
		VALUES (1, 'Prova', 'Roma', 'Europe/Rome', 14, now(), now())`)
	user := func(id int, role string) {
		mustExec(`INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "twoFaEnabled", "createdAt", "updatedAt")
			VALUES ($1, $2, 'P', 'P', $3, 'approved', true, true, now(), now())`, id, fmt.Sprintf("u%d@test.local", id), role)
	}
	user(1, "admin")
	user(2, "studente")
	user(3, "docente")
	probeUsers := map[access.Perm]int{}
	for i, p := range grantable {
		id := 100 + i
		user(id, "docente")
		mustExec(`INSERT INTO access_roles (id, key, name, "isSystem") VALUES ($1, $2, $2, false)`, id, "probe-"+string(p))
		mustExec(`INSERT INTO access_role_perms ("roleId", perm) VALUES ($1, $2)`, id, string(p))
		mustExec(`INSERT INTO access_user_roles ("userId", "roleId") VALUES ($1, $1)`, id)
		probeUsers[p] = id
	}

	// --- il core vero, con il database vero ----------------------------------
	d, err := tenancy.ParseDomain("localhost")
	if err != nil {
		t.Fatal(err)
	}
	tn, err := tenancy.New(tenancy.Spec{ID: "00000000-0000-4000-8000-000000000001", Slug: "probe",
		Status: tenancy.StatusActive, Modules: []string{tenancy.ModuleMonteOre, tenancy.ModuleInstrumentLoans}})
	if err != nil {
		t.Fatal(err)
	}
	reg, err := tenancy.NewStaticRegistry(d, tn)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte("segreto-di-test-per-le-rotte-0123456789"),
		TwoFAGraceDays: auth.DefaultTwoFAGraceDays, TwoFARequired: access.RequiresTwoFA})
	if err != nil {
		t.Fatal(err)
	}
	stack, err := httpx.NewStack(httpx.Options{Registry: reg, Tenancy: tenancy.Options{Domain: d},
		Conns: probeConns{pool}, Auth: svc})
	if err != nil {
		t.Fatal(err)
	}
	fs, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var rt *httpx.Router
	handler := routes(routeDeps{
		Stack: stack, Auth: svc, DB: fakePinger{}, SettingsSecret: []byte("segreto-impostazioni-di-test"),
		Files:   storage.NewFiles(fs, storage.Options{}),
		Backups: &backup.Service{Config: config.Backup{Dir: t.TempDir()}},
		// Le rotte eseguite davvero scrivono file (export Excel…): in una
		// cartella temporanea, mai accanto al sorgente.
		ExcelExport: config.ExcelExport{Dir: t.TempDir()},
	}, func(r *httpx.Router) { rt = r })
	patterns := rt.Patterns()
	if len(patterns) < 200 {
		t.Fatalf("trovate solo %d rotte: il Router non le sta registrando", len(patterns))
	}

	tokens := map[string]string{}
	sign := func(label string, id int) {
		tok, err := svc.Sign(auth.User{ID: int64(id)})
		if err != nil {
			t.Fatal(err)
		}
		tokens[label] = tok
	}
	sign("studente", 2)
	sign("docente", 3)
	sign("admin", 1)
	for p, id := range probeUsers {
		sign(string(p), id)
	}

	// Rotte che non si eseguono davvero (riavvio, ripristino…) o che
	// rispondono 401 da sole perché verificano credenziali nel corpo: la loro
	// politica è dichiarata a mano e la verifica la revisione del file.
	manual := map[string]string{
		"POST /api/auth/login":        "public",
		"POST /api/auth/2fa/recovery": "public",
		"POST /api/auth/2fa/disable":  "public",
	}
	for _, p := range patterns {
		if strings.Contains(p, "restart") || strings.Contains(p, "/restore") {
			manual[p] = "perm:settings.system"
		}
	}
	// Alcune rotte cambiano l'utente che le prova (logout, cancellazione
	// dell'account, 2FA): dopo ogni rotta si rimettono a posto.
	resetUsers := func() {
		mustExec(`UPDATE users SET "tokenVersion" = 0, "deletedAt" = NULL, "twoFaEnabled" = true,
			status = 'approved', "isActive" = true, "lockedUntil" = NULL, "failedLoginAttempts" = 0`)
	}

	pass := func(method, path, token string) bool {
		req := httptest.NewRequest(method, path, bytes.NewReader([]byte("{}")))
		req.Host = "probe.localhost"
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		handler.ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code == http.StatusUnauthorized {
			return false
		}
		return !(rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), denied))
	}

	var lines []string
	seen := map[string]bool{}
	for _, pattern := range patterns {
		if seen[pattern] {
			continue
		}
		seen[pattern] = true
		policy, ok := manual[pattern]
		if !ok {
			method, path := concretePath(pattern)
			switch {
			case pass(method, path, ""):
				policy = "public"
			case pass(method, path, tokens["studente"]):
				policy = "auth"
			case pass(method, path, tokens["docente"]):
				policy = "docente"
			default:
				var perms []string
				for _, p := range grantable {
					if pass(method, path, tokens[string(p)]) {
						perms = append(perms, string(p))
					}
				}
				switch {
				case len(perms) > 0:
					policy = "perm:" + strings.Join(perms, ",")
				case pass(method, path, tokens["admin"]):
					policy = "admin"
				default:
					policy = "NESSUNO"
				}
			}
		}
		lines = append(lines, pattern+"\t"+policy)
		resetUsers()
	}
	sort.Strings(lines)

	// Regole che valgono sempre, indipendenti dal file di riferimento.
	for _, l := range lines {
		pattern, policy, _ := strings.Cut(l, "\t")
		if policy == "NESSUNO" {
			t.Errorf("%s: nessuna identità passa (nemmeno l'admin)", pattern)
		}
		_, path := concretePath(pattern)
		if (strings.HasPrefix(path, "/api/admin/") || strings.HasPrefix(path, "/api/users")) &&
			!strings.HasPrefix(path, "/api/users/me") && !strings.Contains(path, "/ical") &&
			(policy == "public" || policy == "auth") {
			t.Errorf("%s è un'area di amministrazione ma la politica è %q", pattern, policy)
		}
	}

	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "routes_policy.txt")
	if os.Getenv("UPDATE_ROUTES_POLICY") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("aggiornato %s (%d rotte)", golden, len(lines))
		return
	}
	wantRaw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("manca %s: lancia con UPDATE_ROUTES_POLICY=1 e rivedi il file", golden)
	}
	if want := string(wantRaw); want != got {
		t.Errorf("la politica delle rotte è cambiata:\n%s\nSe è voluto: UPDATE_ROUTES_POLICY=1 go test ./cmd/core -run PoliticaDelleRotte", diffLines(want, got))
	}
}

// diffLines elenca le righe presenti solo nell'atteso (-) o solo nel trovato (+).
func diffLines(want, got string) string {
	set := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
			m[l] = true
		}
		return m
	}
	w, g := set(want), set(got)
	var out []string
	for l := range w {
		if !g[l] {
			out = append(out, "- "+l)
		}
	}
	for l := range g {
		if !w[l] {
			out = append(out, "+ "+l)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}
