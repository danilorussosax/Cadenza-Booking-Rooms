package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
)

// Configurazione automatica del bot Telegram (services/messaging/
// telegramSetup.js della 1.x): getMe, setWebhook, comandi, descrizioni,
// nome e verifica finale con getWebhookInfo. Ogni istituto ha il suo bot:
// il webhook registrato punta all'host dell'istituto e porta il suo
// secret_token, così ogni update arriva al database giusto e si autentica
// con le credenziali di quell'istituto.

// TelegramAPI chiama un metodo delle Bot API di Telegram e restituisce
// result. Gli errori hanno il testo della 1.x ("telegramSetup <metodo>: …"),
// mostrato all'admin.
type TelegramAPI interface {
	Call(ctx context.Context, token, method string, payload any) (json.RawMessage, error)
}

// BotCommand è un comando del menu di Telegram.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// BotCommands sono BOT_COMMANDS della 1.x.
var BotCommands = []BotCommand{
	{"help", "Guida ai comandi del bot"},
	{"aule", "Elenco aule prenotabili (nome + codice)"},
	{"agenda", "Chi prenota cosa nel giorno (default: oggi)"},
	{"libere", "Cerca aule libere (filtri: @sede, data, ora)"},
	{"book", "Prenota un’aula (wizard guidato)"},
	{"list", "Le tue prossime prenotazioni"},
	{"cancel", "Annulla una prenotazione"},
	{"check", "Slot liberi di una specifica aula in un giorno"},
}

// Descrizioni del bot della 1.x.
const (
	BotDescription = "Cadenza — prenota le aule del Conservatorio dal tuo Telegram. " +
		"Comandi disponibili: /help · /book · /list · /cancel · /check · /libere. " +
		"Per attivare il bot, fai login su Cadenza, vai sul tuo profilo e " +
		"genera il codice di binding."
	BotShortDescription = "Prenota le aule del Conservatorio direttamente da Telegram."
)

// WebhookPath è il percorso del webhook Telegram.
const WebhookPath = "/api/messaging/telegram/webhook"

// WebhookURL è buildWebhookUrl della 1.x: base senza barre finali più il
// percorso del webhook.
func WebhookURL(base string) string {
	return strings.TrimRight(base, "/") + WebhookPath
}

var localHostRE = regexp.MustCompile(`^localhost$|^127\.|^::1$|\.local$`)

// checkWebhookBase è assertWebhookUrlValid della 1.x: Telegram accetta solo
// webhook HTTPS su host pubblici.
func checkWebhookBase(raw string) error {
	if raw == "" {
		return errors.New("FRONTEND_URL non impostato: impossibile costruire l’URL del webhook")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("FRONTEND_URL non è un URL valido: %s", raw)
	}
	if strings.ToLower(u.Scheme) != "https" {
		return fmt.Errorf("Telegram accetta solo webhook HTTPS — rilevato protocollo \"%s:\". "+
			"Configura FRONTEND_URL con uno schema https:// (anche dietro reverse proxy).", strings.ToLower(u.Scheme))
	}
	// hostname del WHATWG URL: minuscolo, IPv6 fra parentesi quadre.
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if localHostRE.MatchString(host) || host == "0.0.0.0" {
		return fmt.Errorf("Telegram rifiuta webhook su host locale (rilevato \"%s\"). "+
			"Per testare in dev usa un tunnel pubblico (ngrok / cloudflared) e impostalo come FRONTEND_URL.", host)
	}
	return nil
}

// Step è l'esito di un passo della configurazione.
type Step struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Count *int   `json:"count,omitempty"`
	Name  string `json:"name,omitempty"`
}

// Steps sono i passi nell'ordine della 1.x.
type Steps struct {
	GetMe                 *Step            `json:"getMe,omitempty"`
	SetWebhook            *Step            `json:"setWebhook,omitempty"`
	SetMyCommands         *Step            `json:"setMyCommands,omitempty"`
	SetMyDescription      *Step            `json:"setMyDescription,omitempty"`
	SetMyShortDescription *Step            `json:"setMyShortDescription,omitempty"`
	SetMyName             *Step            `json:"setMyName,omitempty"`
	GetWebhookInfo        *WebhookInfoStep `json:"getWebhookInfo,omitempty"`
}

// WebhookInfoStep è la verifica finale.
type WebhookInfoStep struct {
	OK                 bool            `json:"ok"`
	URL                json.RawMessage `json:"url,omitempty"`
	PendingUpdateCount json.RawMessage `json:"pendingUpdateCount"`
	LastErrorMessage   json.RawMessage `json:"lastErrorMessage"`
	LastErrorDate      json.RawMessage `json:"lastErrorDate"`
	ExpectedURL        string          `json:"expectedUrl"`
}

// AutoConfigureResult è il risultato di autoConfigure.
type AutoConfigureResult struct {
	WebhookURL string                     `json:"webhookUrl"`
	Steps      Steps                      `json:"steps"`
	Bot        map[string]json.RawMessage `json:"bot"`
	Warnings   []string                   `json:"warnings"`
}

// AutoConfigureInput sono i parametri di autoConfigure.
type AutoConfigureInput struct {
	BotToken, WebhookSecret string
	// PublicBase è l'origine pubblica dell'istituto (FRONTEND_URL nella 1.x).
	PublicBase string
	BotName    string // "" = non cambiare il nome
}

