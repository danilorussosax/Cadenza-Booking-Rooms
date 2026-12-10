package audit_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// app compone, come il core: DB del tenant nel contesto → audit →
// autenticazione finta (utente uid) → CaptureActor → handler.
func app(pool *pgxpool.Pool, uid int64, h http.Handler) http.Handler {
	authn := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if uid > 0 {
				r = r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: auth.User{ID: uid}}))
			}
			next.ServeHTTP(w, r)
		})
	}
	mw := audit.Middleware(audit.Options{ClientIP: func(*http.Request) string { return "203.0.113.9" }})
	inner := mw(authn(audit.CaptureActor(h)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), pool)))
	})
}

// newUser crea un utente (audit_log."actorId" ha una FK verso users).
func newUser(t *testing.T, pool *pgxpool.Pool, email string) int64 {
	t.Helper()
	var id int64
	err := pool.QueryRow(context.Background(), `INSERT INTO users (email, "firstName", "lastName", role, status,
		"isActive", "twoFaEnabled", "createdAt", "updatedAt")
		VALUES ($1, 'Ada', 'Admin', 'admin', 'approved', true, true, now(), now()) RETURNING id`, email).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

type row struct {
	ActorID    *int32
	Action     string
	TargetType string
	TargetID   *int32
	Path       string
	Status     int32
	Payload    *string
	Response   *string
	IP         *string
	UA         *string
	RowHash    *string
	PrevHash   *string
}

func rows(t *testing.T, pool *pgxpool.Pool) []row {
	t.Helper()
	rs, err := pool.Query(context.Background(), `SELECT "actorId", action, "targetType", "targetId", path, "statusCode",
		payload::text, response::text, ip, "userAgent", "rowHash", "prevHash" FROM audit_log ORDER BY "createdAt", id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []row
	for rs.Next() {
		var r row
		if err := rs.Scan(&r.ActorID, &r.Action, &r.TargetType, &r.TargetID, &r.Path, &r.Status,
			&r.Payload, &r.Response, &r.IP, &r.UA, &r.RowHash, &r.PrevHash); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func TestIntegrazioneAuditMiddleware(t *testing.T) {
	pool := testpg.TenantDB(t)
	uid := newUser(t, pool, "admin@test.local")
	var seen string
	h := app(pool, uid, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = string(b)
		status := http.StatusCreated
		if strings.Contains(r.URL.Path, "/999") {
			status = http.StatusNotFound
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"room":{"id":5,"name":"A"},"message":"Aula creata"}`))
	}))
	do := func(method, target, body string) {
		t.Helper()
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("User-Agent", "test/1.0 é")
		h.ServeHTTP(httptest.NewRecorder(), req)
	}

	body := `{"name":"A","password":"segreta","nested":{"token":"x"}}`
	do("POST", "/api/structure/rooms?src=test", body)
	if seen != body {
		t.Fatalf("l'handler non ha ricevuto il body intero: %q", seen)
	}
	do("PUT", "/api/structure/rooms/999", `{"name":"B"}`) // 404: non registrato
	do("GET", "/api/structure/rooms/5", "")               // lettura: non registrato
	do("POST", "/api/bookings", `{"x":1}`)                // rotta non registrata nella 1.x
	do("DELETE", "/api/structure/rooms/5", "")

	// SetPayload: la rotta registra il body come lo trasforma (trim della 1.x).
	h2 := app(pool, uid, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = audit.SetPayload(r.Context(), map[string]any{"name": "Aula", "password": "x"})
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest("PUT", "/api/structure/buildings/1", strings.NewReader(`{"name":"  Aula  "}`))
	req.Header.Set("Content-Type", "application/json")
	h2.ServeHTTP(httptest.NewRecorder(), req)

	got := rows(t, pool)
	if len(got) != 3 {
		t.Fatalf("righe = %d, want 3: %+v", len(got), got)
	}
	if p := *got[2].Payload; p != `{"name":"Aula","password":"[REDACTED]"}` {
		t.Errorf("payload sostituito = %s", p)
	}
	r := got[0]
	switch {
	case r.ActorID == nil || int64(*r.ActorID) != uid, r.Action != "POST", r.TargetType != "room", r.TargetID != nil,
		r.Path != "/api/structure/rooms?src=test", r.Status != 201, r.IP == nil || *r.IP != "203.0.113.9",
		r.UA == nil || *r.UA != "test/1.0 Ã©": // Node legge gli header in latin1
		t.Errorf("riga = %+v", r)
	}
	if *r.Payload != `{"name":"A","password":"[REDACTED]","nested":{"token":"[REDACTED]"}}` {
		t.Errorf("payload = %s", *r.Payload)
	}
	if *r.Response != `{"entityId":5,"entityKey":"room","message":"Aula creata"}` {
		t.Errorf("response = %s", *r.Response)
	}
	if r.PrevHash != nil || got[1].PrevHash == nil || *got[1].PrevHash != *r.RowHash {
		t.Errorf("catena: %v → %v", r.RowHash, got[1].PrevHash)
	}
	if got[1].TargetID == nil || *got[1].TargetID != 5 || *got[1].Payload != `{}` {
		t.Errorf("DELETE = %+v", got[1])
	}

	rep, err := audit.Verify(context.Background(), pool, 0)
	if err != nil || !rep.OK || rep.Scanned != 3 || rep.IssuesCount != 0 {
		t.Fatalf("Verify = %+v, %v", rep, err)
	}
}

