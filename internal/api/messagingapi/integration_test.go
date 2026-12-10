package messagingapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/messaging"
)

// chat manda un messaggio Telegram e restituisce le risposte inviate.
func (e *goEnv) chat(t *testing.T, chatID int64, text string) []string {
	t.Helper()
	res := postHook(t, e.srv.Client(), e.srv.URL, tgHook(chatID, text))
	if res.Status != http.StatusOK || string(res.Body) != "ok" {
		t.Fatalf("webhook %q: %d %s", text, res.Status, res.Body)
	}
	e.idle()
	return sentTexts(e.provider.take("go"))
}

func expectReply(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != 1 {
		t.Fatalf("risposte: %q, attesa una", got)
	}
	for _, w := range want {
		if !strings.Contains(got[0], w) {
			t.Fatalf("risposta senza %q:\n%s", w, got[0])
		}
	}
}

func newBotEnv(t *testing.T, opts goOptions) *goEnv {
	t.Helper()
	p := newFakeProvider(t)
	return newGoEnv(t, p, opts, confronto.SeedUsers, seedBot(t, p.URL()))
}

func scalar[T any](t *testing.T, e *goEnv, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func TestIntegrazioneWizardCompleto(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	const chat = 1002 // collegata a docente2 nel seed

	expectReply(t, e.chat(t, chat, "/book"), "Quale sede?", "1. *Sede Centrale*", "2. *Succursale Verdi*")
	expectReply(t, e.chat(t, chat, "9"), `Sede "9" non riconosciuta`)
	expectReply(t, e.chat(t, chat, "verdi"), "Quale aula in *Succursale Verdi*")
	expectReply(t, e.chat(t, chat, "Aula 12"), `Aula "Aula 12" non trovata in *Succursale Verdi*`)
	expectReply(t, e.chat(t, chat, "s5"), "non trovata") // LIKE distingue le maiuscole, come la 1.x
	expectReply(t, e.chat(t, chat, "S5"), "Quando?")
	expectReply(t, e.chat(t, chat, "domani"), "Formato non valido")
	expectReply(t, e.chat(t, chat, "domani 25-26"), "Data/ora non riconosciuti")
	expectReply(t, e.chat(t, chat, "domani 14-15:30"), "Tipo di attività?", "1. *Studio individuale*", "3. *Concerto*")
	expectReply(t, e.chat(t, chat, "Lez"), "Confermi la prenotazione?", "*Aula:* Studio 5", "14:00–15:30", "*Tipo:* Lezione")
	expectReply(t, e.chat(t, chat, "forse"), "Rispondi *si*")
	expectReply(t, e.chat(t, chat, "sì"), "✅ Prenotazione confermata (#3)!", "• 🚪 *Studio 5*", "• 🎯 Lezione")

	var typ, status, purpose string
	if err := e.pool.QueryRow(context.Background(),
		`SELECT type::text, status::text, purpose FROM bookings WHERE id = 3 AND "userId" = 5 AND "roomId" = 3`).Scan(&typ, &status, &purpose); err != nil {
		t.Fatal(err)
	}
	if typ != "lezione" || status != "confirmed" || purpose != "Prenotazione via bot" {
		t.Fatalf("prenotazione: %s %s %s", typ, status, purpose)
	}
	if st := scalar[*string](t, e, `SELECT state FROM chat_sessions WHERE "externalId" = '1002'`); st != nil {
		t.Fatalf("sessione non azzerata: %v", *st)
	}

	// Prenotazione in un'aula con approvazione: avviso agli admin in outbox.
	// Con più sedi anche la scorciatoia chiede prima la sede, come la 1.x.
	expectReply(t, e.chat(t, chat, "/book APP domani 16-17 concerto"), "Quale sede?")
	expectReply(t, e.chat(t, chat, "1"), "Confermi")
	expectReply(t, e.chat(t, chat, "si"), "⏳ Richiesta inviata (#4)")
	if n := scalar[int64](t, e, `SELECT count(*) FROM mail_outbox WHERE kind = 'booking_pending_admin'`); n == 0 {
		t.Error("nessun avviso agli admin per la richiesta in attesa")
	}

	// Conflitto con la prenotazione del seed: risposta del validatore.
	expectReply(t, e.chat(t, chat, "/book A12 domani 10:30-11:30 lezione"), "Quale sede?")
	expectReply(t, e.chat(t, chat, "Sede Centrale"), "Confermi")
	expectReply(t, e.chat(t, chat, "si"), "❌ Prenotazione non valida:")

	got := e.chat(t, chat, "/list")
	expectReply(t, got, "#3 — *Studio 5* (Succursale Verdi)", "#4 — *Sala Approvazione*", "⏳")

	expectReply(t, e.chat(t, chat, "/cancel 1"), "non è tua")
	expectReply(t, e.chat(t, chat, "/cancel 99999999999"), "#99999999999 non trovata")
	expectReply(t, e.chat(t, chat, "/cancel 3 imprevisto"), "✅ Prenotazione #3 annullata.")
	expectReply(t, e.chat(t, chat, "/cancel 3"), "non è cancellabile (stato: cancelled)")
	if r := scalar[string](t, e, `SELECT "cancelReason" FROM bookings WHERE id = 3`); r != "imprevisto" {
		t.Fatalf("motivo: %q", r)
	}

	// Annullo del wizard a metà.
	expectReply(t, e.chat(t, chat, "/book"), "Quale sede?")
	expectReply(t, e.chat(t, chat, "annulla"), "↩️ Operazione annullata.")

	// Audit: ogni messaggio in entrata e ogni risposta, catena valida.
	rep, err := audit.Verify(context.Background(), e.pool, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK || rep.Scanned == 0 {
		t.Fatalf("catena di audit: %+v", rep)
	}
}

func TestIntegrazioneComandiDiLettura(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	const chat = 1002
	expectReply(t, e.chat(t, chat, "/help"), "*Cadenza — Bot*")
	got := e.chat(t, chat, "/aule")
	expectReply(t, got, "🏢 *Sede Centrale*", "• Aula 12 `A12` — _studio · 10 posti_", "• Sala Prove", "📊 *4* aule in *2* sedi")
	expectReply(t, e.chat(t, chat, "/agenda domani"), "🟡 *Aula 12* `A12`", "▸ 10:00–11:00 _lezione_", "▸ 09:00–09:30 _prova_ ⏳", "Libere: *2/4*")
	expectReply(t, e.chat(t, chat, "/libere @Verdi domani 9-10"), "Aule libere", "· 🏢 Succursale Verdi", "• Sala Prove", "*1/2* aule libere")
	expectReply(t, e.chat(t, chat, "/libere @Nessuna"), `Sede "Nessuna" non trovata`)
	expectReply(t, e.chat(t, chat, "/check A12@Centrale domani"), "*Aula 12*", "Occupata: 10:00–11:00")
	expectReply(t, e.chat(t, chat, "/check S5 domani"), "Studio 5 è completamente libera") // la richiesta in attesa non conta
	expectReply(t, e.chat(t, chat, "/agenda constructor"), `Data "constructor" non valida`)
	expectReply(t, e.chat(t, chat, "boh"), "Non ho capito")
	// /book A1: un codice esatto vince sulle corrispondenze parziali.
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO rooms ("buildingId", name, code, floor, "createdAt", "updatedAt") VALUES (1, 'Aula 1', 'A1', 'Piano Terra', now(), now())`); err != nil {
		t.Fatal(err)
	}
	expectReply(t, e.chat(t, chat, "/book A1 domani 18-19 lezione"), "Quale sede?")
	expectReply(t, e.chat(t, chat, "1"), "*Aula:* Aula 1\n")
}

func TestIntegrazioneCollegamento(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	list := e.do(t, "GET", "/api/users/me/bot-bindings", "studente", nil)
	if list.Status != 200 || string(list.Body) != `{"bindings":[]}` {
		t.Fatalf("lista: %d %s", list.Status, list.Body)
	}
	if r := e.do(t, "GET", "/api/users/me/bot-bindings", "", nil); r.Status != 401 {
		t.Fatalf("anonimo: %d", r.Status)
	}
	res := e.do(t, "POST", "/api/users/me/bot-bindings/init", "studente", nil)
	var init struct {
		OTP     string `json:"otp"`
		Minutes int    `json:"expiresInMinutes"`
	}
	if err := json.Unmarshal(res.Body, &init); err != nil || res.Status != 200 {
		t.Fatalf("init: %d %s", res.Status, res.Body)
	}
	if !regexp.MustCompile(`^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}$`).MatchString(init.OTP) || init.Minutes != 10 {
		t.Fatalf("codice: %+v", init)
	}

	expectReply(t, e.chat(t, 5550001, "/help"), "Numero non riconosciuto")
	expectReply(t, e.chat(t, 5550001, "bind ZZZZZZ"), "Codice non valido o scaduto")
	expectReply(t, e.chat(t, 5550001, "/bind "+strings.ToLower(init.OTP)), "✅ Collegamento completato! Ciao Stud.")
	expectReply(t, e.chat(t, 5550002, "bind "+init.OTP), "Codice non valido o scaduto") // già usato
	if c := scalar[*string](t, e, `SELECT "botBindingChallenge"::text FROM users WHERE id = 2`); c != nil {
		t.Fatalf("sfida non consumata: %s", *c)
	}
	expectReply(t, e.chat(t, 5550001, "/list"), "Nessuna prenotazione futura")

	list = e.do(t, "GET", "/api/users/me/bot-bindings", "studente", nil)
	var bl struct {
		Bindings []struct {
			ID       int     `json:"id"`
			Channel  string  `json:"channel"`
			Masked   string  `json:"externalIdMasked"`
			BoundAt  string  `json:"boundAt"`
			LastSeen *string `json:"lastSeenAt"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(list.Body, &bl); err != nil || len(bl.Bindings) != 1 {
		t.Fatalf("lista: %s", list.Body)
	}
	b := bl.Bindings[0]
	if b.Channel != "telegram" || b.Masked != "555…01" || b.LastSeen == nil {
		t.Fatalf("collegamento: %+v", b)
	}
	if r := e.do(t, "DELETE", fmt.Sprintf("/api/users/me/bot-bindings/%d", b.ID), "docente", nil); r.Status != 404 {
		t.Fatalf("revoca altrui: %d %s", r.Status, r.Body)
	}
	if r := e.do(t, "DELETE", "/api/users/me/bot-bindings/abc", "studente", nil); r.Status != 404 {
		t.Fatalf("id non numerico: %d", r.Status)
	}
	if r := e.do(t, "POST", "/api/users/me/bot-bindings/confirm", "studente", nil); r.Status != 501 || !strings.Contains(string(r.Body), `"code":"NOT_IMPLEMENTED"`) {
		t.Fatalf("confirm: %d %s", r.Status, r.Body)
	}
	r := e.do(t, "DELETE", fmt.Sprintf("/api/users/me/bot-bindings/%d", b.ID), "studente", nil)
	if r.Status != 200 || string(r.Body) != `{"message":"Binding revocato"}` {
		t.Fatalf("revoca: %d %s", r.Status, r.Body)
	}
	if n := scalar[int64](t, e, `SELECT count(*) FROM chat_sessions WHERE "externalId" = '5550001' AND "deletedAt" IS NOT NULL`); n != 1 {
		t.Fatalf("sessione non cancellata: %d", n)
	}
	expectReply(t, e.chat(t, 5550001, "/help"), "Numero non riconosciuto")

	// Nuovo collegamento: la sessione cancellata riparte vuota.
	res = e.do(t, "POST", "/api/users/me/bot-bindings/init", "studente", nil)
	_ = json.Unmarshal(res.Body, &init)
	expectReply(t, e.chat(t, 5550001, "bind "+init.OTP), "Collegamento completato")
	expectReply(t, e.chat(t, 5550001, "/help"), "*Cadenza — Bot*")
	if n := scalar[int64](t, e, `SELECT count(*) FROM chat_sessions WHERE "externalId" = '5550001' AND "deletedAt" IS NULL AND "userId" = 2`); n != 1 {
		t.Fatalf("sessione non ripresa: %d", n)
	}
}

func TestIntegrazioneWebhookFirmaSbagliata(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	auditRows := func() int64 { return scalar[int64](t, e, `SELECT count(*) FROM audit_log`) }
	cases := []struct {
		name string
		h    hook
		want int
		body string
	}{
		{"telegram senza segreto", hook{channel: "telegram", body: tgUpdate(1, "/help")}, 401, "bad signature"},
		{"telegram segreto sbagliato", hook{channel: "telegram", headers: map[string]string{"X-Telegram-Bot-Api-Secret-Token": "x"}, body: tgUpdate(1, "/help")}, 401, "bad signature"},
		{"whatsapp firma di un'altra app", waHook("393331112222", "ciao", "altro-segreto"), 401, "bad signature"},
		{"whatsapp firma non esadecimale", hook{channel: "whatsapp_cloud", headers: map[string]string{"X-Hub-Signature-256": "sha256=zz"}, body: []byte(`{}`)}, 401, "bad signature"},
		{"signal segreto sbagliato", signalHook("+393331112222", "ciao", "no"), 401, "bad signature"},
		{"JSON non valido", hook{channel: "telegram", body: []byte(`{`)}, 400, ""},
	}
	for _, c := range cases {
		res := postHook(t, e.srv.Client(), e.srv.URL, c.h)
		if res.Status != c.want || (c.body != "" && string(res.Body) != c.body) {
			t.Errorf("%s: %d %s", c.name, res.Status, res.Body)
		}
	}
	// WhatsApp: corpo modificato dopo la firma.
	h := waHook("393331112222", "ciao", waAppSecret)
	h.body = []byte(strings.Replace(string(h.body), "ciao", "CIAO", 1))
	if res := postHook(t, e.srv.Client(), e.srv.URL, h); res.Status != 401 {
		t.Errorf("whatsapp corpo alterato: %d", res.Status)
	}
	e.idle()
	if calls := e.provider.take("go"); len(calls) != 0 || auditRows() != 0 {
		t.Fatalf("un webhook rifiutato ha prodotto effetti: %v, audit %d", calls, auditRows())
	}

	// Firme giuste: risposta del bot sul canale giusto.
	if res := postHook(t, e.srv.Client(), e.srv.URL, waHook("393331112222", "ciao", waAppSecret)); res.Status != 200 {
		t.Fatalf("whatsapp: %d %s", res.Status, res.Body)
	}
	if res := postHook(t, e.srv.Client(), e.srv.URL, signalHook("+393331112222", "ciao", signalSecret)); res.Status != 200 {
		t.Fatalf("signal: %d %s", res.Status, res.Body)
	}
	e.idle()
	calls := e.provider.take("go")
	if len(calls) != 2 || calls[0].Path != "/meta/"+waPhoneID+"/messages" || calls[0].Auth != "Bearer "+waAccessToken ||
		calls[1].Path != "/signal/v2/send" {
		t.Fatalf("invii: %+v", calls)
	}
	if m := calls[1].Body.(map[string]any); m["number"] != "+390000000001" {
		t.Fatalf("signal: numero dalle impostazioni: %v", m)
	}

	// Canale disabilitato: 404, e la verifica di Meta.
	if r := e.do(t, "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{"isEnabled": false}); r.Status != 200 {
		t.Fatalf("disabilita: %d %s", r.Status, r.Body)
	}
	if res := postHook(t, e.srv.Client(), e.srv.URL, tgHook(1, "/help")); res.Status != 404 || string(res.Body) != "disabled" {
		t.Fatalf("canale disabilitato: %d %s", res.Status, res.Body)
	}
	verify := func(q string) confronto.Response {
		return e.do(t, "GET", "/api/messaging/whatsapp_cloud/webhook?"+q, "", nil)
	}
	if r := verify("hub.mode=subscribe&hub.verify_token=" + waVerifyToken + "&hub.challenge=42"); r.Status != 200 || string(r.Body) != "42" {
		t.Fatalf("verifica Meta: %d %s", r.Status, r.Body)
	}
	if r := verify("hub.mode=subscribe&hub.verify_token=no&hub.challenge=42"); r.Status != 403 {
		t.Fatalf("verifica Meta con token sbagliato: %d", r.Status)
	}
}

func TestIntegrazioneWebhookIstitutiSeparati(t *testing.T) {
	p := newFakeProvider(t)
	// Il secondo istituto ha lo stesso bot configurato con un altro segreto.
	other := fmt.Sprintf(`INSERT INTO messaging_settings (channel, "isEnabled", "credentialsEncrypted", "createdAt", "updatedAt")
VALUES ('telegram', true, '%s', now(), now());`, encryptJSON(t, map[string]string{"botToken": tgToken, "webhookSecret": "segreto-dell-altro-istituto"}))
	e := newGoEnv(t, p, goOptions{extraDB: map[string][]string{"altro.test": {confronto.SeedUsers, other}}}, confronto.SeedUsers, seedBot(t, p.URL()))

	h := tgHook(1002, "/help")
	h.host = "altro.test"
	if res := postHook(t, e.srv.Client(), e.srv.URL, h); res.Status != 401 {
		t.Fatalf("segreto di un istituto su un altro: %d %s", res.Status, res.Body)
	}
	h.headers["X-Telegram-Bot-Api-Secret-Token"] = "segreto-dell-altro-istituto"
	if res := postHook(t, e.srv.Client(), e.srv.URL, h); res.Status != 200 {
		t.Fatalf("segreto giusto: %d", res.Status)
	}
	e.idle()
	// La chat 1002 è collegata solo nel primo istituto.
	if got := sentTexts(p.take("go")); len(got) != 1 || !strings.Contains(got[0], "Numero non riconosciuto") {
		t.Fatalf("risposta dell'altro istituto: %q", got)
	}
	expectReply(t, e.chat(t, 1002, "/help"), "*Cadenza — Bot*")
}

func TestIntegrazioneImpostazioniSenzaSegreti(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	r := e.do(t, "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{
		"credentials": map[string]any{"botToken": "987654321:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB", "webhookSecret": "__KEEP__", "extra": 5},
	})
	if r.Status != 200 {
		t.Fatalf("PUT: %d %s", r.Status, r.Body)
	}
	for _, res := range []confronto.Response{r, e.do(t, "GET", "/api/admin/messaging-settings", "admin", nil)} {
		for _, secret := range []string{"987654321", tgSecret, waAppSecret, waAccessToken, signalSecret} {
			if strings.Contains(string(res.Body), secret) {
				t.Fatalf("segreto %q nella risposta: %s", secret, res.Body)
			}
		}
	}
	if !strings.Contains(string(r.Body), `"credentialsSet":{"botToken":true,"webhookSecret":true,"extra":true}`) {
		t.Fatalf("credentialsSet: %s", r.Body)
	}
	cfg, ok, err := messaging.LoadConfig(context.Background(), e.pool, settingsKey(t), "telegram")
	if err != nil || !ok || cfg.Credentials["webhookSecret"] != tgSecret || cfg.Credentials["extra"] != "5" {
		t.Fatalf("credenziali salvate: %+v %v %v", cfg.Credentials, ok, err)
	}
	if r := e.do(t, "GET", "/api/admin/messaging-settings", "pending", nil); r.Status != 403 {
		t.Fatalf("admin non approvato: %d", r.Status)
	}
	if r := e.do(t, "GET", "/api/admin/messaging-settings", "studente", nil); r.Status != 403 {
		t.Fatalf("studente: %d", r.Status)
	}
}

