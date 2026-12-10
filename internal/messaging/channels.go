package messaging

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
)

// Canali della 1.x (services/messaging/adapters/*). La parte pura (firma
// dei webhook, lettura degli update) sta qui; l'invio dei messaggi e le
// prove di connessione passano dall'interfaccia Channel, perché parlano con
// i server di Telegram, Meta e signal-cli.

// Nomi dei canali.
const (
	Telegram      = "telegram"
	WhatsAppCloud = "whatsapp_cloud"
	SignalCLI     = "signal_cli"
	EmailIMAP     = "email_imap"
)

// SupportedChannels sono i canali configurabili, nell'ordine della 1.x.
var SupportedChannels = []string{Telegram, WhatsAppCloud, SignalCLI, EmailIMAP}

// WebhookChannels sono i canali che ricevono webhook.
var WebhookChannels = []string{Telegram, WhatsAppCloud, SignalCLI}

// IsSupported dice se channel è un canale configurabile.
func IsSupported(channel string) bool {
	for _, c := range SupportedChannels {
		if c == channel {
			return true
		}
	}
	return false
}

// Config è la configurazione di un canale abilitato (loadChannelConfig
// della 1.x): impostazioni in chiaro e credenziali decifrate.
type Config struct {
	Channel string
	// Settings è la colonna settings (oggetto JSON, null = vuoto).
	Settings audit.Value
	// Credentials sono le credenziali decifrate; vuote se il blob non si
	// decifra.
	Credentials map[string]string
}

// value è config.credentials?.[k] || config.settings?.[k] della 1.x, per i
// campi che possono stare in entrambi (phoneNumber, daemonUrl, …).
func (c Config) value(k string) string {
	if v := c.Credentials[k]; v != "" {
		return v
	}
	if v, ok := c.Settings.Get(k); ok && truthy(v) {
		return jsString(v)
	}
	return ""
}

// Incoming è un messaggio ricevuto: canale, chat (chat_id di Telegram,
// numero per WhatsApp e Signal) e testo.
type Incoming struct {
	Channel    string
	ExternalID string
	Text       string
}

// TestResult è l'esito di POST /:channel/test (adapter.testConnection).
type TestResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Info sono i dati del bot o del numero (anche {}), solo se OK; le
	// chiavi assenti in JavaScript (undefined) non ci sono.
	Info any `json:"info,omitempty"`
}

// Channel invia i messaggi e prova la connessione di un canale. Lo
// implementano HTTPChannels (le API vere) e i finti dei test.
type Channel interface {
	// Send manda text a externalID (adapter.send della 1.x).
	Send(ctx context.Context, cfg Config, externalID, text string) error
	// Test prova le credenziali (adapter.testConnection della 1.x).
	Test(ctx context.Context, cfg Config) TestResult
}

// Channels restituisce l'implementazione di un canale; nil se il canale
// non ne ha.
type Channels interface {
	Channel(name string) Channel
}

