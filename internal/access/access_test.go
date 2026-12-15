package access_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
)

// sito è un punto di montaggio di auth.RequireRole come era prima della fase
// 0 (ADR-001): il permesso che oggi lo sostituisce e i ruoli che ammetteva.
type sito struct {
	nome     string
	perm     access.Perm
	vecchi   []string
	soloAdmn bool
}

// siti elenca i 12 punti di montaggio sostituiti, con i ruoli di allora.
var siti = []sito{
	{"bookingsapi adminOnly", access.BookingsManage, []string{auth.RoleAdmin}, true},
	{"bookingsextraapi adminOnly", access.BookingsManage, []string{auth.RoleAdmin}, true},
	{"loansapi admin", access.LoansManage, []string{auth.RoleAdmin}, true},
	{"usersapi admin", access.UsersManage, []string{auth.RoleAdmin}, true},
	{"auditapi admin", access.AuditView, []string{auth.RoleAdmin}, true},
	{"monteoreadminapi route", access.MonteOreApprove, []string{auth.RoleAdmin}, true},
	{"monteoreapi teacher", access.MonteOrePropose, []string{auth.RoleDocente, auth.RoleAdmin}, false},
	{"structureapi write", access.StructureManage, []string{auth.RoleAdmin}, true},
	{"structureapi images", access.StructureManage, []string{auth.RoleAdmin}, true},
	{"structureapi reads_extra", access.StructureManage, []string{auth.RoleAdmin}, true},
	{"configkit Routes.Admin", access.SettingsSystem, []string{auth.RoleAdmin}, true},
}

type risposta struct {
	status int
	body   string
	passo  bool
}

// esegui passa una richiesta dal middleware, con o senza identità.
func esegui(mw func(http.Handler) http.Handler, u *auth.User) risposta {
	passo := false
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		passo = true
		w.WriteHeader(http.StatusNoContent)
	}))
	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	if u != nil {
		r = r.WithContext(auth.ContextWithIdentity(r.Context(), auth.Identity{User: *u}))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return risposta{w.Code, w.Body.String(), passo}
}

// utenti copre ogni ruolo per ogni stato, più l'assenza di identità (nil).
func utenti() map[string]*auth.User {
	out := map[string]*auth.User{"anonimo": nil}
	for _, role := range []string{auth.RoleAdmin, auth.RoleDocente, auth.RoleStudente} {
		for _, st := range []string{auth.StatusApproved, auth.StatusPending, auth.StatusRejected} {
			out[role+"/"+st] = &auth.User{ID: 1, Role: role, Status: st, IsActive: true}
		}
	}
	return out
}

// TestEquivalenzaConRequireRole è il cuore della fase 0: per ogni punto di
// montaggio e per ogni utente, access.Require dà la stessa risposta che dava
// auth.RequireRole (stato HTTP, corpo, passaggio all'handler).
func TestEquivalenzaConRequireRole(t *testing.T) {
	for _, s := range siti {
		for nome, u := range utenti() {
			t.Run(s.nome+"/"+nome, func(t *testing.T) {
				vecchio := esegui(auth.RequireRole(s.vecchi...), u)
				nuovo := esegui(access.Require(s.perm), u)
				if vecchio != nuovo {
					t.Fatalf("access.Require(%s) = %+v, RequireRole%v = %+v", s.perm, nuovo, s.vecchi, vecchio)
				}
			})
		}
	}
}

// TestCanCoerenteConRequire: Can e Require non possono mai divergere
// sull'accesso, per nessun ruolo e stato.
func TestCanCoerenteConRequire(t *testing.T) {
	for _, p := range access.Catalog() {
		for nome, u := range utenti() {
			if u == nil {
				continue
			}
			passa := esegui(access.Require(p), u).passo
			if got := access.Can(*u, p); got != passa {
				t.Errorf("%s per %s: Can=%v ma Require passa=%v", p, nome, got, passa)
			}
		}
	}
}

// TestSoloAdminDoveServe: dove prima ammetteva solo admin, un docente e uno
// studente non passano e un admin non approvato nemmeno.
func TestSoloAdminDoveServe(t *testing.T) {
	for _, s := range siti {
		if !s.soloAdmn {
			continue
		}
		for _, role := range []string{auth.RoleDocente, auth.RoleStudente} {
			if esegui(access.Require(s.perm), &auth.User{Role: role, Status: auth.StatusApproved}).passo {
				t.Errorf("%s: %s non dovrebbe passare", s.nome, role)
			}
		}
		for _, st := range []string{auth.StatusPending, auth.StatusRejected} {
			if esegui(access.Require(s.perm), &auth.User{Role: auth.RoleAdmin, Status: st}).passo {
				t.Errorf("%s: un admin %s non dovrebbe passare", s.nome, st)
			}
		}
	}
}

