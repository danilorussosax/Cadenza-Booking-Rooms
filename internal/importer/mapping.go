package importer

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
)

// Mapping fra le intestazioni del file e i campi dell'utente esterno:
// services/integrations/isidata/fieldMapping.js della 1.x.

// defaultAliases sono gli alias normalizzati di ogni campo, nell'ordine di
// DEFAULT_ALIASES (che è anche l'ordine delle chiavi di headerMap): il primo
// alias che combacia vince.
var defaultAliases = []struct {
	target  string
	aliases []string
}{
	{"externalId", []string{"matricola", "idstudente", "idutente", "idanagrafica", "codice", "iddocente", "idpersona", "matricoladoc", "matricoladocente", "matricolastudente"}},
	{"email", []string{"email", "emailistituzionale", "emailaccademica", "mail", "posta", "emailpersonale", "mailistituzionale", "postaelettronica"}},
	{"firstName", []string{"nome", "firstname", "givenname", "nomeproprio"}},
	{"lastName", []string{"cognome", "lastname", "surname", "familyname"}},
	{"role", []string{"ruolo", "tipo", "tipoutente", "figura", "qualifica"}},
	{"matricola", []string{"matricola", "numerodimatricola", "numeromatricola"}},
	{"courseCode", []string{"codicecorso", "corsocodice", "codcorso", "codiceindirizzo", "sad", "codicecds", "cds", "codcds", "corsodistudio"}},
	{"courseName", []string{"corso", "nomecorso", "descrizionecorso", "indirizzo", "classe", "descrizionecds", "descrcds", "nomecds"}},
	{"status", []string{"stato", "attivo", "isactive", "status", "iscritto", "statoiscrizione", "statoiscritto", "statocarriera"}},
	{"birthDate", []string{"datadinascita", "datanascita", "birthdate", "dataancita"}},
	{"contractType", []string{"tipocontratto", "tipologiacontratto", "tipologiacontrattuale", "contratto", "qualifica", "ruolo"}},
	{"userStatus", []string{"statoutente", "stato", "userstatus", "approvazione"}},
	{"isActive", []string{"attivo", "isactive", "active", "enabled", "abilitato"}},
}

// targetFields sono i campi mostrati dalla UI di mapping (TARGET_FIELDS).
var targetFields = []string{"matricola", "externalId", "email", "firstName", "lastName", "role", "courseCode", "courseName", "status", "contractType"}

var nonAlnumRE = regexp.MustCompile(`[^a-z0-9]+`)

// normalizeHeader è normalizeHeader: minuscole, accenti tolti (NFD senza i
// segni U+0300–U+036F), solo [a-z0-9].
func normalizeHeader(s string) string {
	d := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range d {
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		b.WriteRune(r)
	}
	return nonAlnumRE.ReplaceAllString(b.String(), "")
}

// Pairs è un oggetto JSON con le chiavi nell'ordine d'inserimento.
type Pairs struct {
	Keys []string
	Vals map[string]any
}

// NewPairs crea un oggetto vuoto.
func NewPairs() *Pairs { return &Pairs{Vals: map[string]any{}} }

// Set aggiunge o sostituisce una chiave (la posizione resta la prima).
func (p *Pairs) Set(k string, v any) {
	if _, ok := p.Vals[k]; !ok {
		p.Keys = append(p.Keys, k)
	}
	p.Vals[k] = v
}

// Get restituisce il valore di k.
func (p *Pairs) Get(k string) (any, bool) {
	v, ok := p.Vals[k]
	return v, ok
}

