package platform

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Errori sentinella del registro. Si confrontano con errors.Is: i metodi
// restituiscono spesso un errore che li avvolge con il dettaglio.
var (
	// ErrNotFound: nessun istituto con quell'id o quell'host.
	ErrNotFound = errors.New("platform: istituto non trovato")
	// ErrSlugTaken: lo slug è già usato da un altro istituto.
	ErrSlugTaken = errors.New("platform: slug già in uso")
	// ErrHostTaken: l'host canonico è già usato da un altro istituto.
	ErrHostTaken = errors.New("platform: host già in uso")
	// ErrInvalidTransition: la transizione di stato non è ammessa.
	ErrInvalidTransition = errors.New("platform: transizione di stato non ammessa")
	// ErrInvalidInput: un campo non rispetta il formato atteso.
	ErrInvalidInput = errors.New("platform: dato non valido")
)

// Institute è un istituto (tenant) del registro, così come letto dal DB.
type Institute struct {
	ID            uuid.UUID
	Slug          string
	CanonicalHost string
	Status        Status
	Timezone      string
	Modules       []string
	Plan          string
	DBName        string
	// DBSecretRef è il riferimento al segreto con le credenziali del ruolo
	// del tenant (vuoto finché il provisioning non lo crea). Mai la password.
	DBSecretRef   string
	Shard         string
	SchemaVersion int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// HasModule dice se l'istituto ha acquistato il modulo indicato.
func (i Institute) HasModule(name string) bool { return slices.Contains(i.Modules, name) }

// DDLNames restituisce i nomi di database e ruolo dell'istituto, derivati dall'id.
func (i Institute) DDLNames() (DDLNames, error) { return DDLNamesFor(i.ID) }

// NewInstitute contiene i dati per creare un istituto (in stato pending).
// I campi vuoti prendono il default (fuso Europe/Rome, piano standard, shard
// default). Modules nil vale l'intero catalogo (DefaultModules), come nella
// 1.x dove ogni modulo nasce attivo; una slice vuota non nil significa
// nessun modulo acquistato.
type NewInstitute struct {
	Slug          string
	CanonicalHost string
	Timezone      string
	Modules       []string
	Plan          string
	Shard         string
}

// Valori di default per i campi facoltativi di NewInstitute.
const (
	DefaultTimezone = "Europe/Rome"
	DefaultPlan     = "standard"
	DefaultShard    = "default"
)

var (
	// Stesso formato del vincolo institutes_slug_check.
	slugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,38}[a-z0-9]$`)
	// Un'etichetta DNS: 1-63 caratteri, niente trattini ai bordi.
	labelRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	moduleRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	keyRe    = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
	tzRe     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_+/-]{0,63}$`)
)

// ValidateSlug controlla il formato dello slug (3-40 caratteri, minuscole,
// cifre e trattini, inizia con una lettera e non termina con un trattino).
func ValidateSlug(slug string) error {
	if !slugRe.MatchString(slug) {
		return fmt.Errorf("%w: slug %q", ErrInvalidInput, slug)
	}
	return nil
}

// NormalizeHost porta un host di richiesta alla forma canonica del registro:
// minuscolo, senza porta e senza punto finale. Rifiuta ciò che non è un FQDN
// valido (indirizzi IP compresi: un tenant si raggiunge solo per nome).
func NormalizeHost(host string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndexByte(h, ':'); i >= 0 {
		// Una porta è ammessa solo se numerica (IPv6 con ':' viene rifiutato).
		port := h[i+1:]
		if port == "" || strings.Trim(port, "0123456789") != "" {
			return "", fmt.Errorf("%w: host %q", ErrInvalidInput, host)
		}
		h = h[:i]
	}
	h = strings.TrimSuffix(h, ".")
	if len(h) == 0 || len(h) > 253 {
		return "", fmt.Errorf("%w: host %q", ErrInvalidInput, host)
	}
	labels := strings.Split(h, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("%w: host %q", ErrInvalidInput, host)
	}
	allDigits := true
	for _, l := range labels {
		if !labelRe.MatchString(l) {
			return "", fmt.Errorf("%w: host %q", ErrInvalidInput, host)
		}
		if strings.Trim(l, "0123456789") != "" {
			allDigits = false
		}
	}
	if allDigits {
		return "", fmt.Errorf("%w: host %q è un indirizzo IP", ErrInvalidInput, host)
	}
	return h, nil
}

// normalize valida i campi e applica i default. Restituisce una copia.
func (n NewInstitute) normalize() (NewInstitute, error) {
	if err := ValidateSlug(n.Slug); err != nil {
		return n, err
	}
	host, err := NormalizeHost(n.CanonicalHost)
	if err != nil {
		return n, err
	}
	n.CanonicalHost = host
	if n.Timezone == "" {
		n.Timezone = DefaultTimezone
	}
	if err := ValidateTimezone(n.Timezone); err != nil {
		return n, err
	}
	if n.Plan == "" {
		n.Plan = DefaultPlan
	}
	if !keyRe.MatchString(n.Plan) {
		return n, fmt.Errorf("%w: piano %q", ErrInvalidInput, n.Plan)
	}
	if n.Shard == "" {
		n.Shard = DefaultShard
	}
	if !keyRe.MatchString(n.Shard) {
		return n, fmt.Errorf("%w: shard %q", ErrInvalidInput, n.Shard)
	}
	if n.Modules == nil {
		n.Modules = DefaultModules()
	}
	mods, err := NormalizeModules(n.Modules)
	if err != nil {
		return n, err
	}
	n.Modules = mods
	return n, nil
}

// DefaultModules restituisce i moduli di un istituto nuovo: tutto il catalogo
// (tenancy.EntitlementKeys), lo stesso default della colonna modules.
func DefaultModules() []string { return tenancy.EntitlementKeys() }

// ValidateCatalogModules è NormalizeModules che in più rifiuta le chiavi fuori
// dal catalogo dei moduli vendibili (tenancy.ModuleCatalog) e quelle della
// 1.x: il control-plane assegna solo chiavi canoniche.
func ValidateCatalogModules(mods []string) ([]string, error) {
	out, err := NormalizeModules(mods)
	if err != nil {
		return nil, err
	}
	for _, m := range out {
		if info, ok := tenancy.LookupModule(m); !ok || info.Key != m {
			return nil, fmt.Errorf("%w: modulo %q fuori catalogo", ErrInvalidInput, m)
		}
	}
	return out, nil
}

// ValidateTimezone accetta solo nomi IANA caricabili (no "Local", no vuoto).
func ValidateTimezone(tz string) error {
	if !tzRe.MatchString(tz) || tz == "Local" {
		return fmt.Errorf("%w: fuso %q", ErrInvalidInput, tz)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("%w: fuso %q: %v", ErrInvalidInput, tz, err)
	}
	return nil
}

// NormalizeModules valida le chiavi dei moduli, le ordina e toglie i doppioni.
func NormalizeModules(mods []string) ([]string, error) {
	out := make([]string, 0, len(mods))
	for _, m := range mods {
		if !moduleRe.MatchString(m) {
			return nil, fmt.Errorf("%w: modulo %q", ErrInvalidInput, m)
		}
		out = append(out, m)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}
