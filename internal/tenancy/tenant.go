package tenancy

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	// Il database dei fusi orari entra nel binario: le immagini minimali
	// (distroless, scratch) non hanno /usr/share/zoneinfo e senza di esso ogni
	// tenant fallirebbe la costruzione. Costa circa 450 KB.
	_ "time/tzdata"
)

// DefaultTimeZone è il fuso orario di un tenant che non ne dichiara uno, lo
// stesso default di INSTITUTION_TZ nella 1.x.
const DefaultTimeZone = "Europe/Rome"

// Status è lo stato del ciclo di vita di un tenant nel registro della piattaforma.
type Status string

// Stati del ciclo di vita (piano § Fase 5): pending → provisioning → migrating →
// verifying → active → suspended/archived. Solo StatusActive serve traffico.
const (
	StatusPending      Status = "pending"
	StatusProvisioning Status = "provisioning"
	StatusMigrating    Status = "migrating"
	StatusVerifying    Status = "verifying"
	StatusActive       Status = "active"
	StatusSuspended    Status = "suspended"
	StatusArchived     Status = "archived"
)

// Valid dice se s è uno degli stati previsti.
func (s Status) Valid() bool {
	switch s {
	case StatusPending, StatusProvisioning, StatusMigrating, StatusVerifying,
		StatusActive, StatusSuspended, StatusArchived:
		return true
	}
	return false
}

// ParseStatus converte il valore memorizzato nel registro in uno Status.
// Non tollera varianti di maiuscole o spazi: il registro scrive sempre la
// forma canonica, e un valore diverso è un dato corrotto.
func ParseStatus(v string) (Status, error) {
	s := Status(v)
	if !s.Valid() {
		return "", fmt.Errorf("tenancy: stato tenant non valido %q", v)
	}
	return s, nil
}

// Moduli noti. L'elenco non è chiuso: Spec accetta qualunque nome
// sintatticamente valido, così un modulo nuovo non richiede una modifica qui.
const (
	ModuleMonteOre        = "monteOre"
	ModuleInstrumentLoans = "instrumentLoans"
)

// Spec descrive un tenant da costruire con New. È il formato di scambio con
// chi legge il registro (internal/platform) e con i test; il Tenant risultante
// non ne conserva riferimenti.
type Spec struct {
	ID       string   // UUID in forma canonica 8-4-4-4-12; maiuscole ammesse, salvato in minuscolo
	Slug     string   // etichetta DNS del sottodominio: <slug>.<dominio base>
	Status   Status   // obbligatorio
	TimeZone string   // nome IANA; vuoto = DefaultTimeZone
	Modules  []string // moduli abilitati; duplicati ignorati
	Plan     string   // piano commerciale; vuoto = non specificato
}

// Tenant è un istituto risolto. È un valore immutabile: i campi non sono
// esportati e gli accessor restituiscono copie, quindi può essere condiviso
// tra goroutine e messo nel context senza sincronizzazione.
//
// Il valore zero non è un tenant valido (vedi IsZero); si costruisce con New.
type Tenant struct {
	id      string
	slug    string
	status  Status
	loc     *time.Location
	modules []string // ordinati e senza duplicati, mai esposti direttamente
	plan    string
}

// New valida spec e costruisce il Tenant.
//
// L'ID resta una stringa UUID canonica in minuscolo, non un [16]byte: è la
// forma che pgx restituisce per le colonne uuid in testo, finisce così com'è
// nei log, nelle chiavi Redis e nei nomi dei database (cadenza_<tenant>), è
// confrontabile con == ed è immutabile per costruzione. La validazione qui
// garantisce che due rappresentazioni dello stesso UUID non coesistano.
func New(spec Spec) (Tenant, error) {
	id, err := canonicalUUID(spec.ID)
	if err != nil {
		return Tenant{}, err
	}
	if err := ValidateSlug(spec.Slug); err != nil {
		return Tenant{}, err
	}
	if !spec.Status.Valid() {
		return Tenant{}, fmt.Errorf("tenancy: stato tenant non valido %q", spec.Status)
	}
	loc, err := loadLocation(spec.TimeZone)
	if err != nil {
		return Tenant{}, err
	}
	modules, err := normalizeModules(spec.Modules)
	if err != nil {
		return Tenant{}, err
	}
	if strings.ContainsFunc(spec.Plan, isControl) {
		return Tenant{}, fmt.Errorf("tenancy: piano non valido %q", spec.Plan)
	}
	return Tenant{
		id:      id,
		slug:    spec.Slug,
		status:  spec.Status,
		loc:     loc,
		modules: modules,
		plan:    spec.Plan,
	}, nil
}

// ID restituisce l'UUID del tenant in forma canonica minuscola.
func (t Tenant) ID() string { return t.id }

// Slug restituisce l'etichetta del sottodominio.
func (t Tenant) Slug() string { return t.slug }

// Status restituisce lo stato del ciclo di vita.
func (t Tenant) Status() Status { return t.status }

// Active dice se il tenant può servire traffico.
func (t Tenant) Active() bool { return t.status == StatusActive }

