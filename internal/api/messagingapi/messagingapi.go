// Package messagingapi espone bot e messaggistica con le stesse risposte
// della 1.x (backend/routes/messagingSettings.js, messagingWebhook.js e
// botBindings.js):
//
//	GET    /api/admin/messaging-settings                          canali (senza segreti)
//	PUT    /api/admin/messaging-settings/{channel}                abilitazione, impostazioni, credenziali
//	POST   /api/admin/messaging-settings/{channel}/test           prova delle credenziali
//	GET    /api/admin/messaging-settings/{channel}/webhook-info   stato del webhook Telegram
//	POST   /api/admin/messaging-settings/{channel}/auto-configure configurazione del bot Telegram
//	GET    /api/messaging/whatsapp_cloud/webhook                  verifica di Meta
//	POST   /api/messaging/{telegram,whatsapp_cloud,signal_cli}/webhook
//	GET    /api/users/me/bot-bindings                             collegamenti dell'utente
//	POST   /api/users/me/bot-bindings/init                        codice di collegamento
//	POST   /api/users/me/bot-bindings/confirm                     501, come la 1.x
//	DELETE /api/users/me/bot-bindings/{id}                        revoca
//
// Le rotte admin richiedono un admin approvato (configkit), quelle dei
// collegamenti un utente autenticato, i webhook sono pubblici.
//
// Multi-istituto: ogni istituto ha il suo bot, configurato nel proprio
// database. Il webhook arriva sull'host dell'istituto (il bot Telegram è
// registrato da auto-configure su https://<host>/api/messaging/telegram/
// webhook), la catena del core risolve l'istituto dall'host e il webhook si
// autentica con le credenziali di quell'istituto: secret_token di Telegram
// (X-Telegram-Bot-Api-Secret-Token), firma HMAC-SHA256 di Meta sul corpo
// grezzo (X-Hub-Signature-256, appSecret), segreto condiviso di signal-cli
// (X-Signal-Webhook-Secret). Un webhook firmato per un istituto e mandato a
// un altro risponde 401; un canale non abilitato 404.
//
// I token dei canali sono cifrati in messaging_settings.credentialsEncrypted
// (settingscrypt, lo stesso formato della 1.x) e non escono mai: le
// risposte dicono solo quali credenziali sono impostate (credentialsSet).
//
// Il webhook risponde 200 subito dopo la verifica e poi elabora il
// messaggio, come la 1.x (Telegram e Meta ritentano se la risposta tarda):
// l'handler tiene la connessione al database dell'istituto fino alla fine e
// manda la risposta con Deps.Channels, in modo sincrono come la 1.x (nessuna
// coda dei messaggi in uscita).
//
// Differenze volute rispetto alla 1.x:
//
//   - un errore durante la lettura della configurazione del webhook risponde
//     500 (la 1.x non risponde affatto e la richiesta resta appesa);
//   - credenziali non decifrabili valgono {} anche in webhook-info e
//     auto-configure (la 1.x risponde 500 per un TypeError);
//   - un id di collegamento non numerico risponde 404 (la 1.x 500);
//   - revocare un collegamento cancella sessione e collegamento nella
//     stessa transazione;
//   - auto-configure non tiene lock sul database mentre chiama Telegram e
//     scrive solo i campi che cambia (segreto generato, abilitazione).
//
// Le differenze del bot (comandi e wizard) sono in internal/messaging.
package messagingapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/messaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// SettingsKey cifra e decifra le credenziali dei canali (la chiave delle
	// impostazioni dell'istituto, come per SMTP e OAuth). Obbligatoria.
	SettingsKey settingscrypt.Key
	// Bot elabora i messaggi dei webhook. Obbligatorio, salvo Bookings.
	Bot *messaging.Bot
	// Bookings, se Bot è nil, crea un Bot con i default della 1.x.
	Bookings messaging.Bookings
	// Channels invia le risposte e prova le credenziali; nil → le API vere
	// (messaging.NewHTTPChannels).
	Channels messaging.Channels
	// Telegram sono le Bot API per auto-configure e webhook-info; nil → le
	// API vere.
	Telegram messaging.TelegramAPI
	// PublicOrigin è l'origine pubblica dell'istituto della richiesta
	// (FRONTEND_URL della 1.x), base dell'URL del webhook Telegram; nil →
	// "https://" + host della richiesta.
	PublicOrigin func(*http.Request) string
	// Location è il fuso dell'istituto; nil → quello del tenant della
	// richiesta, o Europe/Rome.
	Location *time.Location
	// WebhookTimeout limita l'elaborazione di un messaggio dopo la risposta
	// al provider; 0 → 60 s.
	WebhookTimeout time.Duration
	// BcryptCost del codice di collegamento; 0 → 10, come la 1.x.
	BcryptCost int
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Logger; nil → slog.Default().
	Logger *slog.Logger
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	key      settingscrypt.Key
	bot      *messaging.Bot
	channels messaging.Channels
	telegram messaging.TelegramAPI
	origin   func(*http.Request) string
	loc      *time.Location
	timeout  time.Duration
	cost     int
	now      func() time.Time
	log      *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto e saper aprire transazioni. Con
