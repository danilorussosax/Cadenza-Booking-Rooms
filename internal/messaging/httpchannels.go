package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
)

// Implementazioni HTTP dei canali: le stesse chiamate della 1.x verso le Bot
// API di Telegram, la Graph API di Meta (WhatsApp Cloud) e il daemon REST di
// signal-cli. Gli indirizzi base sono configurabili: i test li puntano a un
// server finto, mai ai servizi veri.

// HTTPConfig configura HTTPChannels.
type HTTPConfig struct {
	// Client; nil → un client con timeout di 15 s.
	Client *http.Client
	// TelegramBaseURL; "" → https://api.telegram.org.
	TelegramBaseURL string
	// MetaGraphBaseURL; "" → https://graph.facebook.com/v21.0.
	MetaGraphBaseURL string
}

// Indirizzi predefiniti della 1.x.
const (
	DefaultTelegramBaseURL  = "https://api.telegram.org"
	DefaultMetaGraphBaseURL = "https://graph.facebook.com/v21.0"
)

// telegramSetupTimeout è TIMEOUT_MS di telegramSetup.js.
const telegramSetupTimeout = 10 * time.Second

// HTTPChannels invia i messaggi con le API vere. Implementa Channels e
// TelegramAPI.
type HTTPChannels struct {
	client   *http.Client
	telegram string
	meta     string
}

// NewHTTPChannels crea i canali HTTP.
func NewHTTPChannels(cfg HTTPConfig) *HTTPChannels {
	h := &HTTPChannels{client: cfg.Client, telegram: cfg.TelegramBaseURL, meta: cfg.MetaGraphBaseURL}
	if h.client == nil {
		h.client = &http.Client{Timeout: 15 * time.Second}
	}
	if h.telegram == "" {
		h.telegram = DefaultTelegramBaseURL
	}
	if h.meta == "" {
		h.meta = DefaultMetaGraphBaseURL
	}
	h.telegram = strings.TrimRight(h.telegram, "/")
	h.meta = strings.TrimRight(h.meta, "/")
	return h
}

// Channel implementa Channels.
func (h *HTTPChannels) Channel(name string) Channel {
	switch name {
	case Telegram:
		return telegramChannel{h}
	case WhatsAppCloud:
		return whatsappChannel{h}
	case SignalCLI:
		return signalChannel{h}
	case EmailIMAP:
		return emailChannel{}
	}
	return nil
}

// do esegue una richiesta e restituisce stato e corpo.
func (h *HTTPChannels) do(ctx context.Context, method, u string, header http.Header, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	for k, v := range header {
		req.Header[k] = v
	}
	res, err := h.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, data, err
}

func jsonHeader() http.Header { return http.Header{"Content-Type": {"application/json"}} }

// clip200 è errText.slice(0, 200).
func clip200(b []byte) string { return sliceUTF16(string(b), 200) }

// ---------------------------------------------------------------------------
// Telegram
// ---------------------------------------------------------------------------

type telegramChannel struct{ h *HTTPChannels }

func (c telegramChannel) Send(ctx context.Context, cfg Config, externalID, text string) error {
	token := cfg.Credentials["botToken"]
	if token == "" {
		return errors.New("telegram: botToken mancante")
	}
	body := struct {
		ChatID                string `json:"chat_id"`
		Text                  string `json:"text"`
		ParseMode             string `json:"parse_mode"`
		DisableWebPagePreview bool   `json:"disable_web_page_preview"`
	}{externalID, text, "Markdown", true}
	status, data, err := c.h.do(ctx, http.MethodPost, c.h.telegram+"/bot"+token+"/sendMessage", jsonHeader(), body)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("telegram send failed (%d): %s", status, clip200(data))
	}
	return nil
}

func (c telegramChannel) Test(ctx context.Context, cfg Config) TestResult {
	token := cfg.Credentials["botToken"]
	if token == "" {
		return TestResult{Error: "botToken mancante"}
	}
	status, data, err := c.h.do(ctx, http.MethodGet, c.h.telegram+"/bot"+token+"/getMe", nil, nil)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	if status < 200 || status > 299 {
		return TestResult{Error: fmt.Sprintf("getMe %d", status)}
	}
	v, err := audit.ParseJSON(data)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	if !truthy(get(v, "ok")) {
		if d := get(v, "description"); truthy(d) {
			return TestResult{Error: jsString(d)}
		}
		return TestResult{Error: "getMe failed"}
	}
	res := get(v, "result")
	return TestResult{OK: true, Info: pick(res, "username", "username", "name", "first_name")}
}

// pick costruisce { chiave: v[campo] } saltando i campi assenti (undefined
// in JavaScript); le coppie sono chiave, campo.
func pick(v audit.Value, pairs ...string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for i := 0; i+1 < len(pairs); i += 2 {
		if f, ok := v.Get(pairs[i+1]); ok {
			out[pairs[i]] = json.RawMessage(audit.Stringify(f))
		}
	}
	return out
}