// TimeZone restituisce il fuso orario dell'istituto: tutti i calcoli di giorno,
// ora e settimana del dominio devono usarlo al posto del fuso del processo.
// *time.Location è immutabile dopo la creazione, quindi condividerlo è sicuro.
func (t Tenant) TimeZone() *time.Location { return t.loc }

// Plan restituisce il piano commerciale ("" se non specificato).
func (t Tenant) Plan() string { return t.plan }

// Modules restituisce i moduli abilitati, ordinati. La slice è una copia:
// modificarla non tocca il tenant.
func (t Tenant) Modules() []string { return slices.Clone(t.modules) }

// HasModule dice se il modulo è abilitato per il tenant.
func (t Tenant) HasModule(name string) bool {
	_, ok := slices.BinarySearch(t.modules, name)
	return ok
}

// IsZero dice se t è il valore zero, cioè nessun tenant.
func (t Tenant) IsZero() bool { return t.id == "" }

// String restituisce una forma leggibile per log e messaggi d'errore.
func (t Tenant) String() string {
	if t.IsZero() {
		return "tenant(nessuno)"
	}
	return "tenant(" + t.slug + " " + t.id + ")"
}

// LogValue fa comparire il tenant nei log slog come gruppo id/slug, senza
// moduli né piano.
func (t Tenant) LogValue() slog.Value {
	return slog.GroupValue(slog.String("id", t.id), slog.String("slug", t.slug))
}

// reservedLabels sono i sottodomini che non identificano mai un istituto.
// admin è la console SaaS; www e api sono tenuti liberi per il sito e per un
// eventuale endpoint pubblico. Domain può aggiungerne altri.
var reservedLabels = []string{"admin", "api", "www"}

// ValidateSlug controlla che slug sia utilizzabile come sottodominio di un
// istituto: etichetta DNS in minuscolo (a-z, 0-9, trattino, 1–63 caratteri,
// niente trattino iniziale o finale), non riservata e non in forma punycode
// ("xn--"), per evitare omografi di altri istituti.
func ValidateSlug(slug string) error {
	if !validLabel(slug) || strings.ContainsFunc(slug, isUpperASCII) {
		return fmt.Errorf("tenancy: slug non valido %q", slug)
	}
	if strings.HasPrefix(slug, "xn--") {
		return fmt.Errorf("tenancy: slug punycode non ammesso %q", slug)
	}
	if slices.Contains(reservedLabels, slug) {
		return fmt.Errorf("tenancy: slug riservato %q", slug)
	}
	return nil
}

// canonicalUUID accetta solo la forma 8-4-4-4-12 (niente graffe, URN o forma
// compatta) e la porta in minuscolo. Rifiuta l'UUID nullo, che indicherebbe
// una riga non inizializzata.
func canonicalUUID(s string) (string, error) {
	invalid := fmt.Errorf("tenancy: ID tenant non è un UUID canonico: %q", s)
	if len(s) != 36 {
		return "", invalid
	}
	b := []byte(strings.ToLower(s))
	allZero := true
	for i, c := range b {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return "", invalid
			}
			continue
		}
		switch {
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f':
		default:
			return "", invalid
		}
		if c != '0' {
			allZero = false
		}
	}
	if allZero {
		return "", errors.New("tenancy: ID tenant nullo")
	}
	return string(b), nil
}

// locations memorizza i fusi già caricati: il registro su Postgres potrebbe
// costruire un Tenant per richiesta e LoadLocation analizza ogni volta i dati
// tzdata. Le *time.Location sono immutabili, quindi condividerle è sicuro.
var locations sync.Map // nome IANA → *time.Location

func loadLocation(name string) (*time.Location, error) {
	if name == "" {
		name = DefaultTimeZone
	}
	// "Local" dipenderebbe dal fuso del processo, proprio ciò che il contesto
	// per tenant deve evitare.
	if name == "Local" {
		return nil, errors.New("tenancy: fuso orario \"Local\" non ammesso, serve un nome IANA")
	}
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("tenancy: fuso orario %q: %w", name, err)
	}
	v, _ := locations.LoadOrStore(name, loc)
	return v.(*time.Location), nil
}

func normalizeModules(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(in))
	for _, m := range in {
		if !validModuleName(m) {
			return nil, fmt.Errorf("tenancy: nome modulo non valido %q", m)
		}
		out = append(out, m)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// validModuleName ammette identificatori ASCII come "monteOre" (chiavi della
// 1.x) o "monte_ore" (chiavi canoniche del registro, vedi entitlement.go):
// una lettera iniziale, poi lettere, cifre e trattini bassi, al massimo 64
// caratteri. Il trattino basso serve perché il registro ammette
// ^[a-z][a-z0-9_]{1,31}$: senza, un istituto con un modulo come "monte_ore"
// non sarebbe risolvibile.
func validModuleName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case (c >= '0' && c <= '9' || c == '_') && i > 0:
		default:
			return false
		}
	}
	return true
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

func isUpperASCII(r rune) bool { return r >= 'A' && r <= 'Z' }