// dipendenze non valide va in panic, come le altre Register.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("messagingapi", mux, deps.Authenticate)
	if !deps.SettingsKey.Valid() {
		panic("messagingapi: Deps.SettingsKey obbligatoria")
	}
	h := &handlers{
		key: deps.SettingsKey, bot: deps.Bot, channels: deps.Channels, telegram: deps.Telegram,
		origin: deps.PublicOrigin, loc: deps.Location, timeout: deps.WebhookTimeout,
		cost: deps.BcryptCost, now: deps.Now, log: deps.Logger,
	}
	if h.now == nil {
		h.now = time.Now
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.bot == nil {
		if deps.Bookings == nil {
			panic("messagingapi: Deps.Bot o Deps.Bookings obbligatorio")
		}
		bot, err := messaging.NewBot(messaging.BotConfig{Bookings: deps.Bookings, Now: deps.Now, Logger: h.log})
		if err != nil {
			panic("messagingapi: " + err.Error())
		}
		h.bot = bot
	}
	if h.channels == nil || h.telegram == nil {
		real := messaging.NewHTTPChannels(messaging.HTTPConfig{})
		if h.channels == nil {
			h.channels = real
		}
		if h.telegram == nil {
			h.telegram = real
		}
	}
	if h.origin == nil {
		h.origin = func(r *http.Request) string { return "https://" + r.Host }
	}
	if h.timeout <= 0 {
		h.timeout = 60 * time.Second
	}

	rt.Admin("GET /api/admin/messaging-settings", h.listSettings)
	rt.Admin("PUT /api/admin/messaging-settings/{channel}", h.putSettings)
	rt.Admin("POST /api/admin/messaging-settings/{channel}/test", h.testChannel)
	rt.Admin("GET /api/admin/messaging-settings/{channel}/webhook-info", h.webhookInfo)
	rt.Admin("POST /api/admin/messaging-settings/{channel}/auto-configure", h.autoConfigure)

	rt.Authed("GET /api/users/me/bot-bindings", h.listBindings)
	rt.Authed("POST /api/users/me/bot-bindings/init", h.initBinding)
	rt.Authed("POST /api/users/me/bot-bindings/confirm", h.confirmBinding)
	rt.Authed("DELETE /api/users/me/bot-bindings/{id}", h.deleteBinding)

	mux.Handle("GET /api/messaging/whatsapp_cloud/webhook", http.HandlerFunc(h.whatsappVerify))
	for _, ch := range messaging.WebhookChannels {
		mux.Handle("POST /api/messaging/"+ch+"/webhook", h.webhook(ch))
	}
}

func (h *handlers) clock() time.Time { return configkit.JSMillis(h.now()) }

// tenantKey identifica l'istituto della richiesta per i limiti in memoria.
func tenantKey(r *http.Request) string {
	if t, ok := tenancy.FromContext(r.Context()); ok {
		return t.ID()
	}
	return ""
}

