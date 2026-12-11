package mailadminapi

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// settingsJSON è toSafeJson di routes/mailSettings.js: la password non c'è,
// solo passwordSet. Port è il valore come lo ha la riga (dopo una PUT, come
// è arrivato nel corpo: la 1.x risponde "587" se riceve "587").
type settingsJSON struct {
	IsEnabled                   *bool           `json:"isEnabled"`
	Host                        *string         `json:"host"`
	Port                        json.RawMessage `json:"port"`
	Secure                      *bool           `json:"secure"`
	Username                    *string         `json:"username"`
	PasswordSet                 bool            `json:"passwordSet"`
	FromAddress                 *string         `json:"fromAddress"`
	FromName                    *string         `json:"fromName"`
	ReplyTo                     *string         `json:"replyTo"`
	ThrottlePerRecipientPerHour int32           `json:"throttlePerRecipientPerHour"`
	Source                      string          `json:"source"`
	UpdatedAt                   *jsonx.Time     `json:"updatedAt,omitempty"`
}

func newSettingsJSON(row *tenantdb.MailSetting, port json.RawMessage) settingsJSON {
	if row == nil {
		f := false
		return settingsJSON{
			IsEnabled: &f, Port: json.RawMessage("587"), Secure: &f, Source: "env-fallback",
		}
	}
	if port == nil {
		port = configkit.JSON(row.Port)
	}
	source := "database-disabled"
	if row.IsEnabled != nil && *row.IsEnabled {
		source = "database"
	}
	t := jsonx.NewTime(row.UpdatedAt)
	return settingsJSON{
		IsEnabled: row.IsEnabled, Host: row.Host, Port: port, Secure: row.Secure, Username: row.Username,
		PasswordSet: row.PasswordEncrypted != nil && *row.PasswordEncrypted != "",
		FromAddress: row.FromAddress, FromName: row.FromName, ReplyTo: row.ReplyTo,
		ThrottlePerRecipientPerHour: row.ThrottlePerRecipientPerHour, Source: source, UpdatedAt: &t,
	}
}

// settingsGet è GET /api/admin/mail-settings.
func (h *handlers) settingsGet(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	var settings settingsJSON
	row, err := q.MailAdminSettings(r.Context())
	switch {
	case configkit.IsNoRows(err):
		settings = newSettingsJSON(nil, nil)
	case err != nil:
		return err
	default:
		settings = newSettingsJSON(&row, nil)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"settings":    settings,
		"envFallback": map[string]bool{"hasEnvHost": h.env != nil && h.env.Host != ""},
	})
}

