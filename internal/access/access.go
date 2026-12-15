// Package access è il modulo che decide l'autorizzazione per rotta della 2.0
// (ADR-001, docs/v2/ADR-001-permessi.md). Le rotte non conoscono i ruoli:
// dichiarano il permesso che richiedono con Require.
//
// Un utente ha un permesso se lo ha il suo ruolo base (tabella grants, nel
// codice: riproduce i tre ruoli della 1.x, quindi chi non ha ruoli
// aggiuntivi non vede nessun cambiamento) oppure se lo ha uno dei ruoli
// configurabili che l'amministratore gli ha assegnato (auth.User.Perms,
// caricati dal database dell'istituto a ogni richiesta). Require(p) dà le
// stesse risposte di auth.RequireRole: 401 «Non autenticato», 403 con i
// codici di account in attesa o rifiutato per l'admin.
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

// Catalogo dei permessi che le rotte e il dominio usano oggi. Quelli
// dell'ADR non ancora cablati (bookings.create, gdpr.*) arrivano insieme al
// codice che li controlla.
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
	// RolesAssign: assegnare i ruoli agli utenti, senza mai poter dare più di
	// quanto si ha.
	RolesAssign Perm = "roles.assign"
	// RolesManage: creare e modificare i ruoli. Solo l'amministratore (ruolo
	// base admin): non si può inserire in un ruolo configurabile.
	RolesManage Perm = "roles.manage"
)

// Catalog restituisce i permessi del catalogo, in ordine stabile.
func Catalog() []Perm {
	return []Perm{
		BookingsManage, LoansManage, MonteOrePropose, MonteOreApprove,
		UsersManage, StructureManage, SettingsSystem, AuditView,
		RolesAssign, RolesManage,
	}
}

// Valid dice se p è nel catalogo.
func Valid(p Perm) bool { return slices.Contains(Catalog(), p) }

// Grantable dice se p si può inserire in un ruolo configurabile. RolesManage
// no: chi gestisce i ruoli è sempre e solo l'amministratore, altrimenti un
// ruolo potrebbe darsi da sé qualunque permesso.
func Grantable(p Perm) bool { return Valid(p) && p != RolesManage }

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
	return auth.RequireCheck(func(u auth.User) bool { return Can(u, p) }, slices.Contains(roles, auth.RoleAdmin))
}

// Can dice se l'utente ha il permesso. Un admin non approvato non ha i poteri
// di admin (1.23.2). I permessi dei ruoli configurabili valgono solo per un
// account approvato e mai per RolesManage. Non controlla lo stato degli altri
// ruoli base: lo fanno RequireApproved e RequireCompleteProfile.
func Can(u auth.User, p Perm) bool {
	if u.Role == auth.RoleAdmin && !u.IsAdmin() {
		return false
	}
	if slices.Contains(grants[u.Role], p) {
		return true
	}
	return Grantable(p) && u.Status == auth.StatusApproved && slices.Contains(u.Perms, string(p))
}

// MayManage dice se l'attore può agire (modificare, disattivare, cambiare la
// password, eliminare) su un utente con quel ruolo base e quei permessi
// aggiuntivi. Regola 1 dell'ADR-001: nessuno agisce oltre il proprio livello.
//
//   - l'amministratore agisce su tutti;
//   - chi non lo è non agisce mai su un amministratore;
//   - né su chi ha un permesso aggiuntivo che l'attore non ha: altrimenti
//     una Segreteria cambierebbe la password a un Delegato e ne prenderebbe
//     i poteri.
//
// Si confrontano solo i permessi aggiuntivi: quelli del ruolo base (docente,
// studente) non contano, così la Segreteria gestisce docenti e studenti.
func MayManage(actor auth.User, targetRole string, targetPerms []string) bool {
	if actor.IsAdmin() {
		return true
	}
	if targetRole == auth.RoleAdmin {
		return false
	}
	for _, p := range targetPerms {
		if !Can(actor, Perm(p)) {
			return false
		}
	}
	return true
}

// CanGrant dice se l'attore può assegnare (o togliere) un ruolo configurabile
// con quei permessi. Serve roles.assign e, se non è amministratore, il ruolo
// deve contenere solo permessi concedibili che l'attore ha e non può coprire
// tutti i permessi che l'attore stesso ha ricevuto da ruoli: un Delegato
// assegna la Segreteria, non un altro Delegato.
func CanGrant(actor auth.User, rolePerms []string) bool {
	if !Can(actor, RolesAssign) {
		return false
	}
	given := map[string]bool{}
	for _, p := range rolePerms {
		if !Grantable(Perm(p)) {
			return false
		}
		given[p] = true
	}
	if actor.IsAdmin() {
		return true
	}
	for p := range given {
		if !Can(actor, Perm(p)) {
			return false
		}
	}
	// Non deve coprire tutto ciò che l'attore ha da ruoli: sarebbe un suo pari.
	covers := true
	for _, p := range actor.Perms {
		if Grantable(Perm(p)) && !given[p] {
			covers = false
			break
		}
	}
	return !covers
}

// sensibili sono i permessi che rendono obbligatorio il 2FA (ADR-001, regola
// 5): chi gestisce utenti e ruoli, decide il Monte Ore o cambia le
// impostazioni di sistema è un bersaglio quanto un admin.
var sensibili = []Perm{UsersManage, MonteOreApprove, RolesAssign, RolesManage, SettingsSystem}

// RequiresTwoFA dice se l'utente deve avere il 2FA attivo: gli admin
// approvati (come nella 1.x) e chi ha un permesso sensibile da un ruolo
// configurabile. È il Config.TwoFARequired di auth.
func RequiresTwoFA(u auth.User) bool {
	if u.IsAdmin() {
		return true
	}
	for _, p := range sensibili {
		if Grantable(p) && Can(u, p) && slices.Contains(u.Perms, string(p)) {
			return true
		}
	}
	return false
}

// Granted restituisce i permessi del catalogo che l'utente ha, in ordine
// stabile. È ciò che l'interfaccia usa per abilitare voci e pulsanti: il
// server decide, il client mostra.
func Granted(u auth.User) []Perm {
	out := []Perm{}
	for _, p := range Catalog() {
		if Can(u, p) {
			out = append(out, p)
		}
	}
	return out
}

// HasAdminArea dice se l'utente ha almeno un permesso dell'area di
// amministrazione (qualunque permesso tranne quello, comune ai docenti, di
// proporre il proprio Monte Ore): serve a mostrargli il manuale
// dell'amministratore.
func HasAdminArea(u auth.User) bool {
	for _, p := range Catalog() {
		if p != MonteOrePropose && Can(u, p) {
			return true
		}
	}
	return false
}