// conn è la connessione dell'istituto con le transazioni.
func conn(r *http.Request) (messaging.Conn, error) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		return nil, errors.New("messagingapi: nessun database dell'istituto nel contesto")
	}
	c, ok := db.(messaging.Conn)
	if !ok {
		return nil, errors.New("messagingapi: la connessione dell'istituto non apre transazioni")
	}
	return c, nil
}

// ---------------------------------------------------------------------------
// Impostazioni dei canali
// ---------------------------------------------------------------------------

const keepPlaceholder = "__KEEP__"

// telegramTokenRE è TELEGRAM_TOKEN_RE della 1.x (formato di @BotFather).
var telegramTokenRE = regexp.MustCompile(`^\d{6,}:[A-Za-z0-9_-]{30,}$`)

func errChannelInvalid() error {
	return apierror.New(apierror.CodeChannelInvalid, "Canale non supportato")
}

// settingsJSON è row.settings ?? {}.
func settingsJSON(v audit.Value) json.RawMessage {
	if v.Kind == audit.Null {
		return json.RawMessage("{}")
	}
	return json.RawMessage(audit.Stringify(v))
}

// credentialsSet è safeDecryptKeys della 1.x: { chiave: true } per ogni
// credenziale salvata, mai i valori.
func (h *handlers) credentialsSet(enc *string) json.RawMessage {
	v := messaging.DecryptCredentials(h.key, enc)
	members := make([]audit.Member, 0, len(v.Obj))
	for _, m := range v.Obj {
		members = append(members, audit.Member{Key: m.Key, Val: audit.BoolValue(true)})
	}
	return json.RawMessage(audit.Stringify(audit.ObjectValue(members...)))
}

type settingsDTO struct {
	Channel        string          `json:"channel"`
	IsEnabled      bool            `json:"isEnabled"`
	Settings       json.RawMessage `json:"settings"`
	CredentialsSet json.RawMessage `json:"credentialsSet"`
}

func (h *handlers) dto(row tenantdb.MessagingSetting) settingsDTO {
	return settingsDTO{
		Channel:        row.Channel,
		IsEnabled:      row.IsEnabled,
		Settings:       settingsJSON(messaging.SettingsValue(row.Settings)),
		CredentialsSet: h.credentialsSet(row.CredentialsEncrypted),
	}
}

func (h *handlers) listSettings(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.MessagingSettingsAll(r.Context())
	if err != nil {
		return err
	}
	byChannel := map[string]tenantdb.MessagingSetting{}
	for _, row := range rows {
		byChannel[row.Channel] = row
	}
	out := make([]settingsDTO, 0, len(messaging.SupportedChannels))
	for _, ch := range messaging.SupportedChannels {
		row, ok := byChannel[ch]
		if !ok {
			row = tenantdb.MessagingSetting{Channel: ch}
		}
		out = append(out, h.dto(row))
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"settings": out})
}

// field legge un campo del corpo con la semantica di JavaScript.
func field(body configkit.Body, k string) audit.Value {
	raw, ok := body[k]
	if !ok {
		return audit.Value{}
	}
	v, err := audit.ParseJSON(raw)
	if err != nil {
		return audit.Value{}
	}
	return v
}

// jsEntries è Object.entries: prima le chiavi indice di array in ordine
// numerico, poi le altre nell'ordine di inserimento.
func jsEntries(v audit.Value) []audit.Member {
	var idx, other []audit.Member
	for _, m := range v.Obj {
		if isArrayIndex(m.Key) {
			idx = append(idx, m)
		} else {
			other = append(other, m)
		}
	}
	for i := 1; i < len(idx); i++ {
		for j := i; j > 0 && indexLess(idx[j].Key, idx[j-1].Key); j-- {
			idx[j], idx[j-1] = idx[j-1], idx[j]
		}
	}
	return append(idx, other...)
}

func isArrayIndex(k string) bool {
	if k == "" || (len(k) > 1 && k[0] == '0') {
		return false
	}
	n, err := strconv.ParseUint(k, 10, 32)
	return err == nil && n < 1<<32-1
}