// settingsPut è PUT /api/admin/mail-settings: crea la riga se manca, poi
// applica i soli campi presenti (password: assente = invariata, "" o null =
// tolta, altrimenti cifrata) e salva se qualcosa cambia.
func (h *handlers) settingsPut(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	v := configkit.Validation{Location: "body"}
	v.Custom(b, "host", configkit.OptionalNull, configkit.IsString)
	v.Standard(b, "port", configkit.Optional, configkit.IsInt(configkit.F(1), configkit.F(65535)))
	v.Standard(b, "secure", configkit.Optional, configkit.IsBoolean)
	v.Custom(b, "username", configkit.OptionalNull, configkit.IsString)
	v.Custom(b, "password", configkit.OptionalNull, configkit.IsString)
	v.Standard(b, "fromAddress", configkit.OptionalNull, configkit.IsEmail)
	v.Custom(b, "fromName", configkit.OptionalNull, configkit.IsString)
	v.Standard(b, "replyTo", configkit.OptionalNull, configkit.IsEmail)
	v.Standard(b, "isEnabled", configkit.Optional, configkit.IsBoolean)
	v.Standard(b, "throttlePerRecipientPerHour", configkit.Optional, configkit.IsInt(configkit.F(0), configkit.F(1000)))
	if v.Failed() {
		return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	// port e throttle come array passano i validatori elemento per elemento
	// ma la colonna non li accetta (nella 1.x: errore del database, 500).
	for _, k := range []string{"port", "throttlePerRecipientPerHour", "secure", "isEnabled", "fromAddress", "replyTo"} {
		if configkit.KindOf(b[k]) == configkit.KindArray {
			return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails([]configkit.FieldError{{
				Type: "field", Value: b[k], Msg: "Invalid value", Path: k, Location: "body",
			}}))
		}
	}

	var out tenantdb.MailSetting
	var portOut json.RawMessage
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		now := h.clock()
		cur, err := q.MailAdminSettingsForUpdate(r.Context())
		if configkit.IsNoRows(err) {
			if _, err := q.MailAdminCreateSettings(r.Context(), now); err != nil && !configkit.IsNoRows(err) {
				return err
			}
			cur, err = q.MailAdminSettingsForUpdate(r.Context())
		}
		if err != nil {
			return err
		}
		next, changed := cur, false
		setStr := func(dst **string, k string) {
			raw, ok := b[k]
			if !ok {
				return
			}
			var val *string
			if s, ok := configkit.StringOf(raw); ok && s != "" {
				val = &s
			}
			if !strPtrEq(*dst, val) {
				changed = true
			}
			*dst = val
		}
		setBool := func(dst **bool, k string) {
			raw, ok := b[k]
			if !ok {
				return
			}
			val := configkit.Truthy(raw)
			if *dst == nil || **dst != val {
				changed = true
			}
			*dst = &val
		}
		setStr(&next.Host, "host")
		if raw, ok := b["port"]; ok {
			n, _ := configkit.Number(raw)
			p := int32(n)
			if n > math.MaxInt32 || n < math.MinInt32 {
				p = math.MaxInt32
			}
			// _.isEqual: "587" e 587 sono diversi.
			if _, isNum := configkit.NumberOf(raw); !isNum || next.Port == nil || float64(*next.Port) != n {
				changed = true
			}
			next.Port = &p
			portOut = raw
		}
		setBool(&next.Secure, "secure")
		setStr(&next.Username, "username")
		if raw, ok := b["password"]; ok {
			var enc *string
			if s, _ := configkit.StringOf(raw); s != "" {
				e, err := Encrypt(s, h.key)
				if err != nil {
					return err
				}
				enc = &e
			}
			if !strPtrEq(next.PasswordEncrypted, enc) {
				changed = true
			}
			next.PasswordEncrypted = enc
		}
		setStr(&next.FromAddress, "fromAddress")
		setStr(&next.FromName, "fromName")
		setStr(&next.ReplyTo, "replyTo")
		setBool(&next.IsEnabled, "isEnabled")
		if raw, ok := b["throttlePerRecipientPerHour"]; ok {
			n, _ := configkit.Number(raw)
			t := int32(math.Max(0, math.Floor(n)))
			if t != next.ThrottlePerRecipientPerHour {
				changed = true
			}
			next.ThrottlePerRecipientPerHour = t
		}
		if !changed {
			out = cur
			return nil
		}
		var port *int64
		if next.Port != nil {
			p := int64(*next.Port)
			port = &p
		}
		out, err = q.MailAdminSaveSettings(r.Context(), tenantdb.MailAdminSaveSettingsParams{
			IsEnabled: next.IsEnabled, Host: next.Host, Port: port, Secure: next.Secure, Username: next.Username,
			PasswordEncrypted: next.PasswordEncrypted, FromAddress: next.FromAddress, FromName: next.FromName,
			ReplyTo: next.ReplyTo, Throttle: int64(next.ThrottlePerRecipientPerHour), Now: now,
		})
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"settings": newSettingsJSON(&out, portOut)})
}

