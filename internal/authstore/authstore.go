// Package authstore collega internal/auth al database dell'istituto: carica
// gli utenti con le query sqlc (internal/store/tenantdb) e li traduce nella
// vista auth.User che serve all'autenticazione.
//
// Lo Store non conosce pool né DSN: legge la connessione del tenant dal
// contesto della richiesta (reqctx.TenantDB), messa dal middleware di
// composizione dopo tenancy.Resolve. Così lo stesso Store serve tutti gli
// istituti e non può leggere il database di un altro.
package authstore

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// ErrNoTenantDB: nel contesto non c'è la connessione del tenant. È un errore
// di cablaggio (handler montato senza il middleware di composizione), non
// una condizione di runtime: Authenticate lo trasforma in 500.
var ErrNoTenantDB = errors.New("authstore: nessuna connessione al database del tenant nel contesto")

// Store implementa auth.UserStore sul database del tenant della richiesta.
// Il valore zero è pronto all'uso.
type Store struct{}

var _ auth.UserStore = Store{}

// UserByID implementa auth.UserStore: utente assente, cancellato
// logicamente ("deletedAt") o con id fuori dall'intervallo della colonna →
// auth.ErrUserNotFound.
func (Store) UserByID(ctx context.Context, id int64) (*auth.User, error) {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return nil, ErrNoTenantDB
	}
	if id <= 0 || id > math.MaxInt32 {
		return nil, auth.ErrUserNotFound
	}
	row, err := q.GetUserByID(ctx, int32(id))
	u, err := mapResult(row, err)
	if err != nil {
		return nil, err
	}
	// Permessi dei ruoli configurabili (ADR-001): una query per richiesta,
	// così una revoca vale dalla richiesta successiva (non stanno nel JWT).
	perms, err := q.AccessPermsForUser(ctx, int32(id))
	if err != nil {
		return nil, fmt.Errorf("authstore: lettura permessi: %w", err)
	}
	u.Perms = perms
	if len(perms) > 0 {
		since, err := q.AccessPermsSince(ctx, int32(id))
		if err != nil {
			return nil, fmt.Errorf("authstore: lettura data dei ruoli: %w", err)
		}
		if since.Valid {
			u.PermsSince = since.Time
		}
	}
	return u, nil
}

// UserByEmail carica l'utente per email esatta (già normalizzata dal
// chiamante, trim + minuscole come la 1.x) e restituisce anche la riga
// completa, che serve al login per l'hash della password e i campi di blocco.
func (Store) UserByEmail(ctx context.Context, email string) (*auth.User, tenantdb.User, error) {
	q, ok := reqctx.Queries(ctx)
	if !ok {
		return nil, tenantdb.User{}, ErrNoTenantDB
	}
	row, err := q.GetUserByEmail(ctx, email)
	u, err := mapResult(row, err)
	if err != nil {
		return nil, tenantdb.User{}, err
	}
	return u, row, nil
}

func mapResult(row tenantdb.User, err error) (*auth.User, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("authstore: lettura utente: %w", err)
	}
	u := ToAuthUser(row)
	return &u, nil
}

// ToAuthUser traduce la riga users della 1.x nella vista dell'autenticazione.
// Le colonne NULL seguono la semantica di Node: isActive NULL vale false
// (!user.isActive), matricola NULL vale "", courseId NULL vale nil.
func ToAuthUser(r tenantdb.User) auth.User {
	u := auth.User{
		ID:               int64(r.ID),
		Email:            r.Email,
		Role:             string(r.Role),
		Status:           string(r.Status),
		IsActive:         r.IsActive != nil && *r.IsActive,
		TokenVersion:     int64(r.TokenVersion),
		TwoFAEnabled:     r.TwoFaEnabled,
		TwoFAActivatedAt: r.TwoFaActivatedAt,
		CreatedAt:        r.CreatedAt,
	}
	if r.Matricola != nil {
		u.Matricola = *r.Matricola
	}
	if r.CourseId != nil {
		id := int64(*r.CourseId)
		u.CourseID = &id
	}
	return u
}
