package bookingsextraapi_test

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/announcementsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsextraapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsreadapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingtemplatesapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/icalapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/publicapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/waitlistapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
)

// Check-in concorrenti sulla stessa prenotazione: uno solo passa, gli altri
// ricevono 409 ALREADY_CHECKED_IN, e checkedInAt è scritto una volta.
func TestIntegrazioneCheckInConcorrente(t *testing.T) {
	g := newGoServer(t, seedSQL(newFixture()))
	const n = 12
	statuses := make([]int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := confronto.DoRequest(t, g.srv.Client(), g.srv.URL, "POST", "/api/bookings/1/checkin", "studente", map[string]any{"qrToken": "qr-101"})
			statuses[i] = res.Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range statuses {
		switch s {
		case http.StatusOK:
			ok++
		case http.StatusConflict:
		default:
			t.Errorf("stato inatteso %d", s)
		}
	}
	if ok != 1 {
		t.Fatalf("check-in riusciti %d su %d (stati %v)", ok, n, statuses)
	}
	var count int
	if err := g.pool.QueryRow(context.Background(), `SELECT count(*) FROM bookings WHERE id = 1 AND "checkedInAt" IS NOT NULL`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("checkedInAt: %d %v", count, err)
	}
}

// Le rotte dei concerti sono montate come {id}/{sub}: un {sub} diverso è una
// rotta sconosciuta (404 JSON, senza autenticazione).
func TestIntegrazioneRotteSconosciute(t *testing.T) {
	g := newGoServer(t, seedSQL(newFixture()))
	for _, p := range []string{"/api/bookings/7/concerto", "/api/bookings/7/poster"} {
		body := g.json(t, "GET", p, "", nil, http.StatusNotFound)
		if body["code"] != "NOT_FOUND" {
			t.Errorf("%s: %v", p, body)
		}
	}
	// Senza PosterStore il caricamento della locandina non è montato: resta
	// la DELETE sullo stesso percorso, quindi 405.
	g.json(t, "POST", "/api/bookings/7/concert/poster", "docente", nil, http.StatusMethodNotAllowed)
}

// Le rotte del pacchetto convivono con quelle delle altre prenotazioni sullo
// stesso mux senza conflitti di pattern.
func TestRegisterInsiemeAlleAltre(t *testing.T) {
	mux := http.NewServeMux()
	noop := func(h http.Handler) http.Handler { return h }
	life, err := lifecycle.New(lifecycle.Config{Validator: validate.New()})
	if err != nil {
		t.Fatal(err)
	}
	bookingsreadapi.Register(mux, bookingsreadapi.Deps{Authenticate: noop})
	bookingsapi.Register(mux, bookingsapi.Deps{Authenticate: noop, Lifecycle: life})
	bookingsextraapi.Register(mux, bookingsextraapi.Deps{Authenticate: noop, Lifecycle: life, Posters: &fakePosters{}})
	bookingtemplatesapi.Register(mux, bookingtemplatesapi.Deps{Authenticate: noop, Lifecycle: life})
	waitlistapi.Register(mux, waitlistapi.Deps{Authenticate: noop, Lifecycle: life, Validator: validate.New()})
	tokens, err := auth.NewTokens([]byte(confronto.JWTSecret), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	icalapi.Register(mux, icalapi.Deps{Tokens: tokens})
	publicapi.Register(mux, publicapi.Deps{})
	announcementsapi.Register(mux, announcementsapi.Deps{Authenticate: noop})
	for path, want := range map[string]string{
		"/api/bookings/availability/3": "GET /api/bookings/availability/{roomId}",
		"/api/bookings/7/concert":      "GET /api/bookings/{id}/{sub}",
		"/api/bookings/pending":        "GET /api/bookings/pending",
		"/api/bookings/7":              "GET /api/bookings/{id}",
		"/api/bookings/templates":      "GET /api/bookings/templates",
		"/api/bookings/waitlist/me":    "GET /api/bookings/waitlist/me",
		"/api/bookings/ical":           "GET /api/bookings/ical",
	} {
		req, _ := http.NewRequest("GET", path, nil)
		if _, pattern := mux.Handler(req); pattern != want {
			t.Errorf("%s → %q, atteso %q", path, pattern, want)
		}
	}
}

// fakePosters è un archivio delle locandine in memoria.
type fakePosters struct {
	mu      sync.Mutex
	removed []string
}

var errFormato = errors.New("formato non valido")

func (f *fakePosters) Replace(_ context.Context, old *string, data []byte, id int64) (string, error) {
	if string(data) == "non-immagine" {
		return "", errFormato
	}
	f.Remove(context.Background(), old)
	return "/storage/poster-nuova.webp", nil
}

func (f *fakePosters) Remove(_ context.Context, url *string) {
	if url == nil {
		return
	}
	f.mu.Lock()
	f.removed = append(f.removed, *url)
	f.mu.Unlock()
}

func (f *fakePosters) IsFormatError(err error) bool { return errors.Is(err, errFormato) }
func (f *fakePosters) MaxBytes() int64              { return 1 << 10 }

func multipartFile(t *testing.T, contentType string, data []byte) confronto.Raw {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="locandina.png"`)
	h.Set("Content-Type", contentType)
	part, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	return confronto.Raw{ContentType: mw.FormDataContentType(), Data: buf.Bytes()}
}

func TestIntegrazioneLocandina(t *testing.T) {
	posters := &fakePosters{}
	g := newGoServer(t, seedSQL(newFixture()), func(d *bookingsextraapi.Deps) { d.Posters = posters })
	png := multipartFile(t, "image/png", []byte("png"))

	g.json(t, "POST", "/api/bookings/7/concert/poster", "studente", png, http.StatusForbidden)
	g.json(t, "POST", "/api/bookings/8/concert/poster", "studente", png, http.StatusBadRequest) // senza scheda
	g.json(t, "POST", "/api/bookings/7/concert/poster", "docente", multipartFile(t, "image/gif", []byte("gif")), http.StatusBadRequest)
	g.json(t, "POST", "/api/bookings/7/concert/poster", "docente", multipartFile(t, "image/png", bytes.Repeat([]byte("x"), 2048)), http.StatusRequestEntityTooLarge)
	if b := g.json(t, "POST", "/api/bookings/7/concert/poster", "docente", multipartFile(t, "image/png", []byte("non-immagine")), http.StatusBadRequest); b["code"] != "FILE_FORMAT_UNSUPPORTED" {
		t.Fatalf("formato: %v", b)
	}
	b := g.json(t, "POST", "/api/bookings/7/concert/poster", "docente", png, http.StatusOK)
	if b["posterUrl"] != "/storage/poster-nuova.webp" {
		t.Fatalf("caricamento: %v", b)
	}
	g.json(t, "DELETE", "/api/bookings/7/concert", "docente", nil, http.StatusOK)
	posters.mu.Lock()
	defer posters.mu.Unlock()
	if len(posters.removed) != 2 || posters.removed[0] != "/storage/poster-7-1.webp" || posters.removed[1] != "/storage/poster-nuova.webp" {
		t.Fatalf("file rimossi: %v", posters.removed)
	}
}