func indexLess(a, b string) bool {
	x, _ := strconv.ParseUint(a, 10, 32)
	y, _ := strconv.ParseUint(b, 10, 32)
	return x < y
}

// orderedCreds è un oggetto di credenziali con l'ordine delle proprietà di
// JavaScript ({ ...previous } e assegnazioni successive).
type orderedCreds struct{ members []audit.Member }

func (o *orderedCreds) set(k string, v audit.Value) {
	for i := range o.members {
		if o.members[i].Key == k {
			o.members[i].Val = v
			return
		}
	}
	o.members = append(o.members, audit.Member{Key: k, Val: v})
}

func (o *orderedCreds) del(k string) {
	for i := range o.members {
		if o.members[i].Key == k {
			o.members = append(o.members[:i], o.members[i+1:]...)
			return
		}
	}
}

func (o *orderedCreds) value() audit.Value { return audit.ObjectValue(o.members...) }

// isObject è x && typeof x === 'object' (oggetti e array).
func isObject(v audit.Value) bool { return v.Kind == audit.Object || v.Kind == audit.Array }

func (h *handlers) putSettings(w http.ResponseWriter, r *http.Request) error {
	channel := r.PathValue("channel")
	if !messaging.IsSupported(channel) {
		return errChannelInvalid()
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	isEnabled, settings, credentials := field(body, "isEnabled"), field(body, "settings"), field(body, "credentials")
	var tokenErr error
	if channel == messaging.Telegram && isObject(credentials) {
		if tok, ok := credentials.Get("botToken"); ok && tok.Kind == audit.String && tok.Str != keepPlaceholder && tok.Str != "" {
			if !telegramTokenRE.MatchString(configkit.JSTrim(tok.Str)) {
				tokenErr = apierror.New(apierror.CodeTelegramTokenInvalid,
					"Formato botToken Telegram non valido. Atteso \"<botId>:<segreto>\" come fornito da @BotFather.")
			}
		}
	}
	var out tenantdb.MessagingSetting
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		ctx := r.Context()
		row, err := lockOrCreate(ctx, q, channel, h.clock())
		if err != nil || tokenErr != nil {
			// Come la 1.x, la riga del canale nasce anche se poi il token
			// è rifiutato.
			return err
		}
		changed := false
		next := row.IsEnabled
		if isEnabled.Kind == audit.Bool && isEnabled.Bool != row.IsEnabled {
			next, changed = isEnabled.Bool, true
		}
		nextSettings := row.Settings
		if isObject(settings) {
			old := messaging.SettingsValue(row.Settings)
			if row.Settings == nil || audit.StableStringify(old) != audit.StableStringify(settings) {
				nextSettings, changed = []byte(audit.Stringify(settings)), true
			}
		}
		nextCreds := row.CredentialsEncrypted
		if isObject(credentials) {
			merged := &orderedCreds{}
			for _, m := range messaging.DecryptCredentials(h.key, row.CredentialsEncrypted).Obj {
				merged.set(m.Key, m.Val)
			}
			for _, m := range jsEntries(credentials) {
				switch {
				case m.Val.Kind == audit.String && m.Val.Str == keepPlaceholder:
				case m.Val.Kind == audit.Null || (m.Val.Kind == audit.String && m.Val.Str == ""):
					merged.del(m.Key)
				default:
					merged.set(m.Key, audit.StringValue(configkit.ToString(json.RawMessage(audit.Stringify(m.Val)))))
				}
			}
			nextCreds = nil
			if len(merged.members) > 0 {
				enc, err := h.key.Encrypt(audit.Stringify(merged.value()))
				if err != nil {
					return err
				}
				nextCreds = &enc
			}
			if !samePtr(nextCreds, row.CredentialsEncrypted) {
				changed = true
			}
		}
		if !changed {
			out = row
			return nil
		}
		out, err = q.MessagingSettingsSave(ctx, tenantdb.MessagingSettingsSaveParams{
			IsEnabled: next, Settings: nextSettings, CredentialsEncrypted: nextCreds, Now: h.clock(), ID: row.ID,
		})
		return err
	})
	if err != nil {
		return configkit.MapDBError(err)
	}
	if tokenErr != nil {
		return tokenErr
	}
	return configkit.WriteJSON(w, http.StatusOK, h.dto(out))
}

func samePtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// lockOrCreate legge la riga del canale con FOR UPDATE, creandola se manca
// (findOne + create della 1.x, sicura con richieste concorrenti).
func lockOrCreate(ctx context.Context, q *tenantdb.Queries, channel string, now time.Time) (tenantdb.MessagingSetting, error) {
	row, err := q.MessagingSettingsForUpdate(ctx, channel)
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	row, err = q.MessagingSettingsInsert(ctx, tenantdb.MessagingSettingsInsertParams{Channel: channel, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return q.MessagingSettingsForUpdate(ctx, channel)
	}
	return row, err
}

func (h *handlers) testChannel(w http.ResponseWriter, r *http.Request) error {
	channel := r.PathValue("channel")
	if !messaging.IsSupported(channel) {
		return errChannelInvalid()
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	cfg, ok, err := messaging.LoadConfig(r.Context(), db, h.key, channel)
	if err != nil {
		return err
	}
	if !ok {
		return apierror.New(apierror.CodeChannelDisabled, "Canale disabilitato o non configurato")
	}
	ch := h.channels.Channel(channel)
	if ch == nil {
		return configkit.WriteJSON(w, http.StatusOK, messaging.TestResult{Error: "testConnection non implementato per questo canale"})
	}
	return configkit.WriteJSON(w, http.StatusOK, ch.Test(r.Context(), cfg))
}

// telegramCredentials carica le credenziali Telegram per webhook-info e
// auto-configure: errori CREDENTIALS_MISSING e BOT_TOKEN_MISSING della 1.x.
func (h *handlers) telegramCredentials(r *http.Request, missingMsg, noTokenMsg string) (tenantdb.MessagingSetting, *orderedCreds, error) {
	q, err := configkit.Queries(r)
	if err != nil {
		return tenantdb.MessagingSetting{}, nil, err
	}
	row, err := q.MessagingSettingsByChannel(r.Context(), messaging.Telegram)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (row.CredentialsEncrypted == nil || *row.CredentialsEncrypted == "")) {
		return tenantdb.MessagingSetting{}, nil, apierror.New(apierror.CodeCredentialsMissing, missingMsg)
	}
	if err != nil {
		return tenantdb.MessagingSetting{}, nil, err
	}
	creds := &orderedCreds{}
	for _, m := range messaging.DecryptCredentials(h.key, row.CredentialsEncrypted).Obj {
		creds.set(m.Key, m.Val)
	}
	if tok, _ := creds.value().Get("botToken"); !truthyString(tok) {
		return tenantdb.MessagingSetting{}, nil, apierror.New(apierror.CodeBotTokenMissing, noTokenMsg)
	}
	return row, creds, nil
}

func truthyString(v audit.Value) bool {
	switch v.Kind {
	case audit.Null:
		return false
	case audit.String:
		return v.Str != ""
	case audit.Bool:
		return v.Bool
	case audit.Number:
		return v.Num != 0 && v.Num == v.Num
	}
	return true
}

func credString(c *orderedCreds, k string) string {
	v, _ := c.value().Get(k)
	if v.Kind == audit.String {
		return v.Str
	}
	if truthyString(v) {
		return configkit.ToString(json.RawMessage(audit.Stringify(v)))
	}
	return ""
}

func (h *handlers) webhookInfo(w http.ResponseWriter, r *http.Request) error {
	channel := r.PathValue("channel")
	if channel != messaging.Telegram {
		return apierror.New(apierror.CodeWebhookInfoUnsupported, "Verifica webhook non supportata per il canale \""+channel+"\"")
	}
	_, creds, err := h.telegramCredentials(r, "Salva prima il botToken Telegram", "botToken non presente")
	if err != nil {
		return err
	}
	expected := messaging.WebhookURL(h.origin(r))
	info, err := messaging.WebhookInfo(r.Context(), h.telegram, credString(creds, "botToken"))
	if err != nil {
		// Token revocato o Telegram irraggiungibile: non è un 500 nostro.
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
	}
	url := ""
	if u, ok := info.Get("url"); ok && truthyString(u) {
		url = configkit.ToString(json.RawMessage(audit.Stringify(u)))
	}
	orNull := func(k, def string) json.RawMessage {
		if v, ok := info.Get(k); ok && v.Kind != audit.Null {
			return json.RawMessage(audit.Stringify(v))
		}
		return json.RawMessage(def)
	}
	secret, _ := creds.value().Get("webhookSecret")
	return configkit.WriteJSON(w, http.StatusOK, struct {
		OK                 bool            `json:"ok"`
		URL                string          `json:"url"`
		ExpectedURL        string          `json:"expectedUrl"`
		Matches            bool            `json:"matches"`
		HasWebhook         bool            `json:"hasWebhook"`
		HasSecret          bool            `json:"hasSecret"`
		PendingUpdateCount json.RawMessage `json:"pendingUpdateCount"`
		LastErrorMessage   json.RawMessage `json:"lastErrorMessage"`
		LastErrorDate      json.RawMessage `json:"lastErrorDate"`
	}{
		OK: true, URL: url, ExpectedURL: expected, Matches: expected != "" && url == expected,
		HasWebhook: url != "", HasSecret: truthyString(secret),
		PendingUpdateCount: orNull("pending_update_count", "0"),
		LastErrorMessage:   orNull("last_error_message", "null"),
		LastErrorDate:      orNull("last_error_date", "null"),
	})
}

func (h *handlers) autoConfigure(w http.ResponseWriter, r *http.Request) error {
	channel := r.PathValue("channel")
	if channel != messaging.Telegram {
		return apierror.New(apierror.CodeAutoConfigureUnsupported, "Auto-configure non supportato per il canale \""+channel+"\"")
	}
	body, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	row, creds, err := h.telegramCredentials(r, "Salva prima il botToken nelle credenziali Telegram", "botToken non presente nelle credenziali salvate")
	if err != nil {
		return err
	}
	// Senza webhookSecret se ne genera uno (32 byte esadecimali): "incolla
	// il token e premi auto-configure".
	var newCreds *string
	if s, _ := creds.value().Get("webhookSecret"); !truthyString(s) {
		buf := make([]byte, 32)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		creds.set("webhookSecret", audit.StringValue(hex.EncodeToString(buf)))
		enc, err := h.key.Encrypt(audit.Stringify(creds.value()))
		if err != nil {
			return err
		}
		newCreds = &enc
	}
	trimmedString := func(k string) string {
		if s, ok := configkit.StringOf(body[k]); ok {
			return configkit.JSTrim(s)
		}
		return ""
	}
	base := trimmedString("frontendUrl")
	if base == "" {
		base = h.origin(r)
	}
	result, cfgErr := messaging.AutoConfigure(r.Context(), h.telegram, messaging.AutoConfigureInput{
		BotToken: credString(creds, "botToken"), WebhookSecret: credString(creds, "webhookSecret"),
		PublicBase: base, BotName: trimmedString("botName"),
	})
	// Il segreto generato resta salvato anche se la configurazione fallisce:
	// ripetendo l'operazione non va rigenerato.
	enable := cfgErr == nil
	if newCreds != nil || (enable && !row.IsEnabled) {
		if err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
			cur, err := q.MessagingSettingsForUpdate(r.Context(), messaging.Telegram)
			if err != nil {
				return err
			}
			p := tenantdb.MessagingSettingsSaveParams{
				IsEnabled: cur.IsEnabled || enable, Settings: cur.Settings,
				CredentialsEncrypted: cur.CredentialsEncrypted, Now: h.clock(), ID: cur.ID,
			}
			if newCreds != nil {
				p.CredentialsEncrypted = newCreds
			}
			_, err = q.MessagingSettingsSave(r.Context(), p)
			return err
		}); err != nil {
			return err
		}
	}
	if cfgErr != nil {
		return apierror.New(apierror.CodeAutoConfigureFailed, cfgErr.Error(), apierror.WithExtra("secretGenerated", newCreds != nil))
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		OK              bool   `json:"ok"`
		Channel         string `json:"channel"`
		SecretGenerated bool   `json:"secretGenerated"`
		IsEnabled       bool   `json:"isEnabled"`
		messaging.AutoConfigureResult
	}{true, channel, newCreds != nil, true, result})
}

