package messagingapi_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/messagingapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/messaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/settingscrypt"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Credenziali dei canali nel seed (uguali per le due versioni).
const (
	tgToken        = "123456789:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	tgSecret       = "segreto-telegram-di-prova"
	waAppSecret    = "segreto-app-meta"
	waVerifyToken  = "verifica-meta"
	waAccessToken  = "token-meta"
	waPhoneID      = "1098765"
	signalSecret   = "segreto-signal"
	publicOrigin   = "https://cadenza.example.it"
	headerConfront = "X-Confronto"
)

var (
	keyOnce sync.Once
	keyVal  settingscrypt.Key
)

// settingsKey è la chiave delle impostazioni del confronto (uguale alla 1.x).
func settingsKey(t testing.TB) settingscrypt.Key {
	t.Helper()
	keyOnce.Do(func() {
		k, err := settingscrypt.DeriveKey([]byte(confronto.SettingsSecret))
		if err != nil {
			panic(err)
		}
		keyVal = k
	})
	return keyVal
}

func encryptJSON(t testing.TB, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	enc, err := settingsKey(t).Encrypt(string(data))
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

// tomorrow è il giorno dopo oggi a Roma, "YYYY-MM-DD".
func tomorrow() string {
	loc, _ := time.LoadLocation("Europe/Rome")
	return time.Now().In(loc).AddDate(0, 0, 1).Format("2006-01-02")
}

// seedBot è il seed del bot: sedi, aule, tipi, regole permissive, due
// prenotazioni per domani e i canali abilitati con le credenziali cifrate.
// providerURL è il server finto dei provider (daemon signal-cli).
func seedBot(t testing.TB, providerURL string) string {
	t.Helper()
	d := tomorrow()
	creds := func(v map[string]string) string { return "'" + encryptJSON(t, v) + "'" }
	return fmt.Sprintf(`
SET TIME ZONE 'UTC';
UPDATE users SET "firstName" = 'Ann_a [Maria]' WHERE id = 3;
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt") VALUES
  (1, 1, 'Sede Centrale', '2026-01-01', '2026-01-01'),
  (2, 1, 'Succursale Verdi', '2026-01-01', '2026-01-01'),
  (3, 1, 'Sede Vuota', '2026-01-01', '2026-01-01');
SELECT setval('buildings_id_seq', 3);
INSERT INTO rooms (id, "buildingId", name, code, floor, capacity, type, "isBookable", "requiresApproval", "createdAt", "updatedAt") VALUES
  (1, 1, 'Aula 12', 'A12', 'Piano Terra', 10, 'studio', true, false, '2026-01-01', '2026-01-01'),
  (2, 1, 'Sala Approvazione', 'APP', 'Piano Terra', 30, 'aula_concerti', true, true, '2026-01-01', '2026-01-01'),
  (3, 2, 'Studio 5', 'S5', 'Primo', 4, 'sala_prove', true, false, '2026-01-01', '2026-01-01'),
  (4, 2, 'Sala [Prove]_*', NULL, 'Primo', NULL, NULL, true, false, '2026-01-01', '2026-01-01'),
  (5, 3, 'Aula Chiusa', 'X1', 'Primo', 2, 'classe', false, false, '2026-01-01', '2026-01-01');
SELECT setval('rooms_id_seq', 5);
INSERT INTO booking_type_catalog (code, label, "sortOrder", "isActive", "isSystem", "createdAt", "updatedAt") VALUES
  ('studio_individuale', 'Studio individuale', 0, true, true, '2026-01-01', '2026-01-01'),
  ('lezione', 'Lezione', 1, true, true, '2026-01-01', '2026-01-01'),
  ('concerto', 'Concerto', 2, true, true, '2026-01-01', '2026-01-01'),
  ('altro', 'Altro', 3, false, false, '2026-01-01', '2026-01-01');
INSERT INTO booking_rules (role, "maxActiveBookings", "maxHoursPerWeek", "maxHoursPerDay", "maxBookingDurationMinutes",
  "minBookingDurationMinutes", "maxAdvanceDays", "minAdvanceHours", "cancellationDeadlineHours", "allowNightHours",
  "allowedStartTime", "allowedEndTime", "createdAt", "updatedAt")
SELECT r::enum_booking_rules_role, 100, 100, 24, 600, 15, 365, 0, 0, true, '00:00', '23:59', '2026-01-01', '2026-01-01'
FROM unnest(ARRAY['admin', 'docente', 'studente']) AS r;
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, purpose, origin, "createdAt", "updatedAt") VALUES
  (1, 3, 1, ('%[1]s 10:00'::timestamp AT TIME ZONE 'Europe/Rome'), ('%[1]s 11:00'::timestamp AT TIME ZONE 'Europe/Rome'), 'lezione', 'confirmed', 'seed', 'manual', '2026-01-01', '2026-01-01'),
  (2, 5, 3, ('%[1]s 09:00'::timestamp AT TIME ZONE 'Europe/Rome'), ('%[1]s 09:30'::timestamp AT TIME ZONE 'Europe/Rome'), 'prova', 'pending_approval', 'seed', 'manual', '2026-01-01', '2026-01-01');
SELECT setval('bookings_id_seq', 2);
INSERT INTO messaging_settings (channel, "isEnabled", settings, "credentialsEncrypted", "createdAt", "updatedAt") VALUES
  ('telegram', true, '{"note":"seed"}', %[2]s, '2026-01-01', '2026-01-01'),
  ('whatsapp_cloud', true, NULL, %[3]s, '2026-01-01', '2026-01-01'),
  ('signal_cli', true, '{"phoneNumber":"+390000000001"}', %[4]s, '2026-01-01', '2026-01-01');
INSERT INTO bot_bindings ("userId", channel, "externalId", "boundAt", "lastSeenAt", "createdAt", "updatedAt") VALUES
  (5, 'telegram', '1002', '2026-01-01', NULL, '2026-01-01', '2026-01-01');
`, d,
		creds(map[string]string{"botToken": tgToken, "webhookSecret": tgSecret}),
		creds(map[string]string{"appSecret": waAppSecret, "verifyToken": waVerifyToken, "accessToken": waAccessToken, "phoneNumberId": waPhoneID}),
		creds(map[string]string{"webhookSecret": signalSecret, "daemonUrl": providerURL + "/signal"}),
	)
}

// ---------------------------------------------------------------------------
// Provider finto (Telegram, Meta, signal-cli)
// ---------------------------------------------------------------------------

// sentRequest è una chiamata ricevuta dal provider finto.
type sentRequest struct {
	Side   string `json:"-"`
	Method string `json:"method"`
	Path   string `json:"path"`
	Auth   string `json:"auth,omitempty"`
	Body   any    `json:"body"`
}

// fakeProvider imita le API dei provider. I token che contengono REVOCATO
// sono rifiutati (401), quelli con LENTO falliscono setMyDescription (429).
// Le chiamate sono separate per versione con l'intestazione X-Confronto.
type fakeProvider struct {
	srv      *httptest.Server
	mu       sync.Mutex
	calls    []sentRequest
	webhooks map[string]string // side|token → url registrato
}

func newFakeProvider(t testing.TB) *fakeProvider {
	p := &fakeProvider{webhooks: map[string]string{}}
	p.srv = httptest.NewServer(http.HandlerFunc(p.serve))
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeProvider) URL() string { return p.srv.URL }

func (p *fakeProvider) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body any
	if len(data) > 0 {
		_ = json.Unmarshal(data, &body)
	}
	side := r.Header.Get(headerConfront)
	path := r.URL.Path
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p.mu.Lock()
	p.calls = append(p.calls, sentRequest{Side: side, Method: r.Method, Path: path, Auth: r.Header.Get("Authorization"), Body: body})
	p.mu.Unlock()
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/tg/bot"):
		rest := strings.TrimPrefix(r.URL.Path, "/tg/bot")
		token, method, _ := strings.Cut(rest, "/")
		if strings.Contains(token, "REVOCATO") {
			reply(401, map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
			return
		}
		switch method {
		case "getMe":
			reply(200, map[string]any{"ok": true, "result": map[string]any{
				"id": 123456789, "is_bot": true, "first_name": "Cadenza Bot", "username": "cadenza_test_bot", "can_join_groups": false,
			}})
		case "setWebhook":
			if m, ok := body.(map[string]any); ok {
				p.mu.Lock()
				p.webhooks[side+"|"+token], _ = m["url"].(string)
				p.mu.Unlock()
			}
			reply(200, map[string]any{"ok": true, "result": true, "description": "Webhook was set"})
		case "getWebhookInfo":
			p.mu.Lock()
			u := p.webhooks[side+"|"+token]
			p.mu.Unlock()
			reply(200, map[string]any{"ok": true, "result": map[string]any{"url": u, "has_custom_certificate": false, "pending_update_count": 0}})
		case "setMyDescription":
			if strings.Contains(token, "LENTO") {
				reply(429, map[string]any{"ok": false, "error_code": 429, "description": "Too Many Requests: retry after 5"})
				return
			}
			reply(200, map[string]any{"ok": true, "result": true})
		case "sendMessage":
			reply(200, map[string]any{"ok": true, "result": map[string]any{"message_id": 1}})
		default:
			reply(200, map[string]any{"ok": true, "result": true})
		}
	case strings.HasPrefix(r.URL.Path, "/meta/"):
		if strings.HasSuffix(r.URL.Path, "/messages") {
			reply(200, map[string]any{"messaging_product": "whatsapp"})
			return
		}
		reply(200, map[string]any{"display_phone_number": "+39 333 000 0000", "verified_name": "Conservatorio", "id": waPhoneID})
	case r.URL.Path == "/signal/v2/send":
		reply(201, map[string]any{"timestamp": 1})
	case r.URL.Path == "/signal/v1/about":
		reply(200, map[string]any{"version": "0.13.1", "build": 2})
	default:
		reply(404, map[string]any{"error": "sconosciuto"})
	}
}

