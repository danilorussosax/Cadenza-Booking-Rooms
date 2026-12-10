package usersapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

func TestIntegrazioneLinkPrimoAccesso(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	ctx := context.Background()
	start := time.Now()

	res := g.do(t, "POST", "/api/users/6/send-setup-link", "admin", nil)
	if res.status != http.StatusOK {
		t.Fatalf("stato %d: %s", res.status, res.body)
	}

	var kind, to, subject, body string
	var replyTo *string
	var priority int
	if err := pool.QueryRow(ctx, `SELECT kind, "to", subject, "bodyHtml", "replyTo", priority FROM mail_outbox`).
		Scan(&kind, &to, &subject, &body, &replyTo, &priority); err != nil {
		t.Fatalf("riga di mail_outbox: %v", err)
	}
	if kind != "security" || to != "oauth@test.local" || priority != 0 || replyTo == nil || *replyTo != "segreteria@example.it" {
		t.Errorf("riga di mail_outbox: kind=%q to=%q priority=%d replyTo=%v", kind, to, priority, replyTo)
	}
	if want := "Benvenuto in Cadenza — Gestione aule e prenotazioni — Conservatorio E2E"; subject != want {
		t.Errorf("oggetto %q, atteso %q", subject, want)
	}
	m := regexp.MustCompile(`href="https://aule\.example\.it//reset-password/([0-9a-f]{64})"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("link non trovato nel corpo:\n%s", body)
	}
	sum := sha256.Sum256([]byte(m[1]))

	var hash, purpose, ip, ua string
	var expires time.Time
	if err := pool.QueryRow(ctx, `SELECT "tokenHash", purpose, "expiresAt", "requestIp", "requestUserAgent"
		FROM password_reset_tokens WHERE id > 2`).Scan(&hash, &purpose, &expires, &ip, &ua); err != nil {
		t.Fatal(err)
	}
	if hash != hex.EncodeToString(sum[:]) {
		t.Errorf("tokenHash %s non è lo SHA-256 del token della mail", hash)
	}
	if purpose != "initial_setup" || ip != "127.0.0.1" || ua != userAgent {
		t.Errorf("token: purpose=%q ip=%q ua=%q", purpose, ip, ua)
	}
	if d := expires.Sub(start); d < 14*24*time.Hour-time.Hour || d > 14*24*time.Hour+time.Hour {
		t.Errorf("scadenza fra %s, attesi 14 giorni", d)
	}
	// Il vecchio link di primo accesso è usato, quello di reset no.
	var used1, used2 *time.Time
	if err := pool.QueryRow(ctx, `SELECT (SELECT "usedAt" FROM password_reset_tokens WHERE id = 1),
		(SELECT "usedAt" FROM password_reset_tokens WHERE id = 2)`).Scan(&used1, &used2); err != nil {
		t.Fatal(err)
	}
	if used1 == nil || used2 != nil {
		t.Errorf("usedAt: initial_setup %v (atteso valorizzato), reset %v (atteso NULL)", used1, used2)
	}
}

func TestIntegrazionePasswordERevocaSessioni(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	ctx := context.Background()

	// Una password che comincia con "$2" viene cifrata (la 1.x la salverebbe
	// in chiaro, scambiandola per un hash).
	const pw = "$2Abcdefghij9"
	res := g.do(t, "POST", "/api/users", "admin", map[string]any{
		"firstName": "Pia", "lastName": "Dollaro", "email": "pia@test.local", "password": pw,
	})
	if res.status != http.StatusCreated {
		t.Fatalf("crea: %d %s", res.status, res.body)
	}
	var stored string
	if err := pool.QueryRow(ctx, `SELECT "passwordHash" FROM users WHERE email = 'pia@test.local'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == pw || !auth.VerifyPassword(stored, pw) {
		t.Errorf("password salvata %q: attesa cifrata e verificabile", stored)
	}

	// Il reset della password da parte dell'admin revoca le sessioni.
	tok, err := g.auth.Sign(auth.User{ID: 4, Email: "pending@test.local", Role: auth.RoleDocente})
	if err != nil {
		t.Fatal(err)
	}
	before := doRequest(t, g.srv.Client(), g.srv.URL, "GET", "/api/users", tok, nil)
	if before.status != http.StatusForbidden {
		t.Fatalf("prima del reset: %d %s", before.status, before.body)
	}
	if res := g.do(t, "PUT", "/api/users/4", "admin", map[string]any{"newPassword": "NuovaPassword9"}); res.status != http.StatusOK {
		t.Fatalf("reset: %d %s", res.status, res.body)
	}
	after := doRequest(t, g.srv.Client(), g.srv.URL, "GET", "/api/users", tok, nil)
	if after.status != http.StatusUnauthorized || after.json(t)["code"] != auth.CodeTokenRevoked {
		t.Errorf("dopo il reset: %d %s, atteso 401 TOKEN_REVOKED", after.status, after.body)
	}
	if err := pool.QueryRow(ctx, `SELECT "passwordHash" FROM users WHERE id = 4`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !auth.VerifyPassword(stored, "NuovaPassword9") {
		t.Error("la nuova password non è verificabile")
	}

	// Il cambio di ruolo, come nella 1.x, non revoca le sessioni: il ruolo
	// è riletto dal database a ogni richiesta.
	if res := g.do(t, "PUT", "/api/users/3", "admin", map[string]any{"role": "studente"}); res.status != http.StatusOK {
		t.Fatalf("cambio di ruolo: %d %s", res.status, res.body)
	}
	if res := g.do(t, "GET", "/api/users", "docente", nil); res.status != http.StatusForbidden {
		t.Errorf("dopo il cambio di ruolo: %d %s, atteso 403", res.status, res.body)
	}
}

func TestIntegrazioneCancellazioneACascata(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE users SET "profilePhotoUrl" = '/storage/foto-3.jpg' WHERE id = 3`); err != nil {
		t.Fatal(err)
	}
	res := g.do(t, "DELETE", "/api/users/3", "admin", nil)
	if res.status != http.StatusOK {
		t.Fatalf("%d %s", res.status, res.body)
	}
	if want := `{"message":"Utente eliminato","removedBookings":1,"removedMonteOreProposals":2}`; string(res.body) != want {
		t.Errorf("risposta %s, attesa %s", res.body, want)
	}
	var proposals, liveBookings int
	var userDeleted bool
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM monte_ore_proposals WHERE "userId" = 3),
		(SELECT count(*) FROM bookings WHERE "userId" = 3 AND "deletedAt" IS NULL),
		(SELECT "deletedAt" IS NOT NULL FROM users WHERE id = 3)`).Scan(&proposals, &liveBookings, &userDeleted); err != nil {
		t.Fatal(err)
	}
	if proposals != 0 || liveBookings != 0 || !userDeleted {
		t.Errorf("dopo la cancellazione: proposte %d, prenotazioni attive %d, utente cancellato %v", proposals, liveBookings, userDeleted)
	}
	if len(g.photos) != 1 || g.photos[0] != "/storage/foto-3.jpg" {
		t.Errorf("foto rimosse %v", g.photos)
	}
}

func TestIntegrazioneDifferenzeVolute(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)

	for _, c := range []struct {
		name, method, path string
		body               any
		status             int
		code               string
	}{
		{"id non numerico", "GET", "/api/users/abc", nil, 404, "USER_NOT_FOUND"},
		{"id oltre INTEGER", "PUT", "/api/users/99999999999", map[string]any{}, 404, "USER_NOT_FOUND"},
		{"nome non stringa alla creazione", "POST", "/api/users", map[string]any{"firstName": 5, "lastName": "x", "email": "x@test.local", "password": "Password123"}, 400, "VALIDATION_FAILED"},
		{"tipo di file non ammesso", "POST", "/api/users/import", upload{"file", "utenti.pdf", "application/pdf", []byte("%PDF")}, 400, ""},
		{"XLSX non valido", "POST", "/api/users/import", upload{"file", "utenti.xlsx", "application/octet-stream", []byte("non è uno zip")}, 400, "PARSE_FAILED"},
		{"file troppo grande", "POST", "/api/users/import", upload{"file", "utenti.csv", "text/csv", bytes.Repeat([]byte("a"), 10*1024*1024+1)}, 400, "FILE_TOO_LARGE"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := g.do(t, c.method, c.path, "admin", c.body)
			if res.status != c.status {
				t.Fatalf("stato %d, atteso %d: %s", res.status, c.status, res.body)
			}
			if code, _ := res.json(t)["code"].(string); code != c.code {
				t.Errorf("codice %q, atteso %q", code, c.code)
			}
		})
	}

	res := g.do(t, "GET", "/api/users?role=boss", "admin", nil)
	if res.status != http.StatusOK || string(res.body) != `{"users":[]}` || res.header.Get("X-Total-Count") != "0" {
		t.Errorf("filtro fuori dall'ENUM: %d %s (X-Total-Count %q)", res.status, res.body, res.header.Get("X-Total-Count"))
	}
}