// ---------------------------------------------------------------------------
// Webhook
// ---------------------------------------------------------------------------

// maxWebhookBody è il limit '2mb' di express.json.
const maxWebhookBody = 2 << 20

// sendText risponde come res.status(code).send(testo) di Express.
func sendText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(text)))
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
}

// readWebhookBody legge il corpo come express.json con il verify della
// 1.x: raw è il corpo grezzo solo se è JSON (req.rawBody), body il valore
// letto ({} se il corpo non è JSON).
func readWebhookBody(w http.ResponseWriter, r *http.Request) (raw []byte, body audit.Value, err error) {
	body = audit.ObjectValue()
	if r.Body == nil {
		return nil, body, nil
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		return nil, body, err
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" || len(bytes.TrimSpace(data)) == 0 {
		return nil, body, nil
	}
	v, perr := audit.ParseJSON(data)
	trimmed := bytes.TrimSpace(data)
	if perr != nil || (trimmed[0] != '{' && trimmed[0] != '[') {
		// express.json (strict) accetta solo oggetti e array.
		return nil, body, apierror.HTTP(http.StatusBadRequest, "Corpo della richiesta non valido: JSON malformato")
	}
	return data, v, nil
}

func (h *handlers) whatsappVerify(w http.ResponseWriter, r *http.Request) {
	db, ok := reqctx.TenantDB(r.Context())
	if !ok {
		apierror.Write(w, errors.New("messagingapi: nessun database dell'istituto nel contesto"))
		return
	}
	cfg, ok, err := messaging.LoadConfig(r.Context(), db, h.key, messaging.WhatsAppCloud)
	if err != nil {
		apierror.Write(w, err)
		return
	}
	if !ok {
		sendText(w, http.StatusNotFound, "disabled")
		return
	}
	q := r.URL.Query()
	single := func(k string) (string, bool) {
		v := q[k]
		if len(v) != 1 {
			return "", false
		}
		return v[0], true
	}
	mode, _ := single("hub.mode")
	token, tokenIsString := single("hub.verify_token")
	if !messaging.VerifyWhatsAppChallenge(mode, token, tokenIsString, cfg) {
		sendText(w, http.StatusForbidden, "forbidden")
		return
	}
	switch challenge := q["hub.challenge"]; len(challenge) {
	case 0:
		w.WriteHeader(http.StatusOK) // res.send(undefined): corpo vuoto
	case 1:
		sendText(w, http.StatusOK, challenge[0])
	default:
		_ = configkit.WriteJSON(w, http.StatusOK, challenge) // più valori: array JSON
	}
}

