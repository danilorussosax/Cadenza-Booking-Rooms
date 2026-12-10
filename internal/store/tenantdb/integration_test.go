package tenantdb_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Le query sqlc girano sullo schema reale della 1.x: un utente cancellato
// logicamente ("deletedAt") non esiste per l'applicazione.
func TestIntegrazioneGetUserByID(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	var id, deleted int32
	err := pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt")
		VALUES ('a@test.local', 'A', 'Uno', now(), now()) RETURNING id`).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt", "deletedAt")
		VALUES ('b@test.local', 'B', 'Due', now(), now(), now()) RETURNING id`).Scan(&deleted)
	if err != nil {
		t.Fatal(err)
	}

	q := tenantdb.New(pool)
	u, err := q.GetUserByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if u.Email != "a@test.local" || u.Role != tenantdb.EnumUsersRoleStudente || u.Status != tenantdb.EnumUsersStatusPending {
		t.Errorf("utente = %+v (default della 1.x: studente, pending)", u)
	}
	if _, err := q.GetUserByID(ctx, deleted); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("utente cancellato: err = %v, atteso pgx.ErrNoRows", err)
	}
}
