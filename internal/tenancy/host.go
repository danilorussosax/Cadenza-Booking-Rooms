package tenancy

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// ErrInvalidHost indica un host sintatticamente inaccettabile: vuoto, IP
// letterale, caratteri non ammessi, etichette vuote o troppo lunghe.
var ErrInvalidHost = errors.New("tenancy: host non valido")

// maxHostLen è la lunghezza massima di un nome DNS senza punto finale.
const maxHostLen = 253

// NormalizeHost porta l'host di una richiesta (r.Host, con porta facoltativa)
// alla forma canonica usata per la risoluzione: minuscolo, senza porta e senza
// punto finale. Rifiuta con ErrInvalidHost:
//
//   - host vuoti o fatti solo di porta;
//   - IP letterali, IPv4 o IPv6 (con o senza parentesi quadre);
//   - caratteri fuori da a-z, 0-9, trattino e punto (niente underscore, spazi,
//     userinfo, percent-encoding o Unicode: i nomi internazionali arrivano già
//     in punycode);
//   - etichette vuote ("a..b"), più lunghe di 63 caratteri, con trattino
//     iniziale o finale, nome oltre 253 caratteri;
//   - etichetta finale solo numerica, che i resolver possono interpretare come
//     IP abbreviato ("127.1").
//
// Il punto finale ("monopoli.cadenza.it.") è ammesso e rimosso.
func NormalizeHost(host string) (string, error) {
	h, err := stripPort(host)
	if err != nil {
		return "", err
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" {
		return "", fmt.Errorf("%w: vuoto", ErrInvalidHost)
	}
	if len(h) > maxHostLen {
		return "", fmt.Errorf("%w: oltre %d caratteri", ErrInvalidHost, maxHostLen)
	}
	// Validare prima di abbassare: strings.ToLower su Unicode può produrre
	// ASCII (il segno Kelvin U+212A diventa "k") e far passare un omografo.
	labels := strings.Split(h, ".")
	for _, l := range labels {
		if !validLabel(l) {
			return "", fmt.Errorf("%w: %q", ErrInvalidHost, h)
		}
	}
	h = strings.ToLower(h)
	if _, err := netip.ParseAddr(h); err == nil {
		return "", fmt.Errorf("%w: IP letterale %q", ErrInvalidHost, h)
	}
	if allDigits(labels[len(labels)-1]) {
		return "", fmt.Errorf("%w: etichetta finale numerica %q", ErrInvalidHost, h)
	}
	return h, nil
}

// stripPort toglie ":porta" se presente. Le parentesi quadre e i due punti
// multipli indicano un IPv6, sempre rifiutato.
func stripPort(host string) (string, error) {
	if strings.ContainsAny(host, "[]") {
		return "", fmt.Errorf("%w: IP letterale %q", ErrInvalidHost, host)
	}
	i := strings.IndexByte(host, ':')
	if i < 0 {
		return host, nil
	}
	if strings.IndexByte(host[i+1:], ':') >= 0 {
		return "", fmt.Errorf("%w: IP letterale %q", ErrInvalidHost, host)
	}
	// Porta vuota ammessa (RFC 3986 § 3.2.3), altrimenti 1–5 cifre.
	port := host[i+1:]
	if len(port) > 5 || !allDigits(port) {
		return "", fmt.Errorf("%w: porta non valida %q", ErrInvalidHost, host)
	}
	return host[:i], nil
}

// validLabel accetta un'etichetta DNS ASCII: 1–63 caratteri tra a-z, A-Z,
// 0-9 e trattino, senza trattino all'inizio o alla fine.
func validLabel(l string) bool {
	if l == "" || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for i := 0; i < len(l); i++ {
		c := l[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-':
		default:
			return false
		}
	}
	return true
}

func allDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// Domain è il dominio base sotto cui ogni istituto ha il proprio sottodominio
// (<slug>.cadenza.it). È un valore immutabile; il valore zero non è
// utilizzabile e si costruisce con ParseDomain.
//
// Esiste anche la forma a istituto singolo (SingleHostDomain, modalità
// self-hosted): un elenco chiuso di host, tutti dello stesso istituto.
type Domain struct {
	base     string   // forma canonica, es. "cadenza.it"; nella forma a istituto singolo l'host principale
	suffix   string   // "." + base, precalcolato
	reserved []string // etichette che non risolvono un tenant, ordinate

	// Forma a istituto singolo: ogni host di hosts (ordinati, senza
	// doppioni) risolve lo slug single. Vuoti nella forma a sottodomini.
	single string
	hosts  []string
}