// MarshalJSON scrive le chiavi in ordine.
func (p *Pairs) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range p.Keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := marshalJS(k)
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		vb, err := marshalJS(p.Vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// headerMap è buildHeaderMap: per ogni campo l'intestazione del file che lo
// fornisce (prima l'override dell'admin, poi gli alias).
type headerMap = Pairs

func buildHeaderMap(headers []string, overrides *Pairs) *headerMap {
	norm := make([]string, len(headers))
	for i, h := range headers {
		norm[i] = normalizeHeader(h)
	}
	find := func(want string) (string, bool) {
		for i, n := range norm {
			if n == want {
				return headers[i], true
			}
		}
		return "", false
	}
	out := NewPairs()
	for _, t := range defaultAliases {
		if overrides != nil {
			if v, ok := overrides.Get(t.target); ok {
				if h, ok := find(normalizeHeader(v.(string))); ok {
					out.Set(t.target, h)
					continue
				}
			}
		}
		for _, a := range t.aliases {
			if h, ok := find(a); ok {
				out.Set(t.target, h)
				break
			}
		}
	}
	return out
}

// effectiveMapping è extractEffectiveMapping: tutti i campi della UI, null
// se non risolti.
func effectiveMapping(headers []string, hm *headerMap) *Pairs {
	present := map[string]bool{}
	for _, h := range headers {
		present[h] = true
	}
	out := NewPairs()
	for _, t := range targetFields {
		var v any
		if h, ok := hm.Get(t); ok && present[h.(string)] {
			v = h
		}
		out.Set(t, v)
	}
	return out
}

// ExternalUser è l'utente letto da una riga del file (la "lingua franca"
// fra provider e diff della 1.x). Le chiavi JSON seguono l'ordine con cui
// la 1.x costruisce l'oggetto: raw, poi contractType e courseId se presenti.
type ExternalUser struct {
	ExternalID   string
	Email        *string
	FirstName    string
	LastName     string
	Role         string
	Matricola    *string
	CourseCode   *string
	CourseName   *string
	Status       string
	Raw          *Pairs
	ContractType *string // solo docenti con una qualifica riconosciuta
	CourseID     *int32  // risolto dal diff con il catalogo dei corsi
}

// MarshalJSON scrive l'oggetto come JSON.stringify(ext).
func (e *ExternalUser) MarshalJSON() ([]byte, error) {
	p := NewPairs()
	p.Set("externalId", e.ExternalID)
	p.Set("email", e.Email)
	p.Set("firstName", e.FirstName)
	p.Set("lastName", e.LastName)
	p.Set("role", e.Role)
	p.Set("matricola", e.Matricola)
	p.Set("courseCode", e.CourseCode)
	p.Set("courseName", e.CourseName)
	p.Set("status", e.Status)
	p.Set("raw", e.Raw)
	if e.ContractType != nil {
		p.Set("contractType", *e.ContractType)
	}
	if e.CourseID != nil {
		p.Set("courseId", *e.CourseID)
	}
	return p.MarshalJSON()
}

// MappingWarning è un avviso di riga: { row?, msg }.
type MappingWarning struct {
	Row *int   `json:"row,omitempty"`
	Msg string `json:"msg"`
}

// fullNameRE riconosce le colonne "Cognome Nome" (normalizzate).
var fullNameRE = regexp.MustCompile(`^(cognomenome|nominativo|fullname|nomecompleto)$`)

// jsWhitespaceRE è /\s+/ di JavaScript.
var jsWhitespaceRE = regexp.MustCompile(jsSpace + `+`)

// applyMapping è applyMapping: la riga diventa un ExternalUser, oppure un
// messaggio se mancano i campi minimi.
func applyMapping(row map[string]string, keys []string, hm *headerMap) (*ExternalUser, string) {
	pick := func(target string) *string {
		h, ok := hm.Get(target)
		if !ok {
			return nil
		}
		v, ok := row[h.(string)]
		if !ok {
			return nil
		}
		if s := configkit.JSTrim(v); s != "" {
			return &s
		}
		return nil
	}
	externalID := pick("externalId")
	email := pick("email")
	fn, ln := pick("firstName"), pick("lastName")
	matricola := pick("matricola")
	if matricola == nil {
		matricola = externalID
	}
	if fn == nil || ln == nil {
		for _, k := range keys {
			if !fullNameRE.MatchString(normalizeHeader(k)) {
				continue
			}
			if v := row[k]; v != "" {
				parts := jsWhitespaceRE.Split(configkit.JSTrim(v), -1)
				if len(parts) >= 2 {
					if ln == nil {
						ln = &parts[0]
					}
					if fn == nil {
						rest := strings.Join(parts[1:], " ")
						fn = &rest
					}
				}
			}
			break
		}
	}
	if externalID == nil && email == nil {
		return nil, "riga senza matricola né email — impossibile matchare"
	}
	if fn == nil || ln == nil || *fn == "" || *ln == "" {
		return nil, "riga senza nome o cognome"
	}
	role := coerceRole(pick("role"))
	u := &ExternalUser{
		Email: lowerPtr(email), FirstName: *fn, LastName: *ln, Role: role, Matricola: matricola,
		CourseCode: pick("courseCode"), CourseName: pick("courseName"), Status: coerceStatus(pick("status")),
	}
	if role == "docente" {
		u.ContractType = coerceContractType(pick("contractType"))
	}
	if externalID != nil {
		u.ExternalID = *externalID
	} else {
		sum := sha1.Sum([]byte(strings.ToLower(*email)))
		u.ExternalID = "email_" + hex.EncodeToString(sum[:])[:12]
	}
	raw := NewPairs()
	for _, k := range keys {
		raw.Set(k, row[k])
	}
	u.Raw = raw
	return u, ""
}

func lowerPtr(p *string) *string {
	if p == nil {
		return nil
	}
	s := strings.ToLower(*p)
	return &s
}

// coerceStatus è coerceStatus: active o inactive (vuoto o sconosciuto →
// active).
func coerceStatus(raw *string) string {
	if raw == nil {
		return "active"
	}
	switch strings.ToLower(configkit.JSTrim(*raw)) {
	case "cessato", "non iscritto", "noniscritto", "n", "no", "false", "0", "i", "inactive", "disattivato", "sospeso",
		"laureato", "laureata", "trasferito", "trasferita", "cessata", "rinunciatario", "rinunciataria", "decaduto", "decaduta":
		return "inactive"
	}
	return "active"
}

// coerceRole è coerceRole: docente o studente (mai admin).
func coerceRole(raw *string) string {
	if raw == nil {
		return "studente"
	}
	s := strings.ToLower(configkit.JSTrim(*raw))
	if strings.HasPrefix(s, "doc") || strings.HasPrefix(s, "prof") {
		return "docente"
	}
	return "studente"
}

// tempoDefinitoRE è /tempo[\s._-]*definito/ della 1.x.
var tempoDefinitoRE = regexp.MustCompile(`tempo[` + jsSpaceClass + `._-]*definito`)

// coerceContractType è coerceContractType: le tipologie del Monte Ore
// (tempo_definito, collaborazione, titolare) e i codici storici
// contratto_orario e supplente, o nil (non sovrascrivere). "Titolare a
// tempo definito" è tempo_definito (correzione 88f7dad della 1.x).
func coerceContractType(raw *string) *string {
	if raw == nil {
		return nil
	}
	s := strings.ToLower(configkit.JSTrim(*raw))
	var out string
	switch {
	case s == "":
		return nil
	case tempoDefinitoRE.MatchString(s):
		out = "tempo_definito"
	case strings.Contains(s, "collabora") || strings.Contains(s, "co.co.co") || strings.Contains(s, "cococo"):
		out = "collaborazione"
	case strings.Contains(s, "titolare") || strings.Contains(s, "ordinario") || strings.Contains(s, "cattedra") || s == "tit":
		out = "titolare"
	case strings.Contains(s, "orario") || strings.Contains(s, "a contratto"):
		out = "contratto_orario"
	case strings.HasPrefix(s, "supp") || strings.Contains(s, "supplen"):
		out = "supplente"
	default:
		return nil
	}
	return &out
}

// OverridesError è un mappingOverrides non valido (400 VALIDATION_FAILED).
type OverridesError struct{ Msg string }

func (e *OverridesError) Error() string { return e.Msg }

// sanitizeOverrides è sanitizeOverrides: solo le chiavi note con un valore
// stringa non vuoto di al più 100 caratteri; nil se non ne resta nessuna.
// raw è il valore JSON (assente o null → nil).
func sanitizeOverrides(raw json.RawMessage) (*Pairs, error) {
	switch configkit.KindOf(raw) {
	case configkit.KindAbsent, configkit.KindNull:
		return nil, nil
	case configkit.KindObject:
	default:
		return nil, &OverridesError{"mappingOverrides deve essere un oggetto"}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, &OverridesError{"mappingOverrides deve essere un oggetto"}
	}
	out := NewPairs()
	for _, t := range defaultAliases {
		v, ok := fields[t.target]
		if !ok {
			continue
		}
		s, ok := configkit.StringOf(v)
		if !ok {
			continue
		}
		s = configkit.JSTrim(s)
		if s == "" || configkit.UTF16Len(s) > 100 {
			continue
		}
		out.Set(t.target, s)
	}
	if len(out.Keys) == 0 {
		return nil, nil
	}
	return out, nil
}

// parseOverridesInput è parseOverridesInput della preview: il campo del
// form (una stringa JSON, al più 4096 caratteri) o un valore già decodificato.
func parseOverridesInput(raw json.RawMessage) (*Pairs, error) {
	if !configkit.Truthy(raw) {
		return nil, nil
	}
	if s, ok := configkit.StringOf(raw); ok {
		if configkit.UTF16Len(s) > 4096 {
			return nil, &OverridesError{"mappingOverrides troppo grande"}
		}
		if !json.Valid([]byte(s)) {
			return nil, &OverridesError{"mappingOverrides JSON non valido"}
		}
		raw = json.RawMessage(s)
	}
	return sanitizeOverrides(raw)
}
