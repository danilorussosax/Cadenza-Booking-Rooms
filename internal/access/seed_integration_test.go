package access_test

import (
	"context"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// TestRuoliDiSistemaUsanoSoloPermessiDelCatalogo: la migrazione 00004 scrive
// i permessi dei ruoli di sistema come testo; qui si verifica che siano tutti
// permessi concedibili del catalogo nel codice.
func TestRuoliDiSistemaUsanoSoloPermessiDelCatalogo(t *testing.T) {
	pool := testpg.TenantDB(t)
	rows, err := pool.Query(context.Background(),
		`SELECT r.key, rp.perm FROM access_roles r JOIN access_role_perms rp ON rp."roleId" = r.id WHERE r."isSystem"`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var key, perm string
		if err := rows.Scan(&key, &perm); err != nil {
			t.Fatal(err)
		}
		n++
		if !access.Grantable(access.Perm(perm)) {
			t.Errorf("il ruolo di sistema %s ha %q, che non è un permesso concedibile del catalogo", key, perm)
		}
	}
	if n == 0 {
		t.Fatal("nessun permesso nei ruoli di sistema: la migrazione 00004 non li ha inseriti")
	}
}