// take restituisce e toglie le chiamate di una versione.
func (p *fakeProvider) take(side string) []sentRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out, rest []sentRequest
	for _, c := range p.calls {
		if c.Side == side {
			out = append(out, c)
		} else {
			rest = append(rest, c)
		}
	}
	p.calls = rest
	return out
}

// tagTransport aggiunge X-Confronto alle richieste della 2.0.
type tagTransport struct{ side string }

func (t tagTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(headerConfront, t.side)
	return http.DefaultTransport.RoundTrip(r)
}

// ---------------------------------------------------------------------------
// 2.0 sotto test
// ---------------------------------------------------------------------------

// goEnv è la 2.0: rotte del pacchetto su un server httptest, una
// connessione del pool per richiesta come il core. Più database (host
// diversi) simulano più istituti.
type goEnv struct {
	pools    map[string]*pgxpool.Pool // host → database dell'istituto
	pool     *pgxpool.Pool            // istituto principale
	srv      *httptest.Server
	inflight sync.WaitGroup
	provider *fakeProvider
}

type goOptions struct {
	rate     messaging.RateLimitConfig
	channels messaging.Channels // nil → HTTPChannels sul provider finto
	extraDB  map[string][]string
}

const mainHost = "conservatorio.test"

func newGoEnv(t *testing.T, p *fakeProvider, opts goOptions, seed ...string) *goEnv {
	t.Helper()
	e := &goEnv{pools: map[string]*pgxpool.Pool{}, provider: p}
	mk := func(seeds []string) *pgxpool.Pool {
		pool := testpg.TenantDB(t)
		for _, s := range seeds {
			if _, err := pool.Exec(context.Background(), s); err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
		return pool
	}
	e.pool = mk(seed)
	e.pools[mainHost] = e.pool
	for host, s := range opts.extraDB {
		e.pools[host] = mk(s)
	}

	validator := validate.New()
	life, err := lifecycle.New(lifecycle.Config{Validator: validator, Mailer: &mail.Mailer{}})
	if err != nil {
		t.Fatal(err)
	}
	bot, err := messaging.NewBot(messaging.BotConfig{Bookings: life, RateLimit: opts.rate})
	if err != nil {
		t.Fatal(err)
	}
	real := messaging.NewHTTPChannels(messaging.HTTPConfig{
		Client:           &http.Client{Timeout: 10 * time.Second, Transport: tagTransport{side: "go"}},
		TelegramBaseURL:  p.URL() + "/tg",
		MetaGraphBaseURL: p.URL() + "/meta",
	})
	channels := opts.channels
	if channels == nil {
		channels = real
	}
	mux := http.NewServeMux()
	messagingapi.Register(mux, messagingapi.Deps{
		Authenticate: confronto.FakeAuthenticate,
		SettingsKey:  settingsKey(t),
		Bot:          bot,
		Channels:     channels,
		Telegram:     real,
		PublicOrigin: func(*http.Request) string { return publicOrigin },
	})
	handler := apierror.JSONFallback(mux)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.inflight.Add(1)
		defer e.inflight.Done()
		host, _, _ := strings.Cut(r.Host, ":")
		pool, ok := e.pools[host]
		if !ok {
			pool = e.pool
		}
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(r.Context(), conn)))
	}))
	t.Cleanup(e.srv.Close)
	return e
}

