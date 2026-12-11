package messagingapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/messaging"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// Il confronto con la 1.x: due database con lo stesso seed, uno servito
// dall'app Express vera (testdata/server1x.js), l'altro dal Go. Ogni caso
// manda la stessa richiesta (API o update di un webhook) alle due versioni e
// confronta la risposta HTTP, le chiamate ai provider (messaggi in uscita,
// setWebhook, getMe, …) registrate dallo stesso provider finto e lo stato
// del database (impostazioni con le credenziali decifrate, collegamenti,
// sessioni, sfide, prenotazioni, audit, outbox).
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/messagingapi -run Confronto1x

// Limite di messaggi al minuto per chat in entrambe le versioni.
const ratePerMinute = 40

// side è una delle due versioni.
type side struct {
	name   string
	base   string
	client *http.Client
	pool   *pgxpool.Pool
	tokens map[string]string // utente → token (Bearer)
	idle   func(t *testing.T)
	otp    string // ultimo codice di collegamento ricevuto
}

func (s *side) api(t *testing.T, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, s.client, s.base, method, path, s.tokens[who], body)
}

// caso è una richiesta del confronto: API (method, path, who, body) o
// webhook (hook). bodyFn e hookFn costruiscono la richiesta per versione
// (il codice OTP è diverso).
type caso struct {
	name               string
	method, path, who  string
	body               any
	bodyFn             func(s *side) any
	hook               *hook
	hookFn             func(s *side) hook
	voluta             string // differenza voluta: si controlla solo goStatus
	goStatus           int
	ignoreBodyDiffKeys []string
}

func api(name, method, path, who string, body any) caso {
	return caso{name: name, method: method, path: path, who: who, body: body}
}

func tg(name string, chat int64, text string) caso {
	h := tgHook(chat, text)
	return caso{name: name, hook: &h}
}

func tgBind(name string, chat int64) caso {
	return caso{name: name, hookFn: func(s *side) hook { return tgHook(chat, "bind "+s.otp) }}
}

func withHook(name string, h hook) caso { return caso{name: name, hook: &h} }

func (c caso) run(t *testing.T, s *side) confronto.Response {
	t.Helper()
	switch {
	case c.hook != nil || c.hookFn != nil:
		h := c.hook
		if c.hookFn != nil {
			v := c.hookFn(s)
			h = &v
		}
		res := postHook(t, s.client, s.base, *h)
		s.idle(t)
		return res
	default:
		body := c.body
		if c.bodyFn != nil {
			body = c.bodyFn(s)
		}
		res := s.api(t, c.method, c.path, c.who, body)
		s.idle(t) // le righe di audit della 1.x arrivano dopo la risposta
		if strings.HasSuffix(c.path, "/bot-bindings/init") && res.Status == 200 {
			var v struct{ OTP string }
			_ = json.Unmarshal(res.Body, &v)
			s.otp = v.OTP
		}
		return res
	}
}

