package publicapi_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/publicapi"
)

// seedPubblico: edifici con display acceso, spento e cancellato; aule
// prenotabili, chiuse e cancellate; prenotazioni intorno ad adesso (now() del
// seed), concerti con e senza scheda, avvisi per il kiosk. Gli istanti
// relativi ad adesso cambiano di qualche millisecondo fra i due database:
// il confronto li normalizza.
const seedPubblico = confronto.SeedUsers + `
INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "createdAt", "updatedAt", "deletedAt") VALUES
  (9, 'via@test.local', 'Ex', 'Docente', 'docente', 'approved', true, '2026-01-01', '2026-01-01', '2026-01-01'),
  (10, 'spazi@test.local', '  Anna  Maria ', '', 'docente', 'approved', true, '2026-01-01', '2026-01-01', NULL);
INSERT INTO buildings (id, "instituteId", name, code, floors, "displayEnabled", "displayIntervalSec", "displayConcertsDays",
  "displayConcertsCount", "displayViewMode", "displayAnnouncementsPinnedOnly", "displayBookingsEnabled", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Edificio A', 'A', '["Terra","Primo"]', true, 0, 400, 80, 'daily', true, false, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Biblioteca', NULL, '[]', true, 1000, 10, 3, 'weekly', false, true, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'Cancellato', NULL, '[]', true, 30, 30, 0, 'weekly', false, true, '2026-01-01', '2026-01-01', '2026-01-01'),
  (4, 1, 'Zeta', 'Z', '[]', false, 30, 30, 0, 'weekly', false, true, '2026-01-01', '2026-01-01', NULL);
INSERT INTO rooms (id, "buildingId", name, code, floor, capacity, type, "isBookable", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Aula 101', '101', 'Terra', 10, 'studio', true, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Sala concerti', NULL, 'Primo', 200, 'aula_concerti', true, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'Aula chiusa', NULL, 'Terra', 5, 'studio', false, '2026-01-01', '2026-01-01', NULL),
  (4, 2, 'Aula B', NULL, 'Terra', NULL, NULL, true, '2026-01-01', '2026-01-01', NULL),
  (5, 1, 'Aula persa', NULL, 'Terra', 5, 'studio', true, '2026-01-01', '2026-01-01', '2026-01-01'),
  (6, 3, 'Aula orfana', NULL, 'Terra', 5, 'studio', true, '2026-01-01', '2026-01-01', NULL),
  (7, 4, 'Aula Z', NULL, 'Terra', 5, 'sala_prove', true, '2026-01-01', '2026-01-01', NULL);
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, purpose, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 3, 1, now() - interval '30 minutes', now() + interval '30 minutes', 'lezione', 'confirmed', 'Teoria', '2026-01-01', '2026-01-01', NULL),
  (2, 2, 1, now() + interval '2 hours', now() + interval '3 hours', 'studio_individuale', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (3, 1, 4, now() - interval '2 hours', now() - interval '1 hour', 'prova', 'confirmed', '', '2026-01-01', '2026-01-01', NULL),
  (4, 5, 2, now() + interval '4 hours', now() + interval '5 hours', 'concerto', 'confirmed', 'Gala', '2026-01-01', '2026-01-01', NULL),
  (5, 2, 4, now() - interval '10 minutes', now() + interval '10 minutes', 'studio_individuale', 'cancelled', NULL, '2026-01-01', '2026-01-01', NULL),
  (6, 3, 2, now() + interval '10 days', now() + interval '10 days 2 hours', 'concerto', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (7, 3, 2, now() + interval '40 days', now() + interval '40 days 2 hours', 'concerto', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (8, 3, 2, now() - interval '3 days', now() - interval '3 days' + interval '1 hour', 'concerto', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (9, 3, 2, now() + interval '1 day', now() + interval '1 day 1 hour', 'concerto', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (10, 2, 5, now() - interval '10 minutes', now() + interval '10 minutes', 'studio_individuale', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (11, 9, 4, now() + interval '1 hour', now() + interval '90 minutes', 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (12, 10, 7, now() + interval '3 days', now() + interval '3 days 1 hour', 'lezione', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (13, 3, 6, now() + interval '20 days', now() + interval '20 days 1 hour', 'concerto', 'confirmed', NULL, '2026-01-01', '2026-01-01', NULL),
  (14, 3, 1, now() + interval '2 days', now() + interval '2 days 1 hour', 'altro', 'confirmed', NULL, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('bookings_id_seq', 14);
INSERT INTO concert_info (id, "bookingId", title, performers, program, "posterUrl", "eventType", description, language, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 4, 'Gala', 'Orchestra', '', NULL, NULL, '', NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 6, 'Masterclass', NULL, 'Bach', '/uploads/p.webp', 'masterclass', 'Con ospite', 'en', '2026-01-01', '2026-01-01', NULL),
  (3, 7, 'Lontano', NULL, NULL, NULL, NULL, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 8, 'Passato', NULL, NULL, NULL, NULL, NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (5, 9, 'Cancellata', NULL, NULL, NULL, NULL, NULL, NULL, '2026-01-01', '2026-01-01', '2026-01-01'),
  (6, 13, 'Orfano', NULL, NULL, NULL, NULL, NULL, NULL, '2026-01-01', '2026-01-01', NULL);
INSERT INTO announcements (id, title, body, "publishedAt", "expiresAt", audience, "isPinned", "isActive", "createdAt", "updatedAt") VALUES
  (1, 'Tutti', 'Uno', '2026-01-02', NULL, '{"kind":"all"}', true, true, '2026-01-01', '2026-01-01'),
  (2, 'Edificio 1', 'Due', '2026-01-03', '2099-01-01', '{"kind":"building","value":1}', false, true, '2026-01-01', '2026-01-01'),
  (3, 'Edificio 2', 'Tre', '2026-01-04', NULL, '{"kind":"building","value":"2"}', true, true, '2026-01-01', '2026-01-01'),
  (4, 'Docenti', 'Quattro', '2026-01-05', NULL, '{"kind":"role","value":"docente"}', false, true, '2026-01-01', '2026-01-01'),
  (5, 'Corso', 'Cinque', '2026-01-06', NULL, '{"kind":"course","value":1}', false, true, '2026-01-01', '2026-01-01'),
  (6, 'Rotto', 'Sei', '2026-01-07', NULL, '[1,2]', false, true, '2026-01-01', '2026-01-01'),
  (7, 'Futuro', 'Sette', '2099-01-07', NULL, '{"kind":"all"}', true, true, '2026-01-01', '2026-01-01'),
  (8, 'Spento', 'Otto', '2026-01-08', NULL, '{"kind":"all"}', true, false, '2026-01-01', '2026-01-01');
`

