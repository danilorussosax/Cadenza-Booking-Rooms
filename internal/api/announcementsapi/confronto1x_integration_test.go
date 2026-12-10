package announcementsapi_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/announcementsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
)

// seedAvvisi: un corso con uno studente (6) e un docente senza notifiche
// avvisi (7), due edifici (il 2 cancellato), la posta attiva e avvisi di
// ogni audience e stato. Le date sono fisse: passato (2026), futuro (2099).
const seedAvvisi = confronto.SeedUsers + `
INSERT INTO courses (id, code, name, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'PIA', 'Pianoforte', '2026-01-01', '2026-01-01', NULL),
  (2, 'VLN', 'Violino', '2026-01-01', '2026-01-01', '2026-01-01');
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "courseId", "notifyOnAnnouncements", "emailNotifications", "createdAt", "updatedAt") VALUES
  (6, 'pianista@test.local', 'Pia', 'Nista', 'studente', 'approved', true, 1, true, true, '2026-01-01', '2026-01-01'),
  (7, 'muto@test.local', 'Mu', 'To', 'docente', 'approved', true, NULL, false, true, '2026-01-01', '2026-01-01'),
  (8, 'nullo@test.local', 'Nu', 'Llo', 'docente', 'approved', true, NULL, NULL, true, '2026-01-01', '2026-01-01');
SELECT setval('users_id_seq', 8);
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Edificio A', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Edificio B', '2026-01-01', '2026-01-01', '2026-01-01');
INSERT INTO mail_settings (id, "isEnabled", host, port, "replyTo", "createdAt", "updatedAt")
  VALUES (1, true, 'smtp.ok.test', 587, 'segreteria@example.it', '2026-01-01', '2026-01-01');
INSERT INTO announcements (id, title, body, "publishedAt", "expiresAt", audience, "isPinned", "isActive", "emailSentAt", "createdBy", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 'Benvenuti', 'Inizio anno', '2026-01-02', NULL, '{"kind":"all"}', true, true, '2026-01-01', 1, '2026-01-01', '2026-01-01', NULL),
  (2, 'Ai docenti', 'Collegio', '2026-01-03', '2099-01-01', '{"kind":"role","value":"docente"}', false, true, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (3, 'Agli studenti', 'Esami', '2026-01-04', NULL, '{"kind":"role","value":"studente"}', false, true, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 'Pianoforte', 'Saggio', '2026-01-05', NULL, '{"kind":"course","value":1}', false, true, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (5, 'Edificio A', 'Lavori', '2026-01-06', NULL, '{"kind":"building","value":1}', true, true, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (6, 'Scaduto', 'Vecchio', '2026-01-07', '2026-02-01', '{"kind":"all"}', false, true, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (7, 'Futuro', 'Domani', '2099-01-01', NULL, '{"kind":"all"}', false, true, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (8, 'Spento', 'Inattivo', '2026-01-08', NULL, '{"kind":"all"}', false, false, NULL, 1, '2026-01-01', '2026-01-01', NULL),
  (9, 'Cancellato', 'Via', '2026-01-09', NULL, '{"kind":"all"}', false, true, NULL, 1, '2026-01-01', '2026-01-01', '2026-01-01'),
  (10, 'Strano', 'Audience rotta', '2026-01-10', NULL, '{"kind":"role","value":"bidello"}', false, true, NULL, 4, '2026-01-01', '2026-01-01', NULL);
SELECT setval('announcements_id_seq', 10);
`

var tabelleAvvisi = []confronto.Table{
	{Name: "announcements", Query: `SELECT to_jsonb(a) FROM announcements a ORDER BY id`},
	{Name: "mail_outbox", Query: `SELECT jsonb_build_object('kind', kind, 'to', "to", 'subject', subject, 'bodyHtml', "bodyHtml",
		'replyTo', "replyTo", 'priority', priority, 'key', "idempotencyKey", 'status', status, 'attempts', attempts)
		FROM mail_outbox ORDER BY "idempotencyKey", "to"`},
}

// passo è un caso con, facoltativi, SQL da eseguire prima su entrambi i
// database e la posta da accendere o spegnere (nella 1.x via API, che
// svuota la cache di 60 s della configurazione SMTP).
type passo struct {
	c    confronto.Case
	sql  string
	mail *bool
}

func caso(name, method, path, who string, body any) passo {
	return passo{c: confronto.Case{name, method, path, who, body}}
}

