package usersapi

import (
	"context"
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Regola 1 dell'ADR-001: nessuno agisce oltre il proprio livello. Con
// users.manage anche la Segreteria entra qui, quindi ogni scrittura su un
// utente passa da queste funzioni. Per l'amministratore non cambia nulla:
// tutte restituiscono nil, e il confronto con la 1.x (solo admin) resta
// identico.

const msgLevel = "Non puoi gestire un utente con permessi superiori ai tuoi"

func errLevel() error { return apierror.HTTP(http.StatusForbidden, msgLevel) }

// mayManage verifica che il chiamante possa agire sull'utente target.
func mayManage(ctx context.Context, q *tenantdb.Queries, caller auth.User, target tenantdb.User) error {
	if caller.IsAdmin() {
		return nil
	}
	perms, err := q.AccessPermsForUser(ctx, target.ID)
	if err != nil {
		return err
	}
	if !access.MayManage(caller, string(target.Role), perms) {
		return errLevel()
	}
	return nil
}

// mayManageIDs è mayManage per un elenco di id (operazioni in blocco); gli id
// che non esistono si ignorano, come fanno le query in blocco.
func mayManageIDs(ctx context.Context, q *tenantdb.Queries, caller auth.User, ids []int32) error {
	if caller.IsAdmin() {
		return nil
	}
	for _, id := range ids {
		u, err := q.GetUserByID(ctx, id)
		if err != nil {
			continue
		}
		if err := mayManage(ctx, q, caller, u); err != nil {
			return err
		}
	}
	return nil
}

// mayAssignRole: solo un amministratore dà il ruolo base admin.
func mayAssignRole(caller auth.User, role string) error {
	if role == auth.RoleAdmin && !caller.IsAdmin() {
		return errLevel()
	}
	return nil
}
