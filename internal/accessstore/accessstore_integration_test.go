package accessstore_test

import (
	"context"
	"slices"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/accessstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestNormalizeGroup(t *testing.T) {
	for in, want := range map[string]string{"  Segreteria ": "segreteria", "DOCENTI": "docenti", "": ""} {
		if got := accessstore.NormalizeGroup(in); got != want {
			t.Errorf("NormalizeGroup(%q) = %q, voglio %q", in, got, want)
		}
	}
}

func TestIntegrazioneSyncGroupRoles(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	q := tenantdb.New(pool)
	var uid int32
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", role, status, "createdAt", "updatedAt")
		VALUES ('u@test.local', 'U', 'U', 'docente', 'approved', now(), now()) RETURNING id`).Scan(&uid); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]string{{"segreteria", "segreteria"}, {"direzione", "delegato"}, {"direzione", "segreteria"}} {
		if _, err := pool.Exec(ctx, `INSERT INTO access_group_roles ("groupName", "roleId") SELECT $1, id FROM access_roles WHERE key = $2`, m[0], m[1]); err != nil {
			t.Fatal(err)
		}
	}
	keys := func() []string {
		rows, err := pool.Query(ctx, `SELECT r.key || ':' || ur.source FROM access_user_roles ur JOIN access_roles r ON r.id = ur."roleId"
			WHERE ur."userId" = $1 ORDER BY 1`, uid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}
	sync := func(groups []string) {
		t.Helper()
		if err := accessstore.SyncGroupRoles(ctx, q, uid, groups); err != nil {
			t.Fatal(err)
		}
	}

	sync([]string{"Direzione"})
	if got, want := keys(), []string{"delegato:sso", "segreteria:sso"}; !slices.Equal(got, want) {
		t.Fatalf("con Direzione: %v, voglio %v", got, want)
	}
	// Un gruppo in meno toglie solo i ruoli che dava lui.
	sync([]string{" SEGRETERIA "})
	if got, want := keys(), []string{"segreteria:sso"}; !slices.Equal(got, want) {
		t.Fatalf("con Segreteria: %v, voglio %v", got, want)
	}
	sync([]string{"altro"})
	if got := keys(); len(got) != 0 {
		t.Fatalf("senza gruppi mappati: %v", got)
	}
	// Un ruolo manuale resta, e un ruolo sso non lo declassa a sso.
	if _, err := pool.Exec(ctx, `INSERT INTO access_user_roles ("userId", "roleId") SELECT $1, id FROM access_roles WHERE key = 'segreteria'`, uid); err != nil {
		t.Fatal(err)
	}
	sync([]string{"segreteria"})
	if got, want := keys(), []string{"segreteria:manual"}; !slices.Equal(got, want) {
		t.Fatalf("manuale + gruppo: %v, voglio %v", got, want)
	}
	sync([]string{})
	if got, want := keys(), []string{"segreteria:manual"}; !slices.Equal(got, want) {
		t.Fatalf("il ruolo manuale resta senza gruppi: %v", got)
	}
	// nil = gruppi non letti: non si cambia nulla.
	sync(nil)
	if got, want := keys(), []string{"segreteria:manual"}; !slices.Equal(got, want) {
		t.Fatalf("gruppi non letti: %v", got)
	}
}