// sameSecret confronta a tempo costante gli hash SHA-256 dei due valori, come
// la 1.x: la durata non rivela né il contenuto né la lunghezza del segreto.
func sameSecret(got, expected string) bool {
	a := sha256.Sum256([]byte(got))
	b := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// headerValue è req.get(name) di Express: più intestazioni uguali sono unite
// da ", "; ok=false se assente.
func headerValue(h http.Header, name string) (string, bool) {
	v := h.Values(name)
	if len(v) == 0 {
		return "", false
	}
	return strings.Join(v, ", "), true
}

// VerifyWebhook è verifyWebhook degli adapter della 1.x, con le credenziali
// dell'istituto che riceve il webhook:
//
//   - telegram: X-Telegram-Bot-Api-Secret-Token uguale a webhookSecret
//     (il secret_token registrato con setWebhook);
//   - whatsapp_cloud: X-Hub-Signature-256 = "sha256=" + HMAC-SHA256 del
//     corpo grezzo con appSecret;
//   - signal_cli: X-Signal-Webhook-Secret uguale a webhookSecret.
//
// Senza segreto configurato il webhook è sempre rifiutato. rawBody è il
// corpo così come è arrivato; nil se non era JSON (nella 1.x req.rawBody
// esiste solo per i corpi letti da express.json).
func VerifyWebhook(channel string, h http.Header, rawBody []byte, cfg Config) bool {
	switch channel {
	case Telegram, SignalCLI:
		expected := cfg.Credentials["webhookSecret"]
		if expected == "" {
			return false
		}
		header := "X-Telegram-Bot-Api-Secret-Token"
		if channel == SignalCLI {
			header = "X-Signal-Webhook-Secret"
		}
		got, ok := headerValue(h, header)
		return ok && sameSecret(got, expected)
	case WhatsAppCloud:
		appSecret := cfg.Credentials["appSecret"]
		if appSecret == "" {
			return false
		}
		sig, _ := headerValue(h, "X-Hub-Signature-256")
		provided, ok := strings.CutPrefix(sig, "sha256=")
		if !ok || rawBody == nil || provided == "" || !isHex(provided) {
			return false
		}
		mac := hmac.New(sha256.New, []byte(appSecret))
		mac.Write(rawBody)
		return sameSecret(provided, hex.EncodeToString(mac.Sum(nil)))
	case EmailIMAP:
		// Il poller IMAP non passa da un webhook (stub della 1.x).
		return true
	}
	return false
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

// VerifyWhatsAppChallenge è handleVerify della 1.x (GET di verifica di
// Meta): hub.mode=subscribe e hub.verify_token uguale a verifyToken.
func VerifyWhatsAppChallenge(mode, token string, tokenIsString bool, cfg Config) bool {
	expected := cfg.Credentials["verifyToken"]
	return mode == "subscribe" && expected != "" && tokenIsString && sameSecret(token, expected)
}

// ParseIncoming è parseIncoming degli adapter della 1.x: dal corpo JSON del
// webhook il messaggio da elaborare; ok=false se non ce n'è uno.
//
//   - telegram: message, edited_message o channel_post; chat.id come stringa;
//     testo vuoto se non è testo (foto, sticker, …);
//   - whatsapp_cloud: il primo messaggio di tipo "text" di
//     entry[0].changes[0].value.messages;
//   - signal_cli: envelope.source e envelope.dataMessage.message.
//
// Un externalId che non è una stringa (WhatsApp, Signal) dà ok=true con
// ExternalID vuoto: il bot lo scarta come la 1.x.
func ParseIncoming(channel string, body audit.Value) (Incoming, bool) {
	switch channel {
	case Telegram:
		msg := firstTruthy(body, "message", "edited_message", "channel_post")
		if !truthy(msg) {
			return Incoming{}, false
		}
		chat, _ := msg.Get("chat")
		chatID := ""
		if id, ok := chat.Get("id"); ok && id.Kind != audit.Null {
			chatID = jsString(id)
		}
		if chatID == "" {
			return Incoming{}, false
		}
		text := ""
		if t, ok := msg.Get("text"); ok && t.Kind == audit.String {
			text = t.Str
		}
		return Incoming{Channel: Telegram, ExternalID: chatID, Text: text}, true
	case WhatsAppCloud:
		entry := index(get(body, "entry"), 0)
		value := get(index(get(entry, "changes"), 0), "value")
		msg := index(get(value, "messages"), 0)
		if !truthy(msg) {
			return Incoming{}, false
		}
		if t, ok := msg.Get("type"); !ok || t.Kind != audit.String || t.Str != "text" {
			return Incoming{}, false
		}
		in := Incoming{Channel: WhatsAppCloud}
		if from, ok := msg.Get("from"); ok && from.Kind == audit.String {
			in.ExternalID = from.Str
		}
		if b, ok := get(msg, "text").Get("body"); ok && b.Kind == audit.String {
			in.Text = b.Str
		}
		return in, true
	case SignalCLI:
		env := get(body, "envelope")
		if !truthy(env) {
			return Incoming{}, false
		}
		text := get(get(env, "dataMessage"), "message")
		source := get(env, "source")
		if !truthy(text) || !truthy(source) {
			return Incoming{}, false
		}
		in := Incoming{Channel: SignalCLI}
		if source.Kind == audit.String {
			in.ExternalID = source.Str
		}
		if text.Kind == audit.String {
			in.Text = text.Str
		}
		return in, true
	}
	return Incoming{}, false
}

// get è v?.[k] sugli oggetti (undefined → null).
func get(v audit.Value, k string) audit.Value {
	out, _ := v.Get(k)
	return out
}

// index è v?.[i] sugli array.
func index(v audit.Value, i int) audit.Value {
	if v.Kind != audit.Array || i >= len(v.Arr) {
		return audit.Value{}
	}
	return v.Arr[i]
}

// firstTruthy è a || b || c sulle proprietà di v.
func firstTruthy(v audit.Value, keys ...string) audit.Value {
	var last audit.Value
	for _, k := range keys {
		last = get(v, k)
		if truthy(last) {
			return last
		}
	}
	return last
}

// truthy è la conversione a booleano di JavaScript.
func truthy(v audit.Value) bool {
	switch v.Kind {
	case audit.Null:
		return false
	case audit.Bool:
		return v.Bool
	case audit.Number:
		return v.Num != 0 && v.Num == v.Num
	case audit.String:
		return v.Str != ""
	}
	return true
}

// jsString è String(v) di JavaScript.
func jsString(v audit.Value) string {
	switch v.Kind {
	case audit.Null:
		return "null"
	case audit.Bool:
		if v.Bool {
			return "true"
		}
		return "false"
	case audit.Number:
		return jsNumberToString(v.Num)
	case audit.String:
		return v.Str
	case audit.Array:
		parts := make([]string, len(v.Arr))
		for i, e := range v.Arr {
			if e.Kind != audit.Null {
				parts[i] = jsString(e)
			}
		}
		return strings.Join(parts, ",")
	}
	return "[object Object]"
}
