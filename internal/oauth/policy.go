// Package oauth contiene l'accesso con Google e Microsoft della 2.0:
//
//   - le regole della 1.x che non dipendono dal protocollo: whitelist dei
//     domini email (lib/emailDomainPolicy.js) e ruolo dai gruppi Microsoft
//     365 (lib/group-role-map.js), confrontate con la 1.x;
//   - il protocollo: authorization code con PKCE, state e nonce in un cookie
//     cifrato (Flow, Sealer), verifica dell'id_token OIDC (go-oidc), profilo
//     e gruppi da Microsoft Graph dietro l'interfaccia Graph.
//
// Il pacchetto non conosce il database né HTTP lato server: il
// find-or-create dell'utente e le rotte stanno in internal/api/authapi.
package oauth

import (
	"strings"
)

// isJSSpace è la classe \s delle espressioni regolari di JavaScript.
func isJSSpace(r rune) bool {
	switch r {
	case 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x20, 0xa0, 0x1680, 0x2028, 0x2029,
		0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsTrim è String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// ParseAllowedDomains replica parseAllowedDomains: la colonna CSV
// allowedEmailDomains divisa su virgole, punti e virgola e spazi, in
// minuscolo, senza "@" iniziale, senza vuoti né doppioni, nell'ordine.
func ParseAllowedDomains(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || isJSSpace(r) })
	var out []string
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimPrefix(strings.ToLower(jsTrim(p)), "@")
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// EmailDomain replica extractEmailDomain: il tratto dopo l'ultima "@", in
// minuscolo e senza spazi ai lati; ok=false senza "@" o con la "@" in fondo.
func EmailDomain(email string) (string, bool) {
	at := strings.LastIndex(email, "@")
	if at < 0 || at == len(email)-1 {
		return "", false
	}
	return jsTrim(strings.ToLower(email[at+1:])), true
}

// IsEmailAllowed replica isEmailAllowed: lista vuota = nessuna restrizione,
// altrimenti il dominio deve essere esattamente uno della lista.
func IsEmailAllowed(email string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	d, ok := EmailDomain(email)
	if !ok {
		return false
	}
	for _, a := range allowed {
		if a == d {
			return true
		}
	}
	return false
}

// RejectedDomain è il dominio mostrato nel redirect
// oauth_domain_not_allowed: lowerEmail.split('@').pop().
func RejectedDomain(lowerEmail string) string {
	i := strings.LastIndex(lowerEmail, "@")
	return lowerEmail[i+1:]
}

// Ruoli di Cadenza assegnabili dai gruppi.
const (
	RoleAdmin    = "admin"
	RoleDocente  = "docente"
	RoleStudente = "studente"
)

// Rule è una regola gruppo → ruolo. Priority resta per compatibilità con le
// righe di group_role_maps della 1.x ma non decide più nulla: fra più gruppi
// vince il ruolo più alto (RoleRank).
type Rule struct {
	Group    string
	Role     string
	Priority int32
}

// GroupNames sono i nomi dei gruppi di oauth_settings (nil o vuoto →
// default della 1.x).
type GroupNames struct {
	Direzione, Amministrazione, Docenti, Studenti *string
}

// DefaultRules replica defaultRulesFromSettings: Direzione e
// Amministrazione → admin, Docenti → docente, Studenti → studente, senza le
// regole con il nome vuoto (dopo il trim).
func DefaultRules(g GroupNames) []Rule {
	or := func(p *string, def string) string {
		if p == nil || *p == "" {
			return def
		}
		return *p
	}
	all := []Rule{
		{or(g.Direzione, "Direzione"), RoleAdmin, 1},
		{or(g.Amministrazione, "Amministrazione"), RoleAdmin, 2},
		{or(g.Docenti, "Docenti"), RoleDocente, 4},
		{or(g.Studenti, "Studenti"), RoleStudente, 5},
	}
	var out []Rule
	for _, r := range all {
		if jsTrim(r.Group) != "" {
			out = append(out, r)
		}
	}
	return out
}

// RoleRank ordina i ruoli assegnabili dai gruppi: admin > docente >
// studente; 0 per un ruolo sconosciuto.
func RoleRank(role string) int {
	switch role {
	case RoleAdmin:
		return 3
	case RoleDocente:
		return 2
	case RoleStudente:
		return 1
	}
	return 0
}

// ResolveRole è il ruolo che i gruppi dell'utente danno in Cadenza: fra le
// regole il cui gruppo (trim, minuscole) è fra quelli dell'utente vince il
// ruolo più alto (admin > docente > studente); "" se nessuna o se l'utente
// non ha gruppi. Diverge dalla 1.x (resolveCadenzaRole), dove vinceva la
// priority più bassa: con priority «invertite» la 1.x poteva dare il ruolo
// più basso a chi stava anche in un gruppo più alto.
func ResolveRole(groups []string, rules []Rule) string {
	if len(groups) == 0 {
		return ""
	}
	set := map[string]bool{}
	for _, g := range groups {
		set[strings.ToLower(jsTrim(g))] = true
	}
	best := ""
	for _, r := range rules {
		g := RuleKey(r.Group)
		if r.Group != "" && g != "" && set[g] && RoleRank(r.Role) > RoleRank(best) {
			best = r.Role
		}
	}
	return best
}

// RuleKey è il nome di una regola nella forma confrontata con i gruppi
// dell'utente: trim e minuscole; per un'unità organizzativa anche senza la
// "/" finale ("/Docenti/" vale "/docenti", la radice resta "/").
func RuleKey(name string) string {
	g := strings.ToLower(jsTrim(name))
	if strings.HasPrefix(g, "/") {
		if g = strings.TrimRight(g, "/"); g == "" {
			g = "/"
		}
	}
	return g
}

// GroupSnapshot è l'istantanea salvata in users.m365Groups:
// groups.map(g => String(g).toLowerCase()), senza trim.
func GroupSnapshot(groups []string) []string {
	out := make([]string, len(groups))
	for i, g := range groups {
		out[i] = strings.ToLower(g)
	}
	return out
}

// IsMultiTenantAuthority è isMultiTenantAuthority di services/users/
// findOrCreate.js: true se il tenant Microsoft configurato (common,
// organizations, consumers) ammette account di qualunque tenant. In quel
// caso l'email del profilo la decide l'amministratore di un altro tenant
// ("nOAuth") e non basta per collegare o creare un account.
func IsMultiTenantAuthority(tenant string) bool {
	switch strings.ToLower(jsTrim(tenant)) {
	case "common", "organizations", "consumers":
		return true
	}
	return false
}

// EmailTrusted dice se l'email del profilo identifica l'utente: no per
// Microsoft con un'authority multi-tenant e per Google con un'email
// dichiarata non verificata. Senza fiducia vale solo il match per ID del
// provider (OAuthEmailUntrustedError della 1.x).
func EmailTrusted(app App, p Profile) bool {
	if app.Provider == Microsoft {
		return !IsMultiTenantAuthority(app.Tenant)
	}
	return p.EmailVerified == nil || *p.EmailVerified
}