func TestCatalogoCoerente(t *testing.T) {
	visti := map[access.Perm]bool{}
	for _, p := range access.Catalog() {
		if visti[p] {
			t.Errorf("permesso duplicato: %s", p)
		}
		visti[p] = true
		if len(access.RolesFor(p)) == 0 {
			t.Errorf("%s non ha nessun ruolo: Require andrebbe in panic", p)
		}
		if !slices.Contains(access.RolesFor(p), auth.RoleAdmin) {
			t.Errorf("%s: l'admin deve avere ogni permesso del catalogo", p)
		}
	}
	// Ogni permesso usato dai siti è nel catalogo.
	for _, s := range siti {
		if !visti[s.perm] {
			t.Errorf("%s usa %s, che non è nel catalogo", s.nome, s.perm)
		}
	}
}

func TestRolesForOrdineStabile(t *testing.T) {
	want := []string{auth.RoleAdmin, auth.RoleDocente}
	if got := access.RolesFor(access.MonteOrePropose); !slices.Equal(got, want) {
		t.Fatalf("RolesFor(MonteOrePropose) = %v, voglio %v", got, want)
	}
	if got := access.RolesFor("non.esiste"); len(got) != 0 {
		t.Fatalf("RolesFor di un permesso sconosciuto = %v, voglio vuoto", got)
	}
}

func TestRequirePermessoSconosciutoPanic(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Require con un permesso fuori dal catalogo deve andare in panic")
		}
	}()
	access.Require("non.esiste")
}

func TestPermessiDeiRuoliConfigurabili(t *testing.T) {
	segreteria := auth.User{ID: 9, Role: auth.RoleDocente, Status: auth.StatusApproved,
		Perms: []string{"bookings.manage", "users.manage"}}
	if !access.Can(segreteria, access.BookingsManage) || !access.Can(segreteria, access.UsersManage) {
		t.Error("i permessi del ruolo configurabile devono valere")
	}
	for _, p := range []access.Perm{access.LoansManage, access.SettingsSystem, access.MonteOreApprove, access.RolesAssign} {
		if access.Can(segreteria, p) {
			t.Errorf("%s non è stato assegnato", p)
		}
	}
	// Passa dal middleware solo dove ha il permesso.
	if !esegui(access.Require(access.BookingsManage), &segreteria).passo {
		t.Error("Require(bookings.manage) deve far passare chi ha il permesso dal ruolo")
	}
	if r := esegui(access.Require(access.SettingsSystem), &segreteria); r.passo || r.status != http.StatusForbidden {
		t.Errorf("Require(settings.system) = %+v, voglio 403", r)
	}
	// Il ruolo base docente conserva i suoi permessi.
	if !access.Can(segreteria, access.MonteOrePropose) {
		t.Error("il docente con ruolo aggiuntivo non deve perdere monteore.propose")
	}
}

func TestPermessiDeiRuoliSoloSeApprovato(t *testing.T) {
	for _, st := range []string{auth.StatusPending, auth.StatusRejected} {
		u := auth.User{Role: auth.RoleDocente, Status: st, Perms: []string{"bookings.manage"}}
		if access.Can(u, access.BookingsManage) {
			t.Errorf("un account %s non deve avere i permessi di un ruolo", st)
		}
	}
}

func TestRolesManageSoloAdmin(t *testing.T) {
	u := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"roles.manage", "roles.assign"}}
	if access.Can(u, access.RolesManage) {
		t.Error("roles.manage non è concedibile da un ruolo configurabile")
	}
	if !access.Can(u, access.RolesAssign) {
		t.Error("roles.assign è concedibile")
	}
	admin := auth.User{Role: auth.RoleAdmin, Status: auth.StatusApproved}
	if !access.Can(admin, access.RolesManage) {
		t.Error("l'admin ha roles.manage")
	}
	if access.Grantable(access.RolesManage) || !access.Grantable(access.BookingsManage) || access.Grantable("x.y") {
		t.Error("Grantable: roles.manage e i permessi sconosciuti no, gli altri sì")
	}
}

func TestPermessoSconosciutoNonPassa(t *testing.T) {
	u := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"x.y"}}
	if access.Can(u, "x.y") {
		t.Error("un permesso fuori dal catalogo non deve passare nemmeno se presente in Perms")
	}
}

