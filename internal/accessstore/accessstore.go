// Package accessstore tiene allineati i ruoli configurabili degli utenti con i
// gruppi SSO (ADR-001, fase 3). Sta a parte da internal/access, che è logica
// pura e non conosce il database.
package accessstore

import (
	"context"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// NormalizeGroup porta il nome di un gruppo alla forma con cui si confronta
// (minuscole, senza spazi ai lati): la stessa di oauth.ResolveRole.
func NormalizeGroup(name string) string {
	g := strings.ToLower(strings.TrimSpace(name))
	// Unità organizzativa Google ("/Docenti/"): senza la "/" finale, come le
	// voci che l'accesso ricava dal percorso dell'utente.
	if strings.HasPrefix(g, "/") {
		if g = strings.TrimRight(g, "/"); g == "" {
			g = "/"
		}
	}
	return g
}

// SyncGroupRoles riallinea i ruoli che i gruppi danno all'utente: aggiunge
// quelli dei suoi gruppi e toglie quelli dati in passato da un gruppo che non ha
// più. Le assegnazioni fatte a mano dall'amministratore non si toccano.
// groups = i gruppi letti dal provider (nil: non letti, nulla da fare).
func SyncGroupRoles(ctx context.Context, q *tenantdb.Queries, userID int32, groups []string) error {
	if groups == nil {
		return nil
	}
	norm := make([]string, 0, len(groups))
	seen := map[string]bool{}
	for _, g := range groups {
		n := NormalizeGroup(g)
		if n != "" && !seen[n] {
			seen[n] = true
			norm = append(norm, n)
		}
	}
	keep, err := q.AccessRoleIDsForGroups(ctx, norm)
	if err != nil {
		return err
	}
	if keep == nil {
		keep = []int32{}
	}
	if err := q.AccessDeleteSSOUserRoles(ctx, tenantdb.AccessDeleteSSOUserRolesParams{UserID: userID, Keep: keep}); err != nil {
		return err
	}
	for _, id := range keep {
		if err := q.AccessInsertSSOUserRole(ctx, tenantdb.AccessInsertSSOUserRoleParams{UserId: userID, RoleId: id}); err != nil {
			return err
		}
	}
	return nil
}
