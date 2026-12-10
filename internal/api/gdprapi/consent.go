package gdprapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// validConsentTypes sono VALID_CONSENT_TYPES della 1.x.
var validConsentTypes = []string{"privacy_policy", "terms", "marketing"}

// maxPolicyVersion è la lunghezza massima di policyVersion (VARCHAR(40)).
const maxPolicyVersion = 40

// consentJSON è un consenso nelle risposte (decidedAt = createdAt).
type consentJSON struct {
	ConsentType   string     `json:"consentType"`
	Granted       bool       `json:"granted"`
	PolicyVersion string     `json:"policyVersion"`
	DecidedAt     jsonx.Time `json:"decidedAt"`
}

// getConsents è GET /consent: per ogni tipo il consenso più recente, in un
// oggetto con le chiavi nell'ordine in cui compaiono (dal più recente).
func (h *handlers) getConsents(w http.ResponseWriter, r *http.Request) error {
	uid, err := userID(identity(r))
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.GdprConsents(r.Context(), uid)
	if err != nil {
		return err
	}
	// L'oggetto "latest" della 1.x: chiavi nell'ordine di inserimento.
	var buf bytes.Buffer
	buf.WriteByte('{')
	seen := map[string]bool{}
	for _, c := range rows {
		if seen[c.ConsentType] {
			continue
		}
		if len(seen) > 0 {
			buf.WriteByte(',')
		}
		seen[c.ConsentType] = true
		key, _ := json.Marshal(c.ConsentType)
		val, err := marshal(consentJSON{c.ConsentType, c.Granted, c.PolicyVersion, jsonx.NewTime(c.CreatedAt)})
		if err != nil {
			return err
		}
		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(val)
	}
	buf.WriteByte('}')
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Consents json.RawMessage `json:"consents"`
	}{buf.Bytes()})
}

// postConsent è POST /consent: un nuovo record, mai un aggiornamento.
func (h *handlers) postConsent(w http.ResponseWriter, r *http.Request) error {
	uid, err := userID(identity(r))
	if err != nil {
		return err
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	consentType, ok := configkit.StringOf(body["consentType"])
	if !ok || !contains(validConsentTypes, consentType) {
		return apierror.New(apierror.CodeInvalidConsentType, "consentType non valido")
	}
	granted, ok := configkit.BoolOf(body["granted"])
	if !ok {
		return apierror.New(apierror.CodeInvalidGranted, "granted deve essere booleano")
	}
	// (policyVersion || '').toString().trim()
	version := ""
	if raw := body["policyVersion"]; configkit.Truthy(raw) {
		version = configkit.JSTrim(configkit.ToString(raw))
	}
	if version == "" || configkit.UTF16Len(version) > maxPolicyVersion {
		return apierror.New(apierror.CodeInvalidPolicyVersion, "policyVersion mancante o troppo lunga")
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	row, err := q.GdprInsertConsent(r.Context(), tenantdb.GdprInsertConsentParams{
		UserID:        uid,
		ConsentType:   tenantdb.EnumUserConsentsConsentType(consentType),
		Granted:       granted,
		PolicyVersion: version,
		Ip:            optional(h.clientIP(r)),
		UserAgent:     userAgent(r, 500),
		Now:           configkit.JSMillis(h.now()),
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, struct {
		Consent consentJSON `json:"consent"`
	}{consentJSON{row.ConsentType, row.Granted, row.PolicyVersion, jsonx.NewTime(row.CreatedAt)}})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// userAgent è (req.get('user-agent') || ”).slice(0, n) || null: l'header
// letto come Latin-1 (Node) e tagliato in unità UTF-16.
func userAgent(r *http.Request, n int) *string {
	return optional(audit.SliceUTF16(audit.Latin1(r.Header.Get("User-Agent")), n))
}

// marshal è JSON.stringify senza escape HTML.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// writeAudit è writeGdprAudit della 1.x: una riga agganciata alla catena;
// un errore non blocca l'operazione e finisce nel log.
func (h *handlers) writeAudit(r *http.Request, action string, status int, response audit.Value) {
	ctx := r.Context()
	db, ok := reqctx.TenantDB(ctx)
	if !ok {
		h.log.WarnContext(ctx, "gdpr audit log write failed", "err", "nessun database dell'istituto nel contesto")
		return
	}
	u := identity(r)
	id := u.ID
	e := audit.Entry{Record: audit.Record{
		ActorID:    &id,
		Action:     action,
		TargetType: "gdpr",
		TargetID:   &id,
		Path:       originalURL(r),
		StatusCode: status,
		Payload:    audit.NullValue(),
		Response:   response,
		IP:         optional(h.clientIP(r)),
		UserAgent:  userAgent(r, 255),
	}}
	if _, _, err := audit.Append(context.WithoutCancel(ctx), db, e, h.now()); err != nil {
		h.log.WarnContext(ctx, "gdpr audit log write failed", "err", err, "action", action)
	}
}

// originalURL è req.originalUrl: percorso grezzo più query.
func originalURL(r *http.Request) string {
	if len(r.RequestURI) > 0 && r.RequestURI[0] == '/' {
		return r.RequestURI
	}
	return r.URL.RequestURI()
}

// counts è un oggetto di contatori per la colonna response dell'audit.
func counts(pairs ...any) audit.Value {
	members := make([]audit.Member, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		members = append(members, audit.Member{Key: pairs[i].(string), Val: audit.NumberValue(float64(pairs[i+1].(int)))})
	}
	return audit.ObjectValue(members...)
}

// itoa64 formatta un id per il nome del file dell'export.
func itoa64(n int64) string { return strconv.FormatInt(n, 10) }