func TestMayManage(t *testing.T) {
	admin := auth.User{Role: auth.RoleAdmin, Status: auth.StatusApproved}
	segreteria := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved,
		Perms: []string{"bookings.manage", "loans.manage", "users.manage"}}
	delegato := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved,
		Perms: []string{"bookings.manage", "loans.manage", "users.manage", "monteore.approve", "roles.assign", "audit.view"}}
	casi := []struct {
		nome   string
		attore auth.User
		ruolo  string
		perms  []string
		want   bool
	}{
		{"admin su admin", admin, auth.RoleAdmin, nil, true},
		{"admin su delegato", admin, auth.RoleDocente, delegato.Perms, true},
		{"segreteria su admin", segreteria, auth.RoleAdmin, nil, false},
		{"segreteria su docente", segreteria, auth.RoleDocente, nil, true},
		{"segreteria su studente", segreteria, auth.RoleStudente, nil, true},
		{"segreteria su segreteria", segreteria, auth.RoleDocente, segreteria.Perms, true},
		{"segreteria su delegato", segreteria, auth.RoleDocente, delegato.Perms, false},
		{"delegato su segreteria", delegato, auth.RoleDocente, segreteria.Perms, true},
		{"delegato su admin", delegato, auth.RoleAdmin, nil, false},
	}
	for _, c := range casi {
		if got := access.MayManage(c.attore, c.ruolo, c.perms); got != c.want {
			t.Errorf("%s: MayManage = %v, voglio %v", c.nome, got, c.want)
		}
	}
}

func TestCanGrant(t *testing.T) {
	admin := auth.User{Role: auth.RoleAdmin, Status: auth.StatusApproved}
	segreteriaPerms := []string{"bookings.manage", "loans.manage", "users.manage"}
	delegato := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved,
		Perms: []string{"bookings.manage", "loans.manage", "users.manage", "monteore.approve", "roles.assign", "audit.view"}}
	segreteria := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: segreteriaPerms}

	if !access.CanGrant(admin, delegato.Perms) || !access.CanGrant(admin, nil) {
		t.Error("l'admin assegna ogni ruolo concedibile")
	}
	if access.CanGrant(admin, []string{"roles.manage"}) {
		t.Error("nemmeno l'admin assegna un ruolo con roles.manage")
	}
	if !access.CanGrant(delegato, segreteriaPerms) {
		t.Error("il delegato assegna la segreteria (strettamente meno di lui)")
	}
	if access.CanGrant(delegato, delegato.Perms) {
		t.Error("il delegato non assegna un altro delegato (stessi permessi)")
	}
	if access.CanGrant(delegato, append(slices.Clone(delegato.Perms), "settings.system")) {
		t.Error("il delegato non dà un permesso che non ha")
	}
	if access.CanGrant(segreteria, nil) {
		t.Error("senza roles.assign non si assegna nulla")
	}
	if access.CanGrant(delegato, []string{"nonesiste"}) {
		t.Error("un permesso fuori dal catalogo non è concedibile")
	}
}

func TestRequiresTwoFA(t *testing.T) {
	casi := []struct {
		nome string
		u    auth.User
		want bool
	}{
		{"admin approvato", auth.User{Role: auth.RoleAdmin, Status: auth.StatusApproved}, true},
		{"admin in attesa", auth.User{Role: auth.RoleAdmin, Status: auth.StatusPending}, false},
		{"docente senza ruoli", auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved}, false},
		{"segreteria (users.manage)", auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"bookings.manage", "users.manage"}}, true},
		{"delegato (monteore.approve)", auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"monteore.approve"}}, true},
		{"solo prenotazioni e prestiti", auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"bookings.manage", "loans.manage"}}, false},
		{"permessi sensibili ma account in attesa", auth.User{Role: auth.RoleDocente, Status: auth.StatusPending, Perms: []string{"users.manage"}}, false},
	}
	for _, c := range casi {
		if got := access.RequiresTwoFA(c.u); got != c.want {
			t.Errorf("%s: RequiresTwoFA = %v, voglio %v", c.nome, got, c.want)
		}
	}
}

func TestGranted(t *testing.T) {
	admin := auth.User{Role: auth.RoleAdmin, Status: auth.StatusApproved}
	if got := access.Granted(admin); len(got) != len(access.Catalog()) {
		t.Errorf("l'admin ha %d permessi su %d", len(got), len(access.Catalog()))
	}
	seg := auth.User{Role: auth.RoleDocente, Status: auth.StatusApproved, Perms: []string{"users.manage", "bookings.manage"}}
	got := access.Granted(seg)
	want := []access.Perm{access.BookingsManage, access.MonteOrePropose, access.UsersManage}
	if !slices.Equal(got, want) {
		t.Errorf("Granted(segreteria) = %v, voglio %v", got, want)
	}
	if got := access.Granted(auth.User{Role: auth.RoleStudente, Status: auth.StatusApproved}); got == nil || len(got) != 0 {
		t.Errorf("Granted(studente) = %#v, voglio un elenco vuoto non nullo", got)
	}
}