func TestIntegrazioneConfronto1xPubblico(t *testing.T) {
	if os.Getenv(confronto.Env) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", confronto.Env)
	}
	goEnv := confronto.NewGoEnv(t, func(mux *http.ServeMux, _ func(http.Handler) http.Handler) {
		publicapi.Register(mux, publicapi.Deps{})
	}, seedPubblico)
	node := confronto.StartNode1x(t, seedPubblico)

	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return time.Now().In(rome).AddDate(0, 0, n).Format("2006-01-02") }
	var casi []confronto.Case
	add := func(name, path, who string) { casi = append(casi, confronto.Case{name, "GET", path, who, nil}) }
	add("display-config", "/api/public/display-config", "")
	add("display-config con login", "/api/public/display-config", "admin")
	add("concerti", "/api/public/concerts", "")
	add("concerti 0 giorni", "/api/public/concerts?days=0", "")
	add("concerti giorni vuoti", "/api/public/concerts?days=", "")
	add("concerti giorni non numerici", "/api/public/concerts?days=abc", "studente")
	add("concerti 60 giorni", "/api/public/concerts?days=60", "")
	add("concerti 1,4 giorni", "/api/public/concerts?days=1.4", "")
	add("concerti 1,6 giorni", "/api/public/concerts?days=1.6", "")
	add("concerti giorni negativi", "/api/public/concerts?days=-5", "")
	add("concerti 1000 giorni", "/api/public/concerts?days=1000", "")
	add("concerti giorni ripetuti", "/api/public/concerts?days=5&days=6", "")
	add("agenda", "/api/public/agenda", "")
	add("agenda oggi", "/api/public/agenda?date="+day(0), "docente")
	add("agenda fra 3 giorni", "/api/public/agenda?date="+day(3), "")
	add("agenda data vuota", "/api/public/agenda?date=", "")
	add("agenda data non valida", "/api/public/agenda?date=domani", "")
	add("agenda 30 febbraio", "/api/public/agenda?date=2026-02-30", "")
	add("agenda data e ora locali", "/api/public/agenda?date=2026-03-01T23:30", "")
	add("agenda istante UTC", "/api/public/agenda?date=2026-03-01T23:30:00Z", "")
	add("agenda settimana", "/api/public/agenda?from="+day(-1)+"&to="+day(5), "")
	add("agenda 14 giorni", "/api/public/agenda?from="+day(0)+"&to="+day(14), "")
	add("agenda 15 giorni", "/api/public/agenda?from="+day(0)+"&to="+day(15), "")
	add("agenda solo from", "/api/public/agenda?from="+day(-2), "")
	add("agenda solo to", "/api/public/agenda?to="+day(2), "")
	add("agenda range non valido", "/api/public/agenda?from=ieri&to="+day(1), "")
	add("agenda range rovesciato", "/api/public/agenda?from="+day(3)+"&to="+day(1), "")
	add("statistiche", "/api/public/stats", "")
	add("avvisi", "/api/public/announcements", "")
	add("avvisi fissati", "/api/public/announcements?pinned=true", "")
	add("avvisi pinned 1", "/api/public/announcements?pinned=1", "")
	add("avvisi edificio 1", "/api/public/announcements?building=1", "")
	add("avvisi edificio 2 fissati", "/api/public/announcements?building=2&pinned=true", "")
	add("avvisi edificio non numerico", "/api/public/announcements?building=abc", "")
	add("avvisi limit 1", "/api/public/announcements?limit=1", "")
	add("avvisi limit 0", "/api/public/announcements?limit=0", "")
	add("avvisi limit negativo", "/api/public/announcements?limit=-3", "")
	add("avvisi limit alto", "/api/public/announcements?limit=100", "")
	add("avvisi limit con testo", "/api/public/announcements?limit=2abc", "")
	confronto.Run(t, node, goEnv, nil, nil, casi, nil, nil)

	// Cache-Control del kiosk.
	a := node.Do(t, "GET", "/api/public/announcements", "", nil)
	b := goEnv.Do(t, "GET", "/api/public/announcements", "", nil)
	if x, y := a.Header.Get("Cache-Control"), b.Header.Get("Cache-Control"); x != y || !strings.Contains(y, "max-age=60") {
		t.Errorf("Cache-Control: 1.x %q, 2.0 %q", x, y)
	}
}