// raw restituisce v[k] come JSON; ok=false se assente.
func raw(v audit.Value, k string) (json.RawMessage, bool) {
	f, ok := v.Get(k)
	if !ok {
		return nil, false
	}
	return json.RawMessage(audit.Stringify(f)), true
}

// rawOr è v[k] ?? def.
func rawOr(v audit.Value, k, def string) json.RawMessage {
	if f, ok := v.Get(k); ok && f.Kind != audit.Null {
		return json.RawMessage(audit.Stringify(f))
	}
	return json.RawMessage(def)
}

func parseResult(r json.RawMessage) audit.Value {
	if len(r) == 0 {
		return audit.Value{}
	}
	v, err := audit.ParseJSON(r)
	if err != nil {
		return audit.Value{}
	}
	return v
}

// AutoConfigure è autoConfigure della 1.x. Un errore dei passi obbligatori
// (getMe, setWebhook, setMyCommands, getWebhookInfo) interrompe la
// procedura; descrizioni e nome sono facoltativi e finiscono in Warnings.
func AutoConfigure(ctx context.Context, api TelegramAPI, in AutoConfigureInput) (AutoConfigureResult, error) {
	if in.BotToken == "" {
		return AutoConfigureResult{}, errors.New("botToken mancante")
	}
	if utf16Len(in.WebhookSecret) < 8 {
		return AutoConfigureResult{}, errors.New("webhookSecret mancante o troppo corto (min 8 caratteri)")
	}
	if err := checkWebhookBase(in.PublicBase); err != nil {
		return AutoConfigureResult{}, err
	}
	webhookURL := WebhookURL(in.PublicBase)
	res := AutoConfigureResult{WebhookURL: webhookURL, Warnings: []string{}}

	meRaw, err := api.Call(ctx, in.BotToken, "getMe", nil)
	if err != nil {
		return AutoConfigureResult{}, err
	}
	me := parseResult(meRaw)
	res.Bot = map[string]json.RawMessage{"canJoinGroups": rawOr(me, "can_join_groups", "null")}
	for key, field := range map[string]string{"id": "id", "username": "username", "firstName": "first_name"} {
		if r, ok := raw(me, field); ok {
			res.Bot[key] = r
		}
	}
	res.Steps.GetMe = &Step{OK: true}

	if _, err := api.Call(ctx, in.BotToken, "setWebhook", map[string]any{
		"url":                  webhookURL,
		"secret_token":         in.WebhookSecret,
		"allowed_updates":      []string{"message", "edited_message", "channel_post"},
		"drop_pending_updates": true,
	}); err != nil {
		return AutoConfigureResult{}, err
	}
	res.Steps.SetWebhook = &Step{OK: true}

	if _, err := api.Call(ctx, in.BotToken, "setMyCommands", map[string]any{"commands": BotCommands}); err != nil {
		return AutoConfigureResult{}, err
	}
	n := len(BotCommands)
	res.Steps.SetMyCommands = &Step{OK: true, Count: &n}

	optional := func(method string, payload any) *Step {
		if _, err := api.Call(ctx, in.BotToken, method, payload); err != nil {
			res.Warnings = append(res.Warnings, method+": "+err.Error())
			return &Step{Error: err.Error()}
		}
		return &Step{OK: true}
	}
	res.Steps.SetMyDescription = optional("setMyDescription", map[string]any{"description": BotDescription})
	res.Steps.SetMyShortDescription = optional("setMyShortDescription", map[string]any{"short_description": BotShortDescription})
	if name := jsTrim(in.BotName); name != "" {
		name = sliceUTF16(name, 64)
		st := optional("setMyName", map[string]any{"name": name})
		if st.OK {
			st.Name = name
		}
		res.Steps.SetMyName = st
	}

	infoRaw, err := api.Call(ctx, in.BotToken, "getWebhookInfo", nil)
	if err != nil {
		return AutoConfigureResult{}, err
	}
	info := parseResult(infoRaw)
	urlVal := get(info, "url")
	matches := urlVal.Kind == audit.String && urlVal.Str == webhookURL
	step := &WebhookInfoStep{
		OK:                 matches,
		PendingUpdateCount: rawOr(info, "pending_update_count", "0"),
		LastErrorMessage:   rawOr(info, "last_error_message", "null"),
		LastErrorDate:      rawOr(info, "last_error_date", "null"),
		ExpectedURL:        webhookURL,
	}
	if r, ok := raw(info, "url"); ok {
		step.URL = r
	}
	res.Steps.GetWebhookInfo = step
	if !matches {
		got := "(vuoto)"
		if truthy(urlVal) {
			got = jsString(urlVal)
		}
		res.Warnings = append(res.Warnings, "Webhook registrato su \""+got+"\" diverso dall’atteso \""+webhookURL+"\". "+
			"Probabile race condition: riprova.")
	}
	if m := get(info, "last_error_message"); truthy(m) {
		res.Warnings = append(res.Warnings, "Telegram segnala un ultimo errore: "+jsString(m))
	}
	return res, nil
}

// WebhookInfo è getWebhookInfo per GET /:channel/webhook-info.
func WebhookInfo(ctx context.Context, api TelegramAPI, token string) (audit.Value, error) {
	r, err := api.Call(ctx, token, "getWebhookInfo", nil)
	if err != nil {
		return audit.Value{}, err
	}
	return parseResult(r), nil
}
