package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Mode è la modalità di installazione (CADENZA_MODE).
//
//   - saas: più istituti, ognuno sul proprio sottodominio di
//     TENANT_BASE_DOMAIN, gestiti dal control-plane;
//   - selfhost: un solo istituto installato sul proprio server, raggiungibile
//     dagli host di PUBLIC_URL (e PUBLIC_HOST_ALIASES), con tutti i moduli.
//
// Stesso codice, stessi processi: cambiano soltanto la risoluzione
// dell'istituto dall'host, l'origine dei link e l'entitlement.
type Mode string

// Modalità ammesse.
const (
	ModeSaaS     Mode = "saas"
	ModeSelfHost Mode = "selfhost"
)

// defaultMode è la modalità quando CADENZA_MODE manca. La build self-hosted
// (Dockerfile) la imposta con
// -ldflags "-X github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config.defaultMode=selfhost".
var defaultMode = string(ModeSaaS)

// DefaultSelfHostSlug è lo slug dell'unico istituto in modalità selfhost
// (INSTITUTE_SLUG): compare solo nel registro e nei log, mai negli URL.
const DefaultSelfHostSlug = "istituto"

// SelfHost è la configurazione della modalità a istituto singolo.
type SelfHost struct {
	// PublicURL è l'origine pubblica (PUBLIC_URL, obbligatoria), senza "/"
	// finale: https://prenotazioni.conservatorio.it. È il FRONTEND_URL della
	// 1.x: link delle mail, redirect OAuth, QR di check-in.
	PublicURL string
	// Scheme, Host e Port sono le parti di PublicURL (Port 0 = porta
	// implicita dello schema).
	Scheme string
	Host   string
	Port   int
	// Aliases sono altri host dello stesso istituto (PUBLIC_HOST_ALIASES,
	// separati da virgole), per esempio il vecchio dominio durante un
	// cambio. I link usano sempre Host.
	Aliases []string
	// PortalURL è l'origine del portale dei servizi (PORTAL_URL), senza "/"
	// finale. Vuota: nessun portale, l'uscita torna al login.
	PortalURL string
	// Slug è lo slug dell'istituto nel registro (INSTITUTE_SLUG, default
	// "istituto").
	Slug string
	// Domain risolve gli host configurati nell'istituto
	// (tenancy.SingleHostDomain).
	Domain tenancy.Domain
}

// LoadMode legge CADENZA_MODE (saas o selfhost; default della build).
func LoadMode(getenv func(string) string) (Mode, error) {
	r := reader{getenv: getenv}
	m := Mode(r.enum("CADENZA_MODE", defaultMode, string(ModeSaaS), string(ModeSelfHost)))
	if len(r.errs) > 0 {
		return "", errors.Join(r.errs...)
	}
	return m, nil
}

// LoadSelfHost legge la configurazione a istituto singolo. Va chiamata solo
// in modalità selfhost: PUBLIC_URL è obbligatoria.
func LoadSelfHost(getenv func(string) string) (SelfHost, error) {
	r := reader{getenv: getenv}
	s := r.selfHost()
	if len(r.errs) > 0 {
		return SelfHost{}, errors.Join(r.errs...)
	}
	return s, nil
}

// mode legge CADENZA_MODE dentro un altro Load, accumulando l'errore.
func (r *reader) mode() Mode {
	return Mode(r.enum("CADENZA_MODE", defaultMode, string(ModeSaaS), string(ModeSelfHost)))
}

// selfHost legge PUBLIC_URL, PUBLIC_HOST_ALIASES e INSTITUTE_SLUG e
// rifiuta le variabili della modalità saas che qui non hanno effetto: un
// valore ignorato in silenzio farebbe credere a una configurazione diversa.
func (r *reader) selfHost() SelfHost {
	var s SelfHost
	for _, v := range []string{"TENANT_BASE_DOMAIN", "TENANT_PUBLIC_SCHEME", "TENANT_PUBLIC_PORT"} {
		if r.raw(v) != "" {
			r.fail(v, "non si usa con CADENZA_MODE=selfhost: l'indirizzo pubblico è PUBLIC_URL")
		}
	}
	s.Slug = r.str("INSTITUTE_SLUG", DefaultSelfHostSlug)
	if err := tenancy.ValidateSlug(s.Slug); err != nil {
		r.fail("INSTITUTE_SLUG", err.Error())
	}
	raw := r.required("PUBLIC_URL")
	if raw != "" {
		if err := s.parsePublicURL(raw); err != nil {
			r.fail("PUBLIC_URL", err.Error())
		}
	}
	if v := r.raw("PORTAL_URL"); v != "" {
		var p SelfHost
		if err := p.parsePublicURL(v); err != nil {
			r.fail("PORTAL_URL", err.Error())
		}
		s.PortalURL = p.PublicURL
	}
	if v := r.raw("PUBLIC_HOST_ALIASES"); v != "" {
		for a := range strings.SplitSeq(v, ",") {
			if a = strings.TrimSpace(a); a == "" {
				continue
			}
			if !twoLabels(a) {
				r.fail("PUBLIC_HOST_ALIASES", fmt.Sprintf("%q: serve un nome di dominio completo (es. aule.conservatorio.it)", a))
				continue
			}
			s.Aliases = append(s.Aliases, a)
		}
	}
	if s.Host != "" && len(r.errs) == 0 {
		d, err := tenancy.SingleHostDomain(s.Slug, s.Host, s.Aliases...)
		if err != nil {
			r.fail("PUBLIC_HOST_ALIASES", err.Error())
		} else {
			s.Domain = d
		}
	}
	return s
}