func TestIntegrazioneConfronto1xAvvisi(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, func(mux *http.ServeMux, authenticate func(http.Handler) http.Handler) {
		announcementsapi.Register(mux, announcementsapi.Deps{Authenticate: authenticate})
	}, seedAvvisi)
	node := confronto.StartNode1x(t, seedAvvisi)

	spenta, accesa := false, true
	lungo := strings.Repeat("x", 201)
	emoji := strings.Repeat("🎵", 150) // 150 caratteri, 300 unità UTF-16
	passi := []passo{
		// Feed personale
		caso("feed anonimo", "GET", "/api/announcements", "", nil),
		caso("feed studente", "GET", "/api/announcements", "studente", nil),
		caso("feed docente", "GET", "/api/announcements", "docente", nil),
		caso("feed admin", "GET", "/api/announcements/", "admin", nil),
		caso("feed admin in attesa", "GET", "/api/announcements", "pending", nil),
		caso("feed limit 1", "GET", "/api/announcements?limit=1", "admin", nil),
		caso("feed limit non numerico", "GET", "/api/announcements?limit=abc", "admin", nil),
		caso("feed limit decimale", "GET", "/api/announcements?limit=2.9", "docente", nil),
		caso("feed limit negativo", "GET", "/api/announcements?limit=-4", "docente", nil),
		// Lista admin
		caso("lista anonimo", "GET", "/api/admin/announcements", "", nil),
		caso("lista studente", "GET", "/api/admin/announcements", "studente", nil),
		caso("lista docente", "GET", "/api/admin/announcements", "docente", nil),
		caso("lista admin in attesa", "GET", "/api/admin/announcements", "pending", nil),
		caso("lista admin", "GET", "/api/admin/announcements", "admin", nil),
		caso("lista attivi", "GET", "/api/admin/announcements?isActive=true", "admin", nil),
		caso("lista spenti", "GET", "/api/admin/announcements?isActive=false", "admin", nil),
		caso("lista filtro strano", "GET", "/api/admin/announcements?isActive=1", "admin", nil),
		// Creazione
		caso("crea studente", "POST", "/api/admin/announcements", "studente", map[string]any{"title": "x", "body": "y"}),
		caso("crea vuoto", "POST", "/api/admin/announcements", "admin", map[string]any{}),
		caso("crea null", "POST", "/api/admin/announcements", "admin", map[string]any{"title": nil, "body": ""}),
		caso("crea solo spazi", "POST", "/api/admin/announcements", "admin", map[string]any{"title": "   ", "body": "  "}),
		caso("crea titolo lungo", "POST", "/api/admin/announcements", "admin", map[string]any{"title": lungo, "body": "b"}),
		caso("crea titolo emoji", "POST", "/api/admin/announcements", "admin", map[string]any{"title": emoji, "body": "b"}),
		caso("crea scadenza prima", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "T", "body": "B", "publishedAt": "2026-03-02T10:00:00Z", "expiresAt": "2026-03-01T10:00:00Z"}),
		caso("crea corso inesistente", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "T", "body": "B", "audience": map[string]any{"kind": "course", "value": 99}}),
		caso("crea corso cancellato", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "T", "body": "B", "audience": map[string]any{"kind": "course", "value": "2"}}),
		caso("crea edificio cancellato", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "T", "body": "B", "audience": map[string]any{"kind": "building", "value": 2}}),
		caso("crea per tutti con mail", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "  Concerto <b>  ", "body": "  Sabato & domenica\nin aula magna ", "sendEmail": true,
			"publishedAt": "2026-03-01T09:30:00.123Z", "expiresAt": "2099-06-30T22:00:00Z", "isPinned": true}), // 11
		caso("crea per corso con mail", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "Pianisti", "body": "Prova", "sendEmail": 1, "publishedAt": "2026-03-01",
			"audience": map[string]any{"kind": "course", "value": 1}}), // 12
		caso("crea per edificio con mail", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "Ascensore", "body": "Guasto", "sendEmail": true, "publishedAt": 1767225600000,
			"audience": map[string]any{"kind": "building", "value": "1"}}), // 13
		caso("crea futuro con mail", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "Poi", "body": "Dopo", "sendEmail": true, "publishedAt": "2099-01-01T00:00:00Z"}), // 14
		caso("crea spento con mail", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": "Off", "body": "No", "sendEmail": true, "isActive": false, "isPinned": "true",
			"publishedAt": "2026-02-01T00:00:00Z", "audience": map[string]any{"kind": "role", "value": "docente"}}), // 15
		caso("crea data non valida", "POST", "/api/admin/announcements", "admin", map[string]any{"title": "T", "body": "B", "publishedAt": "domani"}),
		caso("crea titolo array", "POST", "/api/admin/announcements", "admin", map[string]any{"title": []string{"a", "b"}, "body": "B"}),
		caso("crea numeri", "POST", "/api/admin/announcements", "admin", map[string]any{
			"title": 42, "body": true, "publishedAt": "2026-02-02T00:00:00Z", "audience": "all"}), // 16
		// Modifica
		caso("modifica studente", "PUT", "/api/admin/announcements/2", "studente", map[string]any{"title": "x"}),
		caso("modifica inesistente", "PUT", "/api/admin/announcements/999", "admin", map[string]any{"title": "x"}),
		caso("modifica cancellato", "PUT", "/api/admin/announcements/9", "admin", map[string]any{"title": "x"}),
		caso("modifica senza cambi", "PUT", "/api/admin/announcements/2", "admin", map[string]any{}),
		caso("modifica titolo", "PUT", "/api/admin/announcements/2", "admin", map[string]any{"title": " Nuovo ", "body": nil, "isPinned": true}),
		caso("modifica titolo numero", "PUT", "/api/admin/announcements/2", "admin", map[string]any{"title": 5}),
		caso("modifica id non numerico", "PUT", "/api/admin/announcements/abc", "admin", map[string]any{"title": "x"}),
		caso("modifica titolo vuoto", "PUT", "/api/admin/announcements/2", "admin", map[string]any{"title": ""}),
		caso("modifica scadenza prima", "PUT", "/api/admin/announcements/2", "admin", map[string]any{"expiresAt": "2025-01-01T00:00:00Z"}),
		caso("modifica toglie scadenza", "PUT", "/api/admin/announcements/2", "admin", map[string]any{"expiresAt": ""}),
		caso("modifica audience edificio", "PUT", "/api/admin/announcements/3", "admin", map[string]any{"audience": map[string]any{"kind": "building", "value": 1}, "isActive": false}),
		caso("modifica audience inesistente", "PUT", "/api/admin/announcements/3", "admin", map[string]any{"audience": map[string]any{"kind": "building", "value": 50}}),
		caso("modifica audience rotta", "PUT", "/api/admin/announcements/10", "admin", map[string]any{"publishedAt": "2026-01-11T08:00:00+01:00"}),
		// Reinvio
		caso("reinvio studente", "POST", "/api/admin/announcements/1/resend", "studente", nil),
		caso("reinvio inesistente", "POST", "/api/admin/announcements/999/resend", "admin", nil),
		caso("reinvio già inviato", "POST", "/api/admin/announcements/11/resend", "admin", nil),
		caso("reinvio a tutti", "POST", "/api/admin/announcements/1/resend", "admin", nil),
		{c: confronto.Case{"reinvio ai docenti con modello e bounce", "POST", "/api/admin/announcements/2/resend", "admin", nil},
			sql: `UPDATE users SET "emailBouncedAt" = '2026-01-01' WHERE id = 5;
			INSERT INTO mail_templates (id, kind, subject, "bodyHtml", "isEnabled", "createdAt", "updatedAt") VALUES
			(1, 'announcement_published', '{{announcement.title}} per {{user.lastName}}',
			 '<p>{{announcement.body}} · {{announcement.publishedAtLong}} · {{announcement.expiresAtLong}} · {{institute.copyright}} · {{now.date}}</p>',
			 true, '2026-01-01', '2026-01-01')`},
		caso("reinvio spento", "POST", "/api/admin/announcements/8/resend", "admin", nil),
		caso("reinvio futuro", "POST", "/api/admin/announcements/7/resend", "admin", nil),
		caso("reinvio edificio", "POST", "/api/admin/announcements/5/resend", "admin", nil),
		caso("reinvio corso", "POST", "/api/admin/announcements/4/resend", "admin", nil),
		{c: confronto.Case{"reinvio con posta spenta", "POST", "/api/admin/announcements/16/resend", "admin", nil}, mail: &spenta},
		{c: confronto.Case{"reinvio senza destinatari", "POST", "/api/admin/announcements/16/resend", "admin", nil},
			mail: &accesa, sql: `UPDATE users SET "emailNotifications" = false`},
		// Cancellazione
		caso("cancella studente", "DELETE", "/api/admin/announcements/6", "studente", nil),
		caso("cancella inesistente", "DELETE", "/api/admin/announcements/999", "admin", nil),
		caso("cancella", "DELETE", "/api/admin/announcements/6", "admin", nil),
		caso("cancella di nuovo", "DELETE", "/api/admin/announcements/6", "admin", nil),
		caso("cancella definitivamente", "DELETE", "/api/admin/announcements/7?force=true", "admin", nil),
		caso("lista finale", "GET", "/api/admin/announcements", "admin", nil),
		caso("feed finale", "GET", "/api/announcements", "studente", nil),
	}
	volute := map[string]confronto.Voluta{
		"crea data non valida":     {Reason: "data non valida: 400 invece del 500 di PostgreSQL", GoStatus: 400},
		"crea titolo array":        {Reason: "titolo array: 400 invece del 500 di .trim()", GoStatus: 400},
		"modifica titolo numero":   {Reason: "titolo non stringa: 400 invece del 500 di .trim()", GoStatus: 400},
		"modifica id non numerico": {Reason: "id non numerico: 404 invece del 500 del cast", GoStatus: 404},
	}

	ctx := context.Background()
	for _, p := range passi {
		if p.mail != nil {
			res := node.Do(t, "PUT", "/api/admin/mail-settings", "admin", map[string]any{"isEnabled": *p.mail})
			if res.Status != http.StatusOK {
				t.Fatalf("posta della 1.x: %d %s", res.Status, res.Body)
			}
			if _, err := goEnv.Pool.Exec(ctx, `UPDATE mail_settings SET "isEnabled" = $1`, *p.mail); err != nil {
				t.Fatal(err)
			}
		}
		if p.sql != "" {
			for _, exec := range []func(context.Context, string) error{
				func(ctx context.Context, q string) error { _, err := node.Pool.Exec(ctx, q); return err },
				func(ctx context.Context, q string) error { _, err := goEnv.Pool.Exec(ctx, q); return err },
			} {
				if err := exec(ctx, p.sql); err != nil {
					t.Fatal(err)
				}
			}
		}
		runCase(t, node, goEnv, p.c, volute)
	}
}