// idle aspetta la fine delle elaborazioni dei webhook in corso.
func (e *goEnv) idle() { e.inflight.Wait() }

// do fa una richiesta API come who.
func (e *goEnv) do(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, e.srv.Client(), e.srv.URL, method, path, who, body)
}

// hook è un update mandato a un webhook.
type hook struct {
	channel string
	headers map[string]string
	body    []byte // corpo grezzo (JSON)
	host    string // "" = istituto principale
}

// postHook manda un webhook e restituisce la risposta.
func postHook(t *testing.T, client *http.Client, base string, h hook) confronto.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, base+"/api/messaging/"+h.channel+"/webhook", strings.NewReader(string(h.body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	if h.host != "" {
		req.Host = h.host
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	return confronto.Response{Status: res.StatusCode, Header: res.Header, Body: data}
}

// tgUpdate è un update Telegram con un messaggio di testo.
func tgUpdate(chatID int64, text string) []byte {
	b, _ := json.Marshal(map[string]any{
		"update_id": 1,
		"message": map[string]any{
			"message_id": 1, "date": 1700000000,
			"chat": map[string]any{"id": chatID, "type": "private"},
			"text": text,
		},
	})
	return b
}

func tgHook(chatID int64, text string) hook {
	return hook{channel: messaging.Telegram, headers: map[string]string{"X-Telegram-Bot-Api-Secret-Token": tgSecret}, body: tgUpdate(chatID, text)}
}

// waHook è un messaggio WhatsApp firmato con secret.
func waHook(from, text, secret string) hook {
	body, _ := json.Marshal(map[string]any{
		"object": "whatsapp_business_account",
		"entry": []any{map[string]any{"id": "1", "changes": []any{map[string]any{"field": "messages", "value": map[string]any{
			"messaging_product": "whatsapp",
			"messages":          []any{map[string]any{"from": from, "id": "wamid.1", "type": "text", "text": map[string]any{"body": text}}},
		}}}}},
	})
	return hook{channel: messaging.WhatsAppCloud, headers: map[string]string{"X-Hub-Signature-256": signWAWith(body, secret)}, body: body}
}

// signWAWith è la firma X-Hub-Signature-256 di Meta.
func signWAWith(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func signWA(body []byte) string { return signWAWith(body, waAppSecret) }

// signalHook è un messaggio di signal-cli.
func signalHook(source, text, secret string) hook {
	body, _ := json.Marshal(map[string]any{"envelope": map[string]any{"source": source, "dataMessage": map[string]any{"message": text}}})
	return hook{channel: messaging.SignalCLI, headers: map[string]string{"X-Signal-Webhook-Secret": secret}, body: body}
}

// sentTexts sono i testi mandati con sendMessage di Telegram, per chat.
func sentTexts(calls []sentRequest) []string {
	var out []string
	for _, c := range calls {
		if !strings.HasSuffix(c.Path, "/sendMessage") {
			continue
		}
		m, _ := c.Body.(map[string]any)
		out = append(out, fmt.Sprint(m["chat_id"])+": "+fmt.Sprint(m["text"]))
	}
	return out
}