// parsePublicURL accetta http(s)://host[:porta][/], senza percorso, query,
// credenziali o frammento: l'applicazione è servita dalla radice dell'host.
func (s *SelfHost) parsePublicURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return fmt.Errorf("%q non è un URL (es. https://prenotazioni.conservatorio.it)", raw)
	}
	switch {
	case u.Scheme != "https" && u.Scheme != "http":
		return fmt.Errorf("schema %q non ammesso (https o http)", u.Scheme)
	case u.User != nil:
		return errors.New("credenziali nell'URL non ammesse")
	case u.Path != "" && u.Path != "/", u.RawQuery != "", u.Fragment != "", u.ForceQuery:
		return errors.New("niente percorso, query o frammento: Cadenza si serve dalla radice dell'host")
	}
	host := strings.ToLower(u.Hostname())
	norm, err := tenancy.NormalizeHost(host)
	if err != nil {
		return fmt.Errorf("host %q non valido: serve un nome di dominio, non un indirizzo IP", host)
	}
	if !twoLabels(norm) {
		// Il registro vuole un FQDN (vincolo institutes_canonical_host_check).
		return fmt.Errorf("host %q: serve un nome di dominio completo (es. prenotazioni.conservatorio.it; in prova cadenza.localhost)", norm)
	}
	port := 0
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("porta %q non valida", p)
		}
		if (u.Scheme == "https" && n != 443) || (u.Scheme == "http" && n != 80) {
			port = n
		}
	}
	s.Scheme, s.Host, s.Port = u.Scheme, norm, port
	s.PublicURL = u.Scheme + "://" + norm
	if port != 0 {
		s.PublicURL += ":" + strconv.Itoa(port)
	}
	return nil
}

// twoLabels dice se h ha almeno due etichette (un punto interno).
func twoLabels(h string) bool {
	h = strings.TrimSuffix(h, ".")
	i := strings.IndexByte(h, '.')
	return i > 0 && i < len(h)-1
}

// tenantDSNTemplate legge TENANT_DSN_TEMPLATE. In modalità selfhost, se manca,
// lo ricava da PLATFORM_DATABASE_URL (stesso server e credenziali, il nome del
// database diventa {db}): registro e database dell'istituto stanno sullo
// stesso PostgreSQL. In saas resta obbligatoria.
func (r *reader) tenantDSNTemplate(platformURL string, selfhost bool) string {
	t := r.raw("TENANT_DSN_TEMPLATE")
	if t == "" && selfhost && platformURL != "" {
		derived, err := DeriveDSNTemplate(platformURL)
		if err != nil {
			r.fail("TENANT_DSN_TEMPLATE", "mancante e non ricavabile da PLATFORM_DATABASE_URL: "+err.Error())
			return ""
		}
		return derived
	}
	if t == "" {
		r.fail("TENANT_DSN_TEMPLATE", "mancante (richiesta, nessun default)")
		return ""
	}
	if err := ValidateDSNTemplate(t); err != nil {
		r.fail("TENANT_DSN_TEMPLATE", err.Error())
	}
	return t
}

// dsnPlaceholder sostituisce {db} durante la costruzione dell'URL: le graffe
// verrebbero codificate da net/url.
const dsnPlaceholder = "cadenzadbplaceholder0000000000000000"

// DeriveDSNTemplate ricava il modello dei database degli istituti dalla DSN
// del registro in forma di URL (postgres://utente:password@host:porta/db?…):
// cambia solo il nome del database. I messaggi d'errore non contengono la DSN.
func DeriveDSNTemplate(platformURL string) (string, error) {
	u, err := url.Parse(platformURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return "", errors.New("serve la forma postgres://utente:password@host:porta/database")
	}
	u.Path = "/" + dsnPlaceholder
	u.RawPath = ""
	t := strings.Replace(u.String(), dsnPlaceholder, "{db}", 1)
	if err := ValidateDSNTemplate(t); err != nil {
		return "", err
	}
	return t, nil
}