func strPtrEq(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// testResult è la risposta degli invii di prova: { ok, sentTo, kind? } se
// riuscito, { ok: false, error, raw? } altrimenti (sempre 200).
type testResult struct {
	OK     bool            `json:"ok"`
	SentTo json.RawMessage `json:"sentTo,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Error  string          `json:"error,omitempty"`
	Raw    *string         `json:"raw,omitempty"`
}

// sendTest è sendTestEmail della 1.x: configurazione riletta, poi invio
// immediato con il Sender.
func (h *handlers) sendTest(r *http.Request, to json.RawMessage, subject, html string) (testResult, error) {
	q, err := configkit.Queries(r)
	if err != nil {
		return testResult{}, err
	}
	cfg, err := h.smtpConfig(r.Context(), q)
	if err != nil {
		return testResult{}, err
	}
	if cfg == nil {
		return testResult{Error: "Configurazione SMTP mancante o disabilitata"}, nil
	}
	if subject == "" {
		subject = "Test invio email · Cadenza"
	}
	msg := Message{From: cfg.From, To: configkit.ToString(to), ReplyTo: cfg.ReplyTo, Subject: subject, HTML: html}
	if err := h.sender.Send(r.Context(), *cfg, msg); err != nil {
		raw := err.Error()
		return testResult{Error: smtpHumanError(raw), Raw: &raw}, nil
	}
	return testResult{OK: true, SentTo: to}, nil
}

// settingsTest è POST /api/admin/mail-settings/test: invia una mail di prova
// a "to" (senza validazione, come la 1.x) o all'admin.
func (h *handlers) settingsTest(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	to := b["to"]
	if !configkit.Truthy(to) {
		to = configkit.JSON(configkit.Identity(r).Email)
	}
	message := "Questo è un messaggio di test inviato dalla pagina amministrazione del server di posta. Se lo ricevi, la configurazione SMTP è corretta."
	if configkit.Truthy(b["message"]) {
		message = configkit.ToString(b["message"])
	}
	now := h.now().In(configkit.Location(r, h.loc))
	html := `<!doctype html><html><body style="font-family:-apple-system,sans-serif;padding:24px">
        <h2 style="color:#3762aa">Cadenza · email di test</h2>
        <p>` + testEscape(message) + `</p>
        <p style="color:#9aa5b4;font-size:11px;margin-top:32px">Inviato il ` + formatNotification(now, true) + `</p>
      </body></html>`
	res, err := h.sendTest(r, to, "Test invio · Cadenza", html)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, res)
}

// testEscape è escapeHtml di services/emailService.js (non tocca l'apice).
var testEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func testEscape(s string) string { return testEscaper.Replace(s) }

// smtpHumanError è smtpHumanError della 1.x: un messaggio comprensibile per
// gli errori SMTP più comuni. Oltre ai messaggi di Node riconosce quelli
// equivalenti di Go (net, crypto/tls, go-mail), che SMTPSender restituisce.
func smtpHumanError(msg string) string {
	switch {
	case reMismatch.MatchString(msg):
		return "Mismatch porta/protocollo SMTP. Tipicamente: porta 465 richiede TLS implicito (secure ON); porta 587 richiede STARTTLS (secure OFF). Verifica la combinazione."
	case reDNS.MatchString(msg):
		m := reNotFoundHost.FindStringSubmatch(msg)
		if m == nil {
			m = reLookupHost.FindStringSubmatch(msg)
		}
		if m != nil {
			host := m[1]
			if reTypo.MatchString(host) {
				return `Host SMTP non raggiungibile (DNS): "` + host + `". Sembra un typo: forse intendevi "smtp.` + host[5:] + `"?`
			}
			return `Host SMTP non raggiungibile (DNS): "` + host + `". Controlla il nome del server.`
		}
		return "Host SMTP non raggiungibile (DNS). Controlla il nome del server."
	case reConn.MatchString(msg):
		return "Connessione rifiutata o scaduta. Verifica host, porta e firewall."
	case reGoCert.MatchString(msg):
		return "Certificato TLS non verificabile (self-signed). Contatta il provider SMTP."
	case reAuth.MatchString(msg):
		return `Autenticazione SMTP fallita: username o password errati (per Google/Microsoft serve una "App password").`
	case reCert.MatchString(msg):
		return "Certificato TLS non verificabile (self-signed). Contatta il provider SMTP."
	}
	return msg
}

var (
	reMismatch     = regexp.MustCompile(`(?i)wrong version number|SSL routines|unsupported protocol|first record does not look like a TLS handshake`)
	reDNS          = regexp.MustCompile(`(?i)getaddrinfo|ENOTFOUND|no such host`)
	reLookupHost   = regexp.MustCompile(`(?i)lookup ([^\s:]+)(?: on \S+)?: no such host`)
	reNotFoundHost = regexp.MustCompile(`(?i)ENOTFOUND[\t\n\v\f\r \x{a0}\x{feff}]+([^\t\n\v\f\r \x{a0}\x{feff}]+)`)
	reTypo         = regexp.MustCompile(`(?i)^smpt\.`)
	reConn         = regexp.MustCompile(`(?i)ECONNREFUSED|ETIMEDOUT|ECONNRESET|connection refused|i/o timeout|connection reset|deadline exceeded`)
	reAuth         = regexp.MustCompile(`(?i)535|EAUTH|auth`)
	reCert         = regexp.MustCompile(`(?i)self.signed|unable to verify`)
	// reGoCert va prima di reAuth: "unknown authority" contiene "auth".
	reGoCert = regexp.MustCompile(`x509:`)
)