// webhook è POST /api/messaging/<canale>/webhook: canale abilitato (404),
// firma con le credenziali dell'istituto (401), poi 200 subito ed
// elaborazione del messaggio con la risposta mandata dal canale.
func (h *handlers) webhook(channel string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, body, err := readWebhookBody(w, r)
		if err != nil {
			apierror.Write(w, err)
			return
		}
		db, err := conn(r)
		if err != nil {
			apierror.Write(w, err)
			return
		}
		cfg, ok, err := messaging.LoadConfig(r.Context(), db, h.key, channel)
		if err != nil {
			h.log.ErrorContext(r.Context(), "messaging: configurazione del canale", "canale", channel, "err", err)
			apierror.Write(w, err)
			return
		}
		if !ok {
			sendText(w, http.StatusNotFound, "disabled")
			return
		}
		if !messaging.VerifyWebhook(channel, r.Header, raw, cfg) {
			sendText(w, http.StatusUnauthorized, "bad signature")
			return
		}
		// 200 subito (Telegram aspetta al massimo 60 s, Meta 10 s), poi il
		// lavoro con la connessione dell'istituto ancora in prestito.
		sendText(w, http.StatusOK, "ok")
		_ = http.NewResponseController(w).Flush()

		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), h.timeout)
		defer cancel()
		in, ok := messaging.ParseIncoming(channel, body)
		if !ok {
			return
		}
		reply := h.bot.Handle(ctx, db, messaging.Request{
			Tenant: tenantKey(r), Loc: configkit.Location(r, h.loc), Incoming: in,
		})
		if reply == "" {
			return
		}
		ch := h.channels.Channel(channel)
		if ch == nil {
			return
		}
		if err := ch.Send(ctx, cfg, in.ExternalID, reply); err != nil {
			h.log.ErrorContext(ctx, "messaging: invio della risposta", "canale", channel, "err", err)
		}
	})
}

