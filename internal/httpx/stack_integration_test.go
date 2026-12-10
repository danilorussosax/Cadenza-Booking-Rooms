package httpx

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/platform"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// sharedPool presta il pool del test al PoolManager senza farglielo chiudere
// (lo chiude testpg a fine test).
type sharedPool struct{ *pgxpool.Pool }

func (sharedPool) Close() {}

// Catena completa su PostgreSQL vero: Resolve → PoolManager → authstore.
func TestIntegrazioneStack(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()

	var activeID, deletedID int32
	err := pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", role, status, "isActive",
			"twoFaEnabled", "createdAt", "updatedAt")
		VALUES ('docente@test.local', 'Doc', 'E2E', 'docente', 'approved', true, false, now(), now())
		RETURNING id`).Scan(&activeID)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt", "deletedAt")
		VALUES ('cancellato@test.local', 'C', 'C', now(), now(), now()) RETURNING id`).Scan(&deletedID)
	if err != nil {
		t.Fatal(err)
	}

	pm, err := platform.NewPoolManager(func(context.Context, uuid.UUID) (platform.TenantPool[*pgxpool.Conn], error) {
		return sharedPool{pool}, nil
	}, platform.PoolConfig{MaxConns: 2, MaxConnsPerTenant: 1, AcquireTimeout: 200 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pm.Close(context.Background()) })

	d, _ := tenancy.ParseDomain("localhost")
	tn, err := tenancy.New(tenancy.Spec{ID: tenantID, Slug: "e2e", Status: tenancy.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	reg, _ := tenancy.NewStaticRegistry(d, tn)
	svc, _ := auth.New(auth.Config{Secret: []byte("segreto-di-test")})
	stack, err := NewStack(Options{Registry: reg, Tenancy: tenancy.Options{Domain: d}, Conns: PoolConns(pm), Auth: svc})
	if err != nil {
		t.Fatal(err)
	}

	hold := make(chan struct{})
	held := make(chan struct{})
	rt := NewRouter(stack)
	rt.Authenticated("GET /api/privata", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, ok := reqctx.Queries(r.Context())
		if !ok {
			http.Error(w, "nessun DB", http.StatusInternalServerError)
			return
		}
		id, _ := auth.IdentityFromContext(r.Context())
		u, err := q.GetUserByID(r.Context(), int32(id.User.ID))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"email": u.Email})
	}))
	rt.Public("GET /api/tieni", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(held)
		<-hold
	}))
	h := rt.Handler()

	token := func(id int32, version int64) string {
		tok, err := svc.Sign(auth.User{ID: int64(id), Email: "x@test.local", Role: auth.RoleDocente, TokenVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}

	r := serve(t, h, "e2e.localhost", "/api/privata", token(activeID, 0))
	if r.status != http.StatusOK || r.body["email"] != "docente@test.local" {
		t.Fatalf("utente valido = %d %s", r.status, r.raw)
	}
	if r := serve(t, h, "e2e.localhost", "/api/privata", ""); r.status != http.StatusUnauthorized {
		t.Errorf("senza token = %d %s", r.status, r.raw)
	}
	if r := serve(t, h, "e2e.localhost", "/api/privata", token(deletedID, 0)); r.status != http.StatusUnauthorized ||
		r.body["error"] != "Utente non valido o disabilitato" {
		t.Errorf("utente cancellato = %d %s", r.status, r.raw)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET "tokenVersion" = 1 WHERE id = $1`, activeID); err != nil {
		t.Fatal(err)
	}
	if r := serve(t, h, "e2e.localhost", "/api/privata", token(activeID, 0)); r.status != http.StatusUnauthorized ||
		r.body["code"] != auth.CodeTokenRevoked {
		t.Errorf("token revocato = %d %s", r.status, r.raw)
	}
	if r := serve(t, h, "ignoto.localhost", "/api/privata", token(activeID, 1)); r.status != http.StatusNotFound ||
		r.body["code"] != tenancy.CodeTenantNotFound {
		t.Errorf("host sconosciuto = %d %s", r.status, r.raw)
	}
	if s := pm.Stats(); s.InUse != 0 {
		t.Errorf("connessioni ancora in prestito: %d", s.InUse)
	}

	// Con il tetto per tenant occupato la richiesta successiva aspetta
	// AcquireTimeout e poi riceve 503, senza restare appesa.
	done := make(chan struct{})
	go func() {
		defer close(done)
		serve(t, h, "e2e.localhost", "/api/tieni", "")
	}()
	<-held
	start := time.Now()
	r = serve(t, h, "e2e.localhost", "/api/privata", token(activeID, 1))
	if r.status != http.StatusServiceUnavailable || r.header.Get("Retry-After") == "" {
		t.Errorf("pool saturo = %d %s", r.status, r.raw)
	}
	if el := time.Since(start); el > 2*time.Second {
		t.Errorf("attesa %s oltre il timeout", el)
	}
	close(hold)
	<-done
	if s := pm.Stats(); s.InUse != 0 {
		t.Errorf("connessioni ancora in prestito: %d", s.InUse)
	}
}
