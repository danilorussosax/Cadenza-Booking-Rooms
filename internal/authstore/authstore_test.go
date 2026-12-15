package authstore

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

func TestToAuthUserNull(t *testing.T) {
	created := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	u := ToAuthUser(tenantdb.User{
		ID: 7, Email: "a@test.local", Role: tenantdb.EnumUsersRoleStudente, Status: tenantdb.EnumUsersStatusPending,
		TokenVersion: 3, CreatedAt: created,
	})
	if u.ID != 7 || u.Email != "a@test.local" || u.Role != auth.RoleStudente || u.Status != auth.StatusPending ||
		u.TokenVersion != 3 || !u.CreatedAt.Equal(created) {
		t.Errorf("mappatura = %+v", u)
	}
	// NULL come in Node: isActive NULL → false, matricola "" e corso nil.
	if u.IsActive || u.Matricola != "" || u.CourseID != nil || u.TwoFAEnabled || u.TwoFAActivatedAt != nil {
		t.Errorf("colonne NULL = %+v", u)
	}

	active, mat, course, at := true, "STU001", int32(4), created.Add(time.Hour)
	u = ToAuthUser(tenantdb.User{ID: 8, IsActive: &active, Matricola: &mat, CourseId: &course,
		TwoFaEnabled: true, TwoFaActivatedAt: &at, Role: tenantdb.EnumUsersRoleAdmin,
		Status: tenantdb.EnumUsersStatusApproved})
	if !u.IsActive || u.Matricola != "STU001" || u.CourseID == nil || *u.CourseID != 4 ||
		!u.TwoFAEnabled || u.TwoFAActivatedAt == nil || !u.IsAdmin() {
		t.Errorf("colonne valorizzate = %+v", u)
	}
}

func TestSenzaDBNelContesto(t *testing.T) {
	if _, err := (Store{}).UserByID(context.Background(), 1); !errors.Is(err, ErrNoTenantDB) {
		t.Errorf("UserByID: err = %v, want ErrNoTenantDB", err)
	}
	if _, _, err := (Store{}).UserByEmail(context.Background(), "a@test.local"); !errors.Is(err, ErrNoTenantDB) {
		t.Errorf("UserByEmail: err = %v, want ErrNoTenantDB", err)
	}
}

func TestIntegrazioneStore(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	var courseID, id, deleted int32
	if err := pool.QueryRow(ctx, `INSERT INTO courses (code, name, "createdAt", "updatedAt")
		VALUES ('PIA', 'Pianoforte', now(), now()) RETURNING id`).Scan(&courseID); err != nil {
		t.Fatal(err)
	}
	err := pool.QueryRow(ctx, `INSERT INTO users (email, "passwordHash", "firstName", "lastName", role, status,
			matricola, "courseId", "tokenVersion", "createdAt", "updatedAt")
		VALUES ('studente@test.local', 'hash', 'S', 'E', 'studente', 'approved', 'STU001', $1, 2, now(), now())
		RETURNING id`, courseID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	err = pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", "createdAt", "updatedAt", "deletedAt")
		VALUES ('via@test.local', 'V', 'V', now(), now(), now()) RETURNING id`).Scan(&deleted)
	if err != nil {
		t.Fatal(err)
	}

	ctx = reqctx.WithTenantDB(ctx, pool)
	s := Store{}
	u, err := s.UserByID(ctx, int64(id))
	if err != nil {
		t.Fatal(err)
	}
	// isActive ha default true nello schema della 1.x.
	if u.Email != "studente@test.local" || u.Role != auth.RoleStudente || u.Status != auth.StatusApproved ||
		!u.IsActive || u.Matricola != "STU001" || u.CourseID == nil || *u.CourseID != int64(courseID) ||
		u.TokenVersion != 2 {
		t.Errorf("utente = %+v", u)
	}

	for _, bad := range []int64{int64(deleted), 999_999, 0, -1, math.MaxInt32 + 1} {
		if _, err := s.UserByID(ctx, bad); !errors.Is(err, auth.ErrUserNotFound) {
			t.Errorf("UserByID(%d): err = %v, want ErrUserNotFound", bad, err)
		}
	}

	u, row, err := s.UserByEmail(ctx, "studente@test.local")
	if err != nil || u.ID != int64(id) || row.PasswordHash == nil || *row.PasswordHash != "hash" {
		t.Errorf("UserByEmail = %+v, %v", u, err)
	}
	for _, bad := range []string{"via@test.local", "STUDENTE@test.local", "nessuno@test.local"} {
		if _, _, err := s.UserByEmail(ctx, bad); !errors.Is(err, auth.ErrUserNotFound) {
			t.Errorf("UserByEmail(%q): err = %v, want ErrUserNotFound", bad, err)
		}
	}
}

// TestIntegrazionePermessiDeiRuoli: i permessi dei ruoli assegnati arrivano in
// auth.User.Perms a ogni lettura e una revoca vale dalla lettura successiva.
func TestIntegrazionePermessiDeiRuoli(t *testing.T) {
	pool := testpg.TenantDB(t)
	ctx := context.Background()
	var id int32
	if err := pool.QueryRow(ctx, `INSERT INTO users (email, "firstName", "lastName", role, status, "createdAt", "updatedAt")
		VALUES ('seg@test.local', 'S', 'G', 'docente', 'approved', now(), now()) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	ctx = reqctx.WithTenantDB(ctx, pool)

	u, err := (Store{}).UserByID(ctx, int64(id))
	if err != nil || len(u.Perms) != 0 {
		t.Fatalf("senza ruoli: Perms = %v, err = %v", u.Perms, err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO access_user_roles ("userId", "roleId")
		SELECT $1, id FROM access_roles WHERE key = 'segreteria'`, id); err != nil {
		t.Fatal(err)
	}
	u, err = (Store{}).UserByID(ctx, int64(id))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"bookings.manage": true, "loans.manage": true, "users.manage": true}
	if len(u.Perms) != len(want) {
		t.Fatalf("Perms = %v, voglio %v", u.Perms, want)
	}
	for _, p := range u.Perms {
		if !want[p] {
			t.Errorf("permesso inatteso %q", p)
		}
	}

	if _, err := pool.Exec(ctx, `DELETE FROM access_user_roles WHERE "userId" = $1`, id); err != nil {
		t.Fatal(err)
	}
	if u, _ = (Store{}).UserByID(ctx, int64(id)); len(u.Perms) != 0 {
		t.Errorf("dopo la revoca: Perms = %v, voglio vuoto", u.Perms)
	}
}