// TestIntegrazioneUltimoAdminConcorrente: due richieste parallele che
// tolgono ciascuna uno dei due admin attivi non devono passare entrambe.
func TestIntegrazioneUltimoAdminConcorrente(t *testing.T) {
	pool := newSeededDB(t, passwordHash(t))
	g := newGoServer(t, pool)
	ctx := context.Background()
	for round := range 10 {
		if _, err := pool.Exec(ctx, `UPDATE users SET role = 'admin', "isActive" = true, "deletedAt" = NULL WHERE id IN (1, 5)`); err != nil {
			t.Fatal(err)
		}
		// Incrociate: ciascuno dei due admin approvati toglie i poteri
		// all'altro (dalla 1.23.2 un admin in attesa non può farlo).
		type richiesta struct {
			method, path, who string
			body              any
		}
		reqs := []richiesta{
			{"PUT", "/api/users/1", "admin2", map[string]any{"role": "docente"}},
			{"DELETE", "/api/users/5", "admin", nil},
		}
		if round%2 == 1 {
			reqs[1] = richiesta{"POST", "/api/users/bulk-delete", "admin", map[string]any{"ids": []any{5}}}
		}
		statuses := make([]int, len(reqs))
		errs := make([]error, len(reqs))
		var wg sync.WaitGroup
		for i, r := range reqs {
			var data []byte
			if r.body != nil {
				data, _ = json.Marshal(r.body)
			}
			wg.Go(func() {
				req, err := http.NewRequest(r.method, g.srv.URL+r.path, bytes.NewReader(data))
				if err != nil {
					errs[i] = err
					return
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+g.token(t, r.who))
				res, err := g.srv.Client().Do(req)
				if err != nil {
					errs[i] = err
					return
				}
				_ = res.Body.Close()
				statuses[i] = res.StatusCode
			})
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		// Una sola passa. L'altra trova il controllo dell'ultimo admin (409)
		// oppure, se arriva dopo il commit della prima, un attore che non è più
		// admin (403) o non esiste più (401): in nessun caso l'istituto resta
		// senza admin.
		var ok, other int
		for _, s := range statuses {
			switch s {
			case http.StatusOK:
				ok++
			case http.StatusConflict, http.StatusForbidden, http.StatusUnauthorized:
				other++
			}
		}
		if ok != 1 || other != 1 {
			t.Fatalf("giro %d: stati %v, attesi un 200 e un rifiuto", round, statuses)
		}
		var admins int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE role = 'admin' AND "isActive" AND status = 'approved' AND "deletedAt" IS NULL`).Scan(&admins); err != nil {
			t.Fatal(err)
		}
		if admins != 1 {
			t.Fatalf("giro %d: %d admin attivi, atteso 1", round, admins)
		}
	}
}