// ---------------------------------------------------------------------------
// Collegamenti dell'utente
// ---------------------------------------------------------------------------

type bindingDTO struct {
	ID               int32   `json:"id"`
	Channel          string  `json:"channel"`
	ExternalIDMasked string  `json:"externalIdMasked"`
	BoundAt          string  `json:"boundAt"`
	LastSeenAt       *string `json:"lastSeenAt"`
}

func isoMillis(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (h *handlers) listBindings(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.MessagingBindingsByUser(r.Context(), int32(configkit.Identity(r).ID))
	if err != nil {
		return err
	}
	out := make([]bindingDTO, 0, len(rows))
	for _, b := range rows {
		d := bindingDTO{ID: b.ID, Channel: b.Channel, ExternalIDMasked: messaging.MaskExternalID(b.ExternalId), BoundAt: isoMillis(b.BoundAt)}
		if b.LastSeenAt != nil {
			s := isoMillis(*b.LastSeenAt)
			d.LastSeenAt = &s
		}
		out = append(out, d)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"bindings": out})
}

func (h *handlers) initBinding(w http.ResponseWriter, r *http.Request) error {
	otp, err := messaging.GenerateOTP()
	if err != nil {
		return err
	}
	challenge, err := messaging.NewChallenge(otp, h.clock(), h.cost)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	if err := q.MessagingSetBindingChallenge(r.Context(), tenantdb.MessagingSetBindingChallengeParams{
		Challenge: challenge, Now: h.clock(), ID: int32(configkit.Identity(r).ID),
	}); err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"otp": otp, "expiresInMinutes": messaging.OTPTTLMinutes})
}

func (h *handlers) confirmBinding(http.ResponseWriter, *http.Request) error {
	return apierror.New(apierror.CodeNotImplemented,
		"Conferma binding via web non supportata: invia il codice OTP nel canale del bot scrivendo \"bind <OTP>\".",
		apierror.WithStatus(http.StatusNotImplemented))
}

func (h *handlers) deleteBinding(w http.ResponseWriter, r *http.Request) error {
	id := configkit.PathInt32(r, "id")
	notFound := apierror.New(apierror.CodeNotFound, "Binding non trovato", apierror.WithStatus(http.StatusNotFound))
	if id == 0 {
		return notFound
	}
	var binding tenantdb.BotBinding
	err := configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		var err error
		binding, err = q.MessagingBindingByIDForUser(r.Context(), tenantdb.MessagingBindingByIDForUserParams{
			ID: id, UserId: int32(configkit.Identity(r).ID),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return notFound
		}
		if err != nil {
			return err
		}
		// La sessione della chat ripartirà vuota a un nuovo collegamento.
		if err := q.MessagingSessionSoftDelete(r.Context(), tenantdb.MessagingSessionSoftDeleteParams{
			Now: h.clock(), Channel: binding.Channel, ExternalID: binding.ExternalId,
		}); err != nil {
			return err
		}
		return q.MessagingBindingDelete(r.Context(), binding.ID)
	})
	if err != nil {
		return err
	}
	h.bot.ResetRateLimit(tenantKey(r), binding.Channel, binding.ExternalId)
	return configkit.WriteJSON(w, http.StatusOK, map[string]string{"message": "Binding revocato"})
}
