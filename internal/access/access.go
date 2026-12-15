// Package access è il modulo che decide l'autorizzazione per rotta della 2.0
// (ADR-001, docs/v2/ADR-001-permessi.md). Le rotte non conoscono i ruoli:
// dichiarano il permesso che richiedono con Require.
//
// Fase 0 (questa): la tabella ruolo → permessi è nel codice e riproduce
// esattamente i tre ruoli di prima (admin, docente, studente), quindi nessun
// comportamento cambia: Require(p) ammette gli stessi ruoli che prima
// ammetteva il corrispondente auth.RequireRole, con le stesse risposte (401
// «Non autenticato», 403 con i codici di account in attesa o rifiutato).
// Dalla fase 1 la tabella verrà dal database dell'istituto, senza che le
// rotte cambino.
//
// Interfaccia:
//   - Require(perm): middleware, va dopo auth.Service.Authenticate;
//   - Can(user, perm): la stessa decisione per servizi e handler;
//   - RolesFor(perm): i ruoli che hanno il permesso (per test e diagnostica).
//
// Il test guard_test.go vieta di chiamare auth.RequireRole fuori da auth e da
// questo pacchetto: è ciò che rende il modulo l'unico possessore.
package access

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// Perm è un permesso del catalogo chiuso. Si aggiunge qui, mai altrove.
type Perm string

// Catalogo della fase 0: solo i permessi che le rotte esistenti usano. Il
// catalogo completo dell'ADR (bookings.create, roles.*, gdpr.*) arriva con la
// fase 1, insieme alle rotte che ne hanno bisogno.
const (
	// BookingsManage: approvare, rifiutare, annullare in blocco, scambiare e
	// vedere le prenotazioni in attesa.
	BookingsManage Perm = "bookings.manage"
	// LoansManage: gestire gli strumenti (esportazione, importazione,
	// eliminazione e stato di gruppo).
	LoansManage Perm = "loans.manage"
	// MonteOrePropose: preparare, importare e inviare il proprio piano.
	MonteOrePropose Perm = "monteore.propose"
	// MonteOreApprove: gestione e approvazione del Monte Ore.
	MonteOreApprove Perm = "monteore.approve"
	// UsersManage: gestione degli utenti.
	UsersManage Perm = "users.manage"
	// StructureManage: sedi, aule, foto e QR.
	StructureManage Perm = "structure.manage"
	// SettingsSystem: regole, quote, avvisi, messaggistica, SSO, posta,
	// analisi, tipi. Provvisorio: la fase 1 lo separa per area.
	SettingsSystem Perm = "settings.system"
	// AuditView: consultare l'audit.
	AuditView Perm = "audit.view"
)

// Catalog restituisce i permessi del catalogo, in ordine stabile.
func Catalog() []Perm {
	return []Perm{
		BookingsManage, LoansManage, MonteOrePropose, MonteOreApprove,
		UsersManage, StructureManage, SettingsSystem, AuditView,
	}
}

// grants è la tabella ruolo → permessi della fase 0. L'admin ha tutto,
// compreso MonteOrePropose perché `RequireRole(docente, admin)` lo
// ammetteva; la regola «solo se docente» è della fase 1.
var grants = map[string][]Perm{
	auth.RoleAdmin:    Catalog(),
	auth.RoleDocente:  {MonteOrePropose},
	auth.RoleStudente: {},
}

// roleOrder fissa l'ordine di RolesFor, così il risultato è deterministico.
var roleOrder = []string{auth.RoleAdmin, auth.RoleDocente, auth.RoleStudente}

// RolesFor restituisce i ruoli che hanno il permesso, in ordine stabile
// (admin, docente, studente). Vuoto se il permesso non è nel catalogo.
func RolesFor(p Perm) []string {
	var out []string
	for _, role := range roleOrder {
		if slices.Contains(grants[role], p) {
			out = append(out, role)
		}
	}
	return out
}

// Require lascia passare chi ha il permesso. Con un permesso fuori dal
// catalogo va in panic al montaggio della rotta (deny by default: una rotta
// con un permesso inesistente non deve partire).
func Require(p Perm) func(http.Handler) http.Handler {
	roles := RolesFor(p)
	if len(roles) == 0 {
		panic(fmt.Sprintf("access: permesso %q non presente nel catalogo o senza ruoli", p))
	}
	return auth.RequireRole(roles...)
}

// Can dice se l'utente ha il permesso. Come Require, un admin non approvato
// non ha i poteri di admin (1.23.2). Non controlla lo stato degli altri
// ruoli: lo fanno RequireApproved e RequireCompleteProfile.
func Can(u auth.User, p Perm) bool {
	if u.Role == auth.RoleAdmin && !u.IsAdmin() {
		return false
	}
	return slices.Contains(grants[u.Role], p)
}