// SingleHostDomain costruisce il dominio della modalità self-hosted: un solo
// istituto (slug) raggiungibile da primary e dagli eventuali alias, e da
// nessun altro host. primary è l'host di PUBLIC_URL: Host(slug) lo
// restituisce ed è l'host canonico dell'istituto nel registro e nei link.
// Gli host passano da NormalizeHost (porta e punto finale tolti, IP rifiutati).
func SingleHostDomain(slug, primary string, aliases ...string) (Domain, error) {
	if err := ValidateSlug(slug); err != nil {
		return Domain{}, err
	}
	p, err := NormalizeHost(primary)
	if err != nil {
		return Domain{}, fmt.Errorf("tenancy: host %q: %w", primary, err)
	}
	hosts := []string{p}
	for _, a := range aliases {
		h, err := NormalizeHost(a)
		if err != nil {
			return Domain{}, fmt.Errorf("tenancy: host %q: %w", a, err)
		}
		hosts = append(hosts, h)
	}
	slices.Sort(hosts)
	return Domain{base: p, suffix: "." + p, reserved: slices.Clone(reservedLabels),
		single: slug, hosts: slices.Compact(hosts)}, nil
}

// SingleHost dice se d è nella forma a istituto singolo (SingleHostDomain).
func (d Domain) SingleHost() bool { return d.single != "" }

// Hosts restituisce gli host della forma a istituto singolo (copia, ordinati);
// nil nella forma a sottodomini.
func (d Domain) Hosts() []string { return slices.Clone(d.hosts) }

// ParseDomain valida il dominio base. extraReserved aggiunge etichette da
// tenere fuori dalla risoluzione oltre a quelle sempre riservate (admin, www,
// api); anche l'apex (il dominio base nudo) non risolve mai un tenant.
//
// Un dominio base a una sola etichetta è ammesso: "localhost" permette di
// sviluppare con monopoli.localhost senza toccare /etc/hosts.
func ParseDomain(base string, extraReserved ...string) (Domain, error) {
	if strings.ContainsAny(base, ":[]") {
		return Domain{}, fmt.Errorf("tenancy: dominio base con porta o IP non ammesso: %q", base)
	}
	b, err := NormalizeHost(base)
	if err != nil {
		return Domain{}, fmt.Errorf("tenancy: dominio base %q: %w", base, err)
	}
	reserved := slices.Clone(reservedLabels)
	for _, r := range extraReserved {
		if !validLabel(r) {
			return Domain{}, fmt.Errorf("tenancy: etichetta riservata non valida %q", r)
		}
		reserved = append(reserved, strings.ToLower(r))
	}
	slices.Sort(reserved)
	return Domain{base: b, suffix: "." + b, reserved: slices.Compact(reserved)}, nil
}

// Base restituisce il dominio base in forma canonica.
func (d Domain) Base() string { return d.base }

// IsZero dice se d è il valore zero, cioè non configurato.
func (d Domain) IsZero() bool { return d.base == "" }

// Reserved dice se l'etichetta è riservata e quindi non può essere lo slug di
// un istituto raggiungibile.
func (d Domain) Reserved(label string) bool {
	_, ok := slices.BinarySearch(d.reserved, label)
	return ok
}

// SlugFromHost normalizza host ed estrae lo slug dell'istituto. Restituisce
// un errore che soddisfa errors.Is(err, ErrInvalidHost) per host malformati, e
// errors.Is(err, ErrUnknownHost) per l'apex, i sottodomini riservati, i
// sottodomini annidati (a.b.cadenza.it) e gli host fuori dal dominio base.
// Lo slug restituito non è ancora detto che esista: lo stabilisce il Registry.
func (d Domain) SlugFromHost(host string) (string, error) {
	if d.IsZero() {
		return "", errors.New("tenancy: dominio base non configurato")
	}
	h, err := NormalizeHost(host)
	if err != nil {
		return "", err
	}
	if d.SingleHost() {
		if _, ok := slices.BinarySearch(d.hosts, h); !ok {
			return "", fmt.Errorf("%w: %q non è un host configurato", ErrUnknownHost, h)
		}
		return d.single, nil
	}
	slug, ok := strings.CutSuffix(h, d.suffix)
	switch {
	case h == d.base:
		return "", fmt.Errorf("%w: %q è il dominio base", ErrUnknownHost, h)
	case !ok:
		return "", fmt.Errorf("%w: %q fuori da %q", ErrUnknownHost, h, d.base)
	case strings.Contains(slug, "."):
		return "", fmt.Errorf("%w: %q è un sottodominio annidato", ErrUnknownHost, h)
	case d.Reserved(slug):
		return "", fmt.Errorf("%w: %q è riservato", ErrUnknownHost, h)
	case ValidateSlug(slug) != nil:
		// Etichetta DNS valida ma non uno slug possibile (es. punycode).
		return "", fmt.Errorf("%w: %q", ErrUnknownHost, h)
	}
	return slug, nil
}

// Host restituisce l'host canonico dell'istituto, utile per link ed email.
// Nella forma a istituto singolo è l'host principale per il suo slug e ""
// per ogni altro slug.
func (d Domain) Host(slug string) string {
	if d.SingleHost() {
		if slug != d.single {
			return ""
		}
		return d.base
	}
	return slug + d.suffix
}