func TestIntegrazioneAutoConfigure(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	// Senza segreto: auto-configure lo genera e lo registra su Telegram.
	if r := e.do(t, "PUT", "/api/admin/messaging-settings/telegram", "admin", map[string]any{
		"isEnabled": false, "credentials": map[string]any{"webhookSecret": ""},
	}); r.Status != 200 {
		t.Fatalf("PUT: %d %s", r.Status, r.Body)
	}
	r := e.do(t, "POST", "/api/admin/messaging-settings/telegram/auto-configure", "admin", map[string]any{"botName": " Cadenza "})
	if r.Status != 200 {
		t.Fatalf("auto-configure: %d %s", r.Status, r.Body)
	}
	var out struct {
		OK, SecretGenerated, IsEnabled bool
		WebhookURL                     string
		Warnings                       []string
		Steps                          map[string]map[string]any
	}
	if err := json.Unmarshal(r.Body, &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || !out.SecretGenerated || !out.IsEnabled || out.WebhookURL != publicOrigin+messaging.WebhookPath ||
		len(out.Warnings) != 0 || out.Steps["setMyName"]["name"] != "Cadenza" || out.Steps["getWebhookInfo"]["ok"] != true {
		t.Fatalf("esito: %s", r.Body)
	}
	var secret string
	for _, c := range e.provider.take("go") {
		if strings.HasSuffix(c.Path, "/setWebhook") {
			secret, _ = c.Body.(map[string]any)["secret_token"].(string)
		}
	}
	if len(secret) != 64 {
		t.Fatalf("segreto registrato: %q", secret)
	}
	h := tgHook(1002, "/help")
	h.headers["X-Telegram-Bot-Api-Secret-Token"] = secret
	if res := postHook(t, e.srv.Client(), e.srv.URL, h); res.Status != 200 {
		t.Fatalf("webhook con il segreto generato: %d", res.Status)
	}
	e.idle()
	if r := e.do(t, "GET", "/api/admin/messaging-settings/telegram/webhook-info", "admin", nil); !strings.Contains(string(r.Body), `"matches":true`) {
		t.Fatalf("webhook-info: %s", r.Body)
	}
}

func TestIntegrazioneLockDellaChat(t *testing.T) {
	e := newBotEnv(t, goOptions{})
	// Prenotazione della chat 1002 (docente2) da annullare in parallelo.
	expectReply(t, e.chat(t, 1002, "/book S5 domani 18-19 lezione"), "Quale sede?")
	expectReply(t, e.chat(t, 1002, "2"), "Confermi")
	expectReply(t, e.chat(t, 1002, "si"), "#3")
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			postHook(t, e.srv.Client(), e.srv.URL, tgHook(1002, "/cancel 3"))
		}()
	}
	wg.Wait()
	e.idle()
	got := sentTexts(e.provider.take("go"))
	done := 0
	for _, s := range got {
		if strings.Contains(s, "✅ Prenotazione #3 annullata.") {
			done++
		}
	}
	if len(got) != 6 || done != 1 {
		t.Fatalf("risposte: %q", got)
	}
}

func TestIntegrazioneLimiteMessaggi(t *testing.T) {
	e := newBotEnv(t, goOptions{rate: messaging.RateLimitConfig{PerMinute: 3}})
	for i := range 3 {
		expectReply(t, e.chat(t, 7000, fmt.Sprint("x", i)), "Numero non riconosciuto")
	}
	expectReply(t, e.chat(t, 7000, "x"), "⛔ Limite messaggi superato. Riprova tra 1 ora.")
	expectReply(t, e.chat(t, 7000, "x"), "⛔ Hai inviato troppi messaggi. Riprova tra 60 minuti.")
	expectReply(t, e.chat(t, 7001, "x"), "Numero non riconosciuto") // un'altra chat non è limitata
}