// runCase è confronto.Run per un caso, con il confronto del database
// ripetuto per qualche secondo: la 1.x accoda le mail di un avviso nuovo
// dopo la risposta (fire-and-forget).
func runCase(t *testing.T, node *confronto.Node1x, goEnv *confronto.GoEnv, c confronto.Case, volute map[string]confronto.Voluta) {
	t.Helper()
	t.Run(c.Name(), func(t *testing.T) {
		want := node.Do(t, c.Method(), c.Path(), c.Who(), c.Body())
		got := goEnv.Do(t, c.Method(), c.Path(), c.Who(), c.Body())
		if os.Getenv("CADENZA_CONFRONTO_DUMP") != "" {
			t.Logf("1.x %d %s\n2.0 %d %s", want.Status, want.Body, got.Status, got.Body)
		}
		if v, ok := volute[c.Name()]; ok {
			t.Logf("differenza voluta: %s (1.x %d %s)", v.Reason, want.Status, want.Body)
			if got.Status != v.GoStatus {
				t.Errorf("stato 2.0 %d, atteso %d\n%s", got.Status, v.GoStatus, got.Body)
			}
		} else {
			if got.Status != want.Status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %s\n2.0 %s", want.Status, got.Status, want.Body, got.Body)
			}
			w, g := confronto.NormalizeBody(t, "1.x", want.Body), confronto.NormalizeBody(t, "2.0", got.Body)
			if diffs := confronto.Diff("", w, g); len(diffs) > 0 {
				t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %s\n2.0 %s", len(diffs), strings.Join(diffs, "\n"), want.Body, got.Body)
			}
		}
		var diffs []string
		for range 30 {
			diffs = confronto.Diff("db", confronto.Snapshot(t, node.Pool, tabelleAvvisi), confronto.Snapshot(t, goEnv.Pool, tabelleAvvisi))
			if len(diffs) == 0 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if len(diffs) > 0 {
			t.Errorf("%d differenze nel database (1.x → 2.0):\n%s", len(diffs), strings.Join(diffs, "\n"))
		}
	})
}