// Call implementa TelegramAPI come callTelegram di telegramSetup.js: POST
// JSON, timeout di 10 s, errori con il prefisso "telegramSetup <metodo>:".
func (h *HTTPChannels) Call(ctx context.Context, token, method string, payload any) (json.RawMessage, error) {
	if token == "" {
		return nil, errors.New("telegramSetup: token mancante")
	}
	ctx, cancel := context.WithTimeout(ctx, telegramSetupTimeout)
	defer cancel()
	status, data, err := h.do(ctx, http.MethodPost, h.telegram+"/bot"+token+"/"+method, jsonHeader(), payload)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("telegramSetup %s: timeout dopo %dms", method, telegramSetupTimeout.Milliseconds())
		}
		return nil, fmt.Errorf("telegramSetup %s: %w", method, err)
	}
	v, perr := audit.ParseJSON(data)
	if perr != nil {
		return nil, fmt.Errorf("telegramSetup %s: risposta non JSON (HTTP %d)", method, status)
	}
	if status < 200 || status > 299 || !truthy(get(v, "ok")) {
		desc := fmt.Sprintf("HTTP %d", status)
		if d := get(v, "description"); truthy(d) {
			desc = jsString(d)
		}
		return nil, fmt.Errorf("telegramSetup %s: %s", method, desc)
	}
	r, ok := v.Get("result")
	if !ok {
		return nil, nil
	}
	return json.RawMessage(audit.Stringify(r)), nil
}

// ---------------------------------------------------------------------------
// WhatsApp Cloud
// ---------------------------------------------------------------------------

type whatsappChannel struct{ h *HTTPChannels }

func (c whatsappChannel) Send(ctx context.Context, cfg Config, externalID, text string) error {
	token, phoneID := cfg.Credentials["accessToken"], cfg.value("phoneNumberId")
	if token == "" || phoneID == "" {
		return errors.New("whatsapp_cloud: accessToken o phoneNumberId mancanti")
	}
	type textBody struct {
		Body       string `json:"body"`
		PreviewURL bool   `json:"preview_url"`
	}
	body := struct {
		MessagingProduct string   `json:"messaging_product"`
		RecipientType    string   `json:"recipient_type"`
		To               string   `json:"to"`
		Type             string   `json:"type"`
		Text             textBody `json:"text"`
	}{"whatsapp", "individual", externalID, "text", textBody{text, false}}
	header := jsonHeader()
	header.Set("Authorization", "Bearer "+token)
	status, data, err := c.h.do(ctx, http.MethodPost, c.h.meta+"/"+phoneID+"/messages", header, body)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("whatsapp_cloud send failed (%d): %s", status, clip200(data))
	}
	return nil
}

func (c whatsappChannel) Test(ctx context.Context, cfg Config) TestResult {
	token, phoneID := cfg.Credentials["accessToken"], cfg.value("phoneNumberId")
	if token == "" || phoneID == "" {
		return TestResult{Error: "credenziali incomplete"}
	}
	status, data, err := c.h.do(ctx, http.MethodGet, c.h.meta+"/"+phoneID+"?fields=display_phone_number,verified_name",
		http.Header{"Authorization": {"Bearer " + token}}, nil)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	if status < 200 || status > 299 {
		return TestResult{Error: fmt.Sprintf("meta %d", status)}
	}
	v, err := audit.ParseJSON(data)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	return TestResult{OK: true, Info: pick(v, "number", "display_phone_number", "name", "verified_name")}
}

// ---------------------------------------------------------------------------
// Signal (signal-cli REST)
// ---------------------------------------------------------------------------

type signalChannel struct{ h *HTTPChannels }

// signalURL è assertHttpUrl della 1.x: solo http e https (il daemon sta di
// solito in rete interna, quindi gli IP privati sono ammessi).
func signalURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return "", errors.New("signal_cli: daemonUrl non è un URL valido")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("signal_cli: daemonUrl deve usare http o https")
	}
	return strings.TrimSuffix(raw, "/"), nil
}

func (c signalChannel) Send(ctx context.Context, cfg Config, externalID, text string) error {
	phone, daemon := cfg.value("phoneNumber"), cfg.value("daemonUrl")
	if phone == "" || daemon == "" {
		return errors.New("signal_cli: phoneNumber o daemonUrl mancanti")
	}
	base, err := signalURL(daemon)
	if err != nil {
		return err
	}
	body := struct {
		Number     string   `json:"number"`
		Recipients []string `json:"recipients"`
		Message    string   `json:"message"`
	}{phone, []string{externalID}, text}
	status, data, err := c.h.do(ctx, http.MethodPost, base+"/v2/send", jsonHeader(), body)
	if err != nil {
		return err
	}
	if status < 200 || status > 299 {
		return fmt.Errorf("signal_cli send failed (%d): %s", status, clip200(data))
	}
	return nil
}

func (c signalChannel) Test(ctx context.Context, cfg Config) TestResult {
	daemon := cfg.value("daemonUrl")
	if daemon == "" {
		return TestResult{Error: "daemonUrl mancante"}
	}
	base, err := signalURL(daemon)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	status, data, err := c.h.do(ctx, http.MethodGet, base+"/v1/about", nil, nil)
	if err != nil {
		return TestResult{Error: err.Error()}
	}
	if status < 200 || status > 299 {
		return TestResult{Error: fmt.Sprintf("daemon %d", status)}
	}
	v, err := audit.ParseJSON(data)
	if err != nil {
		v = audit.ObjectValue()
	}
	return TestResult{OK: true, Info: pick(v, "version", "version")}
}

// ---------------------------------------------------------------------------
// Email (IMAP): stub della 1.x
// ---------------------------------------------------------------------------

type emailChannel struct{}

// errEmailUnavailable: la 2.0 non risponde ancora via mail (nella 1.x il
// canale è uno stub senza poller IMAP, quindi non riceve mai messaggi).
var errEmailUnavailable = errors.New("email_imap: invio non disponibile")

func (emailChannel) Send(context.Context, Config, string, string) error { return errEmailUnavailable }

func (emailChannel) Test(context.Context, Config) TestResult {
	return TestResult{Error: "IMAP poll non ancora implementato (stub)"}
}