func TestIntegrazioneConfronto1xMessaggistica(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	p := newFakeProvider(t)
	seed := []string{confronto.SeedUsers, seedBot(t, p.URL())}
	g := newGoEnv(t, p, goOptions{rate: messaging.RateLimitConfig{PerMinute: ratePerMinute}}, seed...)
	node := startNode1x(t, p.URL(), seed...)
	goSide := &side{
		name: "go", base: g.srv.URL, client: g.srv.Client(), pool: g.pool,
		tokens: map[string]string{}, idle: func(*testing.T) { g.idle() },
	}
	for who := range confronto.Users {
		goSide.tokens[who] = who
	}

	d := tomorrow()
	edited := tgHook(4004, "/help")
	edited.body = []byte(`{"update_id":2,"edited_message":{"message_id":2,"chat":{"id":4004},"text":"/aule"}}`)
	photo := tgHook(4004, "")
	photo.body = []byte(`{"update_id":3,"message":{"message_id":3,"chat":{"id":4004},"photo":[{"file_id":"x"}]}}`)
	noMsg := tgHook(4004, "")
	noMsg.body = []byte(`{"update_id":4,"my_chat_member":{"chat":{"id":4004}}}`)
	channelPost := tgHook(4004, "")
	channelPost.body = []byte(`{"update_id":5,"channel_post":{"message_id":5,"chat":{"id":-1001234567890},"text":"/help"}}`)
	longID := tgHook(4004, "")
	longID.body = []byte(`{"update_id":6,"message":{"message_id":6,"chat":{"id":"` + strings.Repeat("9", 191) + `"},"text":"/help"}}`)
	wrongSecret := tgHook(4004, "/help")
	wrongSecret.headers["X-Telegram-Bot-Api-Secret-Token"] = "sbagliato"
	noSecret := hook{channel: "telegram", body: tgUpdate(4004, "/help")}
	waBad := waHook("393331112222", "ciao", "altro-segreto")
	waVideo := waHook("393331112222", "ciao", waAppSecret)
	waVideo.body = []byte(strings.Replace(string(waVideo.body), `"type":"text"`, `"type":"video"`, 1))
	waVideo = resign(waVideo)

	cases := []caso{
		// --- Impostazioni dei canali ---
		api("lista iniziale", "GET", "/api/admin/messaging-settings", "admin", nil),
		api("lista come studente", "GET", "/api/admin/messaging-settings", "studente", nil),
		api("lista anonima", "GET", "/api/admin/messaging-settings", "", nil),
		api("lista come admin non approvato", "GET", "/api/admin/messaging-settings", "pending", nil),
		api("auto-configure come docente", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "docente", nil),
		api("canale sconosciuto", "PUT", "/api/admin/messaging-settings/sms", "admin", map[string]any{"isEnabled": true}),
		api("token Telegram malformato", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"credentials": map[string]any{"botToken": "123:abc"}}),
		api("email: crea con credenziali", "PUT", "/api/admin/messaging-settings/email_imap", "admin", map[string]any{
			"isEnabled": true, "settings": map[string]any{"pollIntervalSec": 30, "host": "imap.test"},
			"credentials": map[string]any{"user": "book@test", "password": "pw", "port": 993, "secure": true, "list": []any{1, "a"}},
		}),
		api("email: mantiene e cancella", "PUT", "/api/admin/messaging-settings/email_imap", "admin", map[string]any{
			"credentials": map[string]any{"password": "__KEEP__", "user": "", "port": nil, "nuovo": "x"},
		}),
		api("email: niente da cambiare", "PUT", "/api/admin/messaging-settings/email_imap", "admin", map[string]any{"isEnabled": true, "settings": map[string]any{"host": "imap.test", "pollIntervalSec": 30}}),
		api("email: tutto cancellato", "PUT", "/api/admin/messaging-settings/email_imap", "admin", map[string]any{"credentials": map[string]any{"password": "", "secure": "", "list": "", "nuovo": ""}, "settings": []any{1}}),
		api("whatsapp: corpo non oggetto", "PUT", "/api/admin/messaging-settings/whatsapp_cloud", "admin", []any{1, 2}),
		api("prova telegram", "POST", "/api/admin/messaging-settings/telegram/test", "admin", nil),
		api("prova whatsapp", "POST", "/api/admin/messaging-settings/whatsapp_cloud/test", "admin", nil),
		api("prova signal", "POST", "/api/admin/messaging-settings/signal_cli/test", "admin", nil),
		api("prova email (stub)", "POST", "/api/admin/messaging-settings/email_imap/test", "admin", nil),
		api("prova canale sconosciuto", "POST", "/api/admin/messaging-settings/sms/test", "admin", nil),
		api("webhook-info prima della configurazione", "GET", "/api/admin/messaging-settings/telegram/webhook-info", "admin", nil),
		api("webhook-info whatsapp", "GET", "/api/admin/messaging-settings/whatsapp_cloud/webhook-info", "admin", nil),
		api("auto-configure whatsapp", "POST", "/api/admin/messaging-settings/whatsapp_cloud/auto-configure", "admin", nil),
		api("auto-configure su http", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", map[string]any{"frontendUrl": "http://cadenza.example.it"}),
		api("auto-configure su localhost", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", map[string]any{"frontendUrl": "https://localhost:3000"}),
		api("auto-configure", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", map[string]any{"frontendUrl": " https://cadenza.example.it/ ", "botName": "  Cadenza Test  "}),
		api("webhook-info dopo", "GET", "/api/admin/messaging-settings/telegram/webhook-info", "admin", nil),
		api("toglie il segreto", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"isEnabled": false, "credentials": map[string]any{"webhookSecret": ""}}),
		api("prova su canale disabilitato", "POST", "/api/admin/messaging-settings/telegram/test", "admin", nil),
		api("auto-configure genera il segreto", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", map[string]any{}),
		api("rimette il segreto", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"credentials": map[string]any{"webhookSecret": tgSecret}}),
		api("token lento", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"credentials": map[string]any{"botToken": " 222222222:LENTOxxxxxxxxxxxxxxxxxxxxxxxxxxxxx "}}),
		api("auto-configure con avvisi", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", nil),
		api("token revocato", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"credentials": map[string]any{"botToken": "999999999:REVOCATOxxxxxxxxxxxxxxxxxxxxxxxxxx"}}),
		api("prova con token revocato", "POST", "/api/admin/messaging-settings/telegram/test", "admin", nil),
		api("webhook-info con token revocato", "GET", "/api/admin/messaging-settings/telegram/webhook-info", "admin", nil),
		api("auto-configure con token revocato", "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", nil),
		api("ripristina il token", "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"credentials": map[string]any{"botToken": tgToken, "webhookSecret": "__KEEP__"}}),
		api("lista finale", "GET", "/api/admin/messaging-settings", "admin", nil),

		// --- Webhook: autenticazione per canale ---
		withHook("telegram senza segreto", noSecret),
		withHook("telegram segreto sbagliato", wrongSecret),
		withHook("telegram chat non collegata", tgHook(4004, "ciao")),
		withHook("whatsapp firma sbagliata", waBad),
		withHook("whatsapp numero sconosciuto", waHook("393331112222", "ciao", waAppSecret)),
		withHook("whatsapp messaggio non testuale", waVideo),
		withHook("signal segreto sbagliato", signalHook("+393331112222", "ciao", "no")),
		withHook("signal numero sconosciuto", signalHook("+393331112222", "ciao", signalSecret)),
		api("verifica Meta", "GET", "/api/messaging/whatsapp_cloud/webhook?hub.mode=subscribe&hub.verify_token="+waVerifyToken+"&hub.challenge=1158201444", "", nil),
		api("verifica Meta senza challenge", "GET", "/api/messaging/whatsapp_cloud/webhook?hub.mode=subscribe&hub.verify_token="+waVerifyToken, "", nil),
		api("verifica Meta con token sbagliato", "GET", "/api/messaging/whatsapp_cloud/webhook?hub.mode=subscribe&hub.verify_token=no&hub.challenge=1", "", nil),
		api("verifica Meta senza mode", "GET", "/api/messaging/whatsapp_cloud/webhook?hub.verify_token="+waVerifyToken+"&hub.challenge=1", "", nil),
		withHook("edited_message", edited),
		withHook("messaggio senza testo", photo),
		withHook("update senza messaggio", noMsg),
		withHook("channel_post", channelPost),
		withHook("externalId oltre 190 caratteri", longID),

		// --- Collegamento ---
		api("collegamenti vuoti", "GET", "/api/users/me/bot-bindings", "studente", nil),
		api("collegamenti anonimi", "GET", "/api/users/me/bot-bindings", "", nil),
		api("codice", "POST", "/api/users/me/bot-bindings/init", "studente", nil),
		api("conferma via web", "POST", "/api/users/me/bot-bindings/confirm", "studente", nil),
		tg("codice sbagliato", 2001, "bind ZZZZZZ"),
		tg("comando prima del collegamento", 2001, "/help"),
		tgBind("collegamento", 2001),
		tgBind("codice già usato", 2002),
		api("collegamenti dopo", "GET", "/api/users/me/bot-bindings", "studente", nil),
		api("codice del docente", "POST", "/api/users/me/bot-bindings/init", "docente", nil),
		{name: "collegamento del docente (nome con Markdown)", hookFn: func(s *side) hook { return tgHook(3003, "/bind "+strings.ToLower(s.otp)) }},

		// --- Comandi ---
		tg("help", 2001, "/help"),
		tg("aiuto", 2001, "aiuto"),
		tg("aule", 2001, "/aule"),
		tg("agenda di oggi", 2001, "/agenda"),
		tg("agenda di domani", 2001, "/agenda domani"),
		tg("agenda per data", 2001, "/agenda "+d),
		tg("agenda data non valida", 2001, "/agenda 31/02/2026"),
		tg("oggi", 2001, "/oggi"),
		tg("domani", 2001, "domani"),
		tg("libere", 2001, "/libere"),
		tg("libere domani in fascia", 2001, "/libere domani 9-10"),
		tg("libere con sede", 2001, "/libere @Verdi domani"),
		tg("libere con sede fra virgolette", 2001, `/libere @"Sede Centrale" 10:30-10:45 domani`),
		tg("libere sede sconosciuta", 2001, "/libere @Nessuna"),
		tg("libere orario non valido", 2001, "/libere domani 25-26"),
		tg("libere minuti oltre 59", 2001, "/libere domani 9:75-11"),
		tg("check", 2001, "/check A12 domani"),
		tg("check con sede", 2001, "/check A12@Centrale domani"),
		tg("check con sede a sinistra", 2001, "/check Centrale/A12 domani"),
		tg("check aula libera", 2001, "/check Studio 5 domani"),
		tg("check aula sconosciuta", 2001, "/check Z99 domani"),
		tg("check data non valida", 2001, "/check A12 ieri"),
		// Nomi di proprietà di Object come giorno: data non valida, subito
		// (correzione 04651e7 della 1.x).
		tg("agenda constructor", 2001, "/agenda constructor"),
		tg("agenda __proto__", 2001, "/agenda __proto__"),
		tg("libere toString", 2001, "/libere toString"),
		tg("check hasOwnProperty", 2001, "/check A12 hasOwnProperty"),
		tg("list vuota", 2001, "/list"),
		tg("non capito", 2001, "boh"),

		// --- Wizard (chat 1002, collegata a docente2 nel seed) ---
		tg("book", 1002, "/book"),
		tg("sede sbagliata", 1002, "7"),
		tg("sede per nome parziale", 1002, "verdi"),
		tg("aula sconosciuta", 1002, "Aula 12"),
		tg("aula", 1002, "Studio"),
		tg("quando incompleto", 1002, "domani"),
		tg("quando non valido", 1002, "domani 20-19"),
		tg("quando con nome di proprietà", 1002, "constructor 14-15"),
		tg("quando", 1002, "domani 14-15:30"),
		tg("tipo sconosciuto", 1002, "danza"),
		tg("tipo per numero", 1002, "2"),
		tg("conferma non chiara", 1002, "forse"),
		tg("conferma", 1002, "Sì"),
		tg("list", 1002, "/list"),
		tg("book con scorciatoia", 1002, "/book APP domani 16-17 concerto"),
		tg("sede della scorciatoia", 1002, "Sede Centrale"),
		tg("conferma richiesta da approvare", 1002, "ok"),
		tg("book in conflitto", 1002, "/prenota A12 domani 10:30-11:30 lezione"),
		tg("sede del conflitto", 1002, "1"),
		tg("conferma del conflitto", 1002, "si"),
		tg("book annullato", 1002, "/book"),
		tg("annulla", 1002, "annulla"),
		tg("book e no", 1002, "/book S5 dopodomani"),
		tg("sede e data sbagliata", 1002, "2"),
		tg("data", 1002, "domani 18-19"),
		tg("tipo", 1002, "studio"),
		tg("no", 1002, "no"),
		tg("annulla altrui", 1002, "/cancel 1"),
		tg("annulla inesistente", 1002, "/cancel 999"),
		tg("annulla con motivo", 1002, "/cancel 3 imprevisto"),
		tg("annulla di nuovo", 1002, "/cancel 3"),
		tg("annulla la richiesta", 1002, "/cancel 0004"),
		tg("annulla la richiesta del seed", 1002, "/cancel 2"),
		tg("list dopo gli annulli", 1002, "/list"),
		tg("docente: help", 3003, "/help"),

		// --- Revoca e nuovo collegamento ---
		api("revoca altrui", "DELETE", "/api/users/me/bot-bindings/2", "docente", nil),
		api("revoca inesistente", "DELETE", "/api/users/me/bot-bindings/999", "studente", nil),
		{name: "revoca con id non numerico", method: "DELETE", path: "/api/users/me/bot-bindings/abc", who: "studente",
			voluta: "id non numerico: 404 come un id inesistente (la 1.x risponde 500 per l'errore di cast)", goStatus: 404},
		api("revoca", "DELETE", "/api/users/me/bot-bindings/2", "studente", nil),
		tg("dopo la revoca", 2001, "/help"),
		api("nuovo codice", "POST", "/api/users/me/bot-bindings/init", "studente", nil),
		tgBind("nuovo collegamento", 2001),
		tg("sessione ripresa", 2001, "/book"),
		tg("sessione ripresa: sede", 2001, "2"),
	}
	// Limite di messaggi: la chat 5005 non collegata ne manda uno in più.
	for i := 0; i <= ratePerMinute+1; i++ {
		cases = append(cases, tg(fmt.Sprintf("raffica %02d", i), 5005, fmt.Sprint("msg ", i)))
	}

	tables := []confronto.Table{
		{Name: "messaging_settings", Query: `SELECT jsonb_build_object('id', id, 'channel', channel, 'isEnabled', "isEnabled", 'settings', settings::jsonb,
			'hasCredentials', "credentialsEncrypted" IS NOT NULL, 'createdAt', "createdAt", 'updatedAt', "updatedAt") FROM messaging_settings ORDER BY id`},
		{Name: "bot_bindings", Query: `SELECT to_jsonb(b) FROM bot_bindings b ORDER BY id`},
		{Name: "chat_sessions", Query: `SELECT jsonb_build_object('id', id, 'channel', channel, 'externalId', "externalId", 'userId', "userId",
			'state', state, 'slots', slots::jsonb, 'expiresAt', "expiresAt", 'deletedAt', "deletedAt", 'createdAt', "createdAt", 'updatedAt', "updatedAt")
			FROM chat_sessions ORDER BY id`},
		{Name: "users", Query: `SELECT jsonb_build_object('id', id, 'updatedAt', "updatedAt", 'challenge', CASE WHEN "botBindingChallenge" IS NULL THEN NULL
			ELSE jsonb_build_object('hash', left("botBindingChallenge"::jsonb->>'tokenHash', 7), 'expiresAt', "botBindingChallenge"::jsonb->'expiresAt',
			'keys', (SELECT jsonb_agg(k ORDER BY k) FROM jsonb_object_keys("botBindingChallenge"::jsonb) k)) END) FROM users ORDER BY id`},
		{Name: "bookings", Query: `SELECT jsonb_build_object('id', id, 'userId', "userId", 'roomId', "roomId", 'startTime', "startTime", 'endTime', "endTime",
			'start', to_char("startTime" AT TIME ZONE 'Europe/Rome', 'HH24:MI'), 'end', to_char("endTime" AT TIME ZONE 'Europe/Rome', 'HH24:MI'),
			'type', type, 'status', status, 'purpose', purpose, 'notes', notes, 'origin', origin, 'cancelReason', "cancelReason",
			'cancelledAt', "cancelledAt", 'deletedAt', "deletedAt") FROM bookings ORDER BY id`},
		{Name: "audit_log", Query: `SELECT jsonb_build_object('actorId', "actorId", 'action', action, 'targetType', "targetType", 'targetId', "targetId",
			'path', path, 'statusCode', "statusCode", 'payload', payload::jsonb, 'response', response::jsonb, 'ip', ip, 'userAgent', "userAgent")
			FROM audit_log ORDER BY id`},
		{Name: "mail_outbox", Query: `SELECT jsonb_build_object('kind', kind, 'to', "to", 'status', status) FROM mail_outbox ORDER BY kind, "to"`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			want := c.run(t, node)
			got := c.run(t, goSide)
			dump := os.Getenv("CADENZA_CONFRONTO_DUMP") != ""
			if dump {
				t.Logf("1.x %d %s\n2.0 %d %s", want.Status, want.Body, got.Status, got.Body)
			}
			if c.voluta != "" {
				t.Logf("differenza voluta: %s (1.x %d %s)", c.voluta, want.Status, want.Body)
				if got.Status != c.goStatus {
					t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, c.goStatus, got.Body)
				}
			} else {
				compareResponse(t, want, got)
			}
			wantCalls, gotCalls := normalizeCalls(p.take("1x")), normalizeCalls(p.take("go"))
			if dump {
				t.Logf("chiamate 1.x %s\nchiamate 2.0 %s", wantCalls, gotCalls)
			}
			if diffs := confronto.Diff("provider", wantCalls, gotCalls); len(diffs) > 0 {
				t.Errorf("%d differenze nelle chiamate ai provider (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
			wantDB, gotDB := snapshot(t, node.pool, tables), snapshot(t, goSide.pool, tables)
			if diffs := confronto.Diff("db", wantDB, gotDB); len(diffs) > 0 {
				t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
			}
		})
	}

	// La catena di audit della 2.0 è sempre valida. La 1.x registra le
	// risposte senza intent con un hash che comprende "intent": null, mentre
	// nel payload salvato la chiave manca: la sua stessa verifica le segnala
	// come manomesse (difetto della 1.x, vedi il doc di internal/messaging).
	goRep, err := audit.Verify(context.Background(), goSide.pool, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !goRep.OK {
		t.Errorf("catena di audit della 2.0 non valida: %+v", goRep)
	}
	nodeRep, err := audit.Verify(context.Background(), node.pool, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verifica della catena: 2.0 %d righe, ok=%v; 1.x %d righe, ok=%v, %d problemi", goRep.Scanned, goRep.OK, nodeRep.Scanned, nodeRep.OK, nodeRep.IssuesCount)
	// Ogni problema della 1.x è proprio quello: hash_mismatch su una risposta
	// del bot senza intent né reason.
	var expected int
	if err := node.pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_log
		WHERE "targetType" = 'ChatMessage' AND path LIKE '%/out' AND NOT (payload::jsonb ? 'intent') AND NOT (payload::jsonb ? 'reason')`).Scan(&expected); err != nil {
		t.Fatal(err)
	}
	if nodeRep.IssuesCount != expected || expected == 0 {
		t.Errorf("1.x: %d problemi nella catena, attesi %d", nodeRep.IssuesCount, expected)
	}
	for _, is := range nodeRep.Issues {
		var path string
		var hasIntent bool
		if err := node.pool.QueryRow(context.Background(), `SELECT path, payload::jsonb ? 'intent' FROM audit_log WHERE id = $1`, is.ID).Scan(&path, &hasIntent); err != nil {
			t.Fatal(err)
		}
		if is.Type != audit.IssueHashMismatch || !strings.HasSuffix(path, "/out") || hasIntent {
			t.Errorf("1.x: problema inatteso nella catena: %+v (%s)", is, path)
		}
	}
}

// compareResponse confronta stato, tipo e corpo (JSON normalizzato o testo).
func compareResponse(t *testing.T, want, got confronto.Response) {
	t.Helper()
	if got.Status != want.Status {
		t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
	}
	mt := func(h http.Header) string {
		ct, _, _ := strings.Cut(h.Get("Content-Type"), ";")
		return strings.TrimSpace(ct)
	}
	if a, b := mt(want.Header), mt(got.Header); a != b {
		t.Errorf("Content-Type: 1.x %q, 2.0 %q", a, b)
	}
	if mt(want.Header) != "application/json" {
		if string(want.Body) != string(got.Body) {
			t.Errorf("corpo: 1.x %q, 2.0 %q", want.Body, got.Body)
		}
		return
	}
	if want.Status >= 500 {
		return
	}
	a, b := normalizeBody(t, want.Body), normalizeBody(t, got.Body)
	if diffs := confronto.Diff("", a, b); len(diffs) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.Body, got.Body)
	}
}

var hex64RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// normalizeBody normalizza gli istanti e i valori casuali (codice OTP).
func normalizeBody(t *testing.T, body []byte) any {
	v := confronto.NormalizeBody(t, "risposta", body)
	if m, ok := v.(map[string]any); ok {
		if _, has := m["otp"]; has {
			m["otp"] = "<otp>"
		}
	}
	return v
}

// normalizeCalls rende confrontabili le chiamate ai provider: il segreto
// generato da auto-configure è casuale.
func normalizeCalls(calls []sentRequest) []any {
	out := []any{}
	for _, c := range calls {
		if m, ok := c.Body.(map[string]any); ok {
			if s, ok := m["secret_token"].(string); ok && hex64RE.MatchString(s) {
				m["secret_token"] = "<generato>"
			}
		}
		data, _ := json.Marshal(c)
		var v any
		_ = json.Unmarshal(data, &v)
		out = append(out, v)
	}
	return out
}

// snapshot legge le tabelle e aggiunge le credenziali decifrate dei canali.
func snapshot(t *testing.T, pool *pgxpool.Pool, tables []confronto.Table) map[string]any {
	t.Helper()
	out := confronto.Snapshot(t, pool, tables)
	rows, err := pool.Query(context.Background(), `SELECT channel, "credentialsEncrypted" FROM messaging_settings ORDER BY channel`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	creds := map[string]any{}
	for rows.Next() {
		var ch string
		var enc *string
		if err := rows.Scan(&ch, &enc); err != nil {
			t.Fatal(err)
		}
		v := messaging.DecryptCredentials(settingsKey(t), enc)
		var m map[string]any
		_ = json.Unmarshal([]byte(audit.Stringify(v)), &m)
		for k, val := range m {
			if s, ok := val.(string); ok && hex64RE.MatchString(s) {
				m[k] = "<generato>"
			}
		}
		creds[ch] = m
	}
	out["credentials"] = creds
	// Il codice di collegamento scritto nella chat è casuale.
	if rows, ok := out["audit_log"].([]any); ok {
		for _, r := range rows {
			if p, ok := r.(map[string]any)["payload"].(map[string]any); ok {
				if s, ok := p["text"].(string); ok && bindTextRE.MatchString(s) {
					p["text"] = "bind <otp>"
				}
			}
		}
	}
	return out
}

var bindTextRE = regexp.MustCompile(`(?i)^/?bind [A-Z0-9]{6}$`)

// resign ricalcola la firma WhatsApp di un corpo modificato.
func resign(h hook) hook {
	h.headers = map[string]string{"X-Hub-Signature-256": signWA(h.body)}
	return h
}

// ---------------------------------------------------------------------------
// 1.x
// ---------------------------------------------------------------------------

// startNode1x crea il database della 1.x con lo stesso seed e avvia
// testdata/server1x.js su una porta libera; lo spegne a fine test. Senza
// node o backend/node_modules il test è saltato.
func startNode1x(t *testing.T, providerURL string, seed ...string) *side {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente: confronto con la 1.x saltato")
	}
	pool := testpg.TenantDB(t)
	for _, s := range seed {
		if _, err := pool.Exec(context.Background(), s); err != nil {
			t.Fatalf("seed 1.x: %v", err)
		}
	}
	cc := pool.Config().ConnConfig
	port := freePort(t)
	dir := t.TempDir()
	_, self, _, _ := runtime.Caller(0)
	script := filepath.Join(filepath.Dir(self), "testdata", "server1x.js")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, script, filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test", "PORT="+strconv.Itoa(port), "UPLOADS_DIR="+dir,
		"DB_DIALECT=postgres", "DB_LOGGING=false", "DB_SYNC_MODE=none",
		"DB_HOST="+cc.Host, "DB_PORT="+strconv.Itoa(int(cc.Port)),
		"DB_NAME="+cc.Database, "DB_USER="+cc.User, "DB_PASSWORD="+cc.Password,
		"JWT_SECRET="+confronto.JWTSecret, "SETTINGS_ENCRYPTION_KEY="+confronto.SettingsSecret,
		"SESSION_SECRET=confronto", "BCRYPT_COST=4", "DISABLE_RATE_LIMIT=true",
		"TZ=Europe/Rome", "SMTP_HOST=", "FRONTEND_URL="+publicOrigin,
		"MESSAGING_RATE_PER_MIN="+strconv.Itoa(ratePerMinute),
		"CONFRONTO_PROVIDER="+providerURL,
	)
	logFile, err := os.Create(filepath.Join(dir, "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() || os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				s := string(out)
				if len(s) > 6000 {
					s = "…" + s[len(s)-6000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	signer, err := auth.NewTokens([]byte(confronto.JWTSecret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := &side{
		name: "1x", base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 30 * time.Second},
		pool: pool, tokens: map[string]string{},
	}
	for who, u := range confronto.Users {
		if s.tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	s.idle = func(t *testing.T) {
		t.Helper()
		res, err := s.client.Get(s.base + "/__confronto/idle")
		if err != nil {
			t.Fatalf("idle della 1.x: %v", err)
		}
		_ = res.Body.Close()
	}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := s.client.Get(s.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return s
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", s.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	for {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		if port != 3199 {
			return port
		}
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod non trovato")
		}
		dir = parent
	}
}
