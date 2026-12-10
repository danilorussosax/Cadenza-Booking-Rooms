// Package reqctx porta nel contesto di una richiesta la connessione al
// database dell'istituto risolto (cadenza_<id>).
//
// Il middleware di composizione del core prende una connessione dal pool del
// tenant (platform.PoolManager) dopo tenancy.Resolve e la mette qui; gli
// handler la leggono con Queries o TenantDB. Nessun handler apre connessioni
// da sé e nessuno conosce il DSN: così un handler non può raggiungere il
// database di un altro istituto.
package reqctx

import (
	"context"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

type dbKey struct{}

// WithTenantDB restituisce un contesto che porta db. db nil non cambia nulla.
func WithTenantDB(ctx context.Context, db tenantdb.DBTX) context.Context {
	if db == nil {
		return ctx
	}
	return context.WithValue(ctx, dbKey{}, db)
}

// TenantDB restituisce la connessione al database dell'istituto della richiesta.
func TenantDB(ctx context.Context) (tenantdb.DBTX, bool) {
	db, ok := ctx.Value(dbKey{}).(tenantdb.DBTX)
	return db, ok && db != nil
}

// Queries restituisce le query sqlc legate al database dell'istituto.
func Queries(ctx context.Context) (*tenantdb.Queries, bool) {
	db, ok := TenantDB(ctx)
	if !ok {
		return nil, false
	}
	return tenantdb.New(db), true
}