// Scritture concorrenti: con l'advisory lock la catena resta lineare (nella
// 1.x due scritture parallele possono agganciarsi alla stessa riga).
func TestIntegrazioneAuditConcorrenza(t *testing.T) {
	pool := testpg.TenantDB(t)
	h := app(pool, newUser(t, pool, "a@test.local"), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			req := httptest.NewRequest("PUT", "/api/courses/"+string(rune('1'+i%9)), strings.NewReader(`{"i":`+string(rune('0'+i%10))+`}`))
			req.Header.Set("Content-Type", "application/json")
			h.ServeHTTP(httptest.NewRecorder(), req)
		})
	}
	wg.Wait()
	rep, err := audit.Verify(context.Background(), pool, 0)
	if err != nil || !rep.OK || rep.Scanned != 40 {
		t.Fatalf("Verify = %+v, %v", rep, err)
	}
}

// La verifica riconosce manomissioni, cancellazioni e righe legacy come la 1.x.
func TestIntegrazioneAuditVerifica(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	// Una riga legacy (senza hash), poi tre righe in catena.
	if _, err := pool.Exec(ctx, `INSERT INTO audit_log (action, "targetType", path, "statusCode", "createdAt", "updatedAt")
		VALUES ('POST', 'room', '/api/structure/rooms', 201, now() - interval '1 day', now())`); err != nil {
		t.Fatal(err)
	}
	base := time.Now()
	var ids []int32
	for i := range 3 {
		id, _, err := audit.Append(ctx, pool, audit.Entry{Record: audit.Record{
			Action: "PUT", TargetType: "course", Path: "/api/courses/1", StatusCode: 200,
			Payload: audit.ObjectValue(audit.Member{Key: "n", Val: audit.NumberValue(float64(i))}),
		}}, base.Add(time.Duration(i)*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rep, err := audit.Verify(ctx, pool, 0)
	if err != nil || !rep.OK || rep.IssuesCount != 1 || rep.Issues[0].Type != audit.IssueLegacy {
		t.Fatalf("Verify = %+v, %v", rep, err)
	}
	// Con limit la scansione si ferma.
	if rep, _ := audit.Verify(ctx, pool, 2); rep.Scanned != 2 {
		t.Errorf("limit: scanned = %d", rep.Scanned)
	}
	// Payload modificato → hash_mismatch sulla riga.
	if _, err := pool.Exec(ctx, `UPDATE audit_log SET payload = '{"n":9}' WHERE id = $1`, ids[1]); err != nil {
		t.Fatal(err)
	}
	// Riga cancellata → chain_gap sulla successiva.
	if _, err := pool.Exec(ctx, `DELETE FROM audit_log WHERE id = $1`, ids[0]); err != nil {
		t.Fatal(err)
	}
	rep, err = audit.Verify(ctx, pool, 0)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, is := range rep.Issues {
		types = append(types, is.Type)
	}
	if rep.OK || rep.TamperingCount != 1 || strings.Join(types, ",") != "legacy,hash_mismatch" {
		// La riga dopo la legacy non controlla il collegamento: la cancellazione
		// della prima riga in catena non si vede, come nella 1.x.
		t.Errorf("Verify dopo manomissione = %+v", rep)
	}
	b, _ := json.Marshal(rep.Issues)
	t.Logf("anomalie: %s", b)
}
