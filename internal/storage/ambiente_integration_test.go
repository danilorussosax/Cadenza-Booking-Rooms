package storage_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/bookingsextraapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/structureapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// seedImmagini è il seed comune ai test d'integrazione e al confronto con
// la 1.x: utenti e istituto di confronto.SeedUsers, edifici (uno
// cancellato), aule con e senza token e foto, strumenti, un concerto.
const seedImmagini = confronto.SeedUsers + `
UPDATE institutes SET "legalName" = 'Conservatorio Statale di Musica «Nino Rota»' WHERE id = 1;
INSERT INTO buildings (id, "instituteId", name, "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, 'Sede centrale', '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Palazzo / Est', '2026-01-01', '2026-01-01', NULL),
  (3, 1, 'Edificio chiuso', '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('buildings_id_seq', 10);
INSERT INTO rooms (id, "buildingId", name, code, floor, "qrToken", "photoUrl", "createdAt", "updatedAt", "deletedAt") VALUES
  (1, 1, '12', 'A12', 'Terra', '0123456789abcdef0123456789abcdef', NULL, '2026-01-01', '2026-01-01', NULL),
  (2, 1, 'Sala concerti', NULL, 'Primo', NULL, '/storage/room-2-1.webp', '2026-01-01', '2026-01-01', NULL),
  (3, 2, '12', 'B12', 'Terra', 'corto', NULL, '2026-01-01', '2026-01-01', NULL),
  (4, 2, '12', 'B12', 'Terra', NULL, NULL, '2026-01-01', '2026-01-01', NULL),
  (5, 3, 'Orfana', NULL, 'Terra', 'fedcba9876543210fedcba9876543210', NULL, '2026-01-01', '2026-01-01', NULL),
  (6, 1, 'Cancellata', NULL, 'Terra', NULL, NULL, '2026-01-01', '2026-01-01', '2026-01-01');
SELECT setval('rooms_id_seq', 10);
INSERT INTO instruments (id, name, "photoUrl", "createdAt", "updatedAt") VALUES
  (1, 'Violino', NULL, '2026-01-01', '2026-01-01'),
  (2, 'Viola', '/storage/instrument-2-1.webp', '2026-01-01', '2026-01-01');
SELECT setval('instruments_id_seq', 10);
INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", type, status, origin, "createdAt", "updatedAt") VALUES
  (7, 3, 2, '2026-03-01 18:00Z', '2026-03-01 20:00Z', 'concerto', 'confirmed', 'manual', '2026-01-01', '2026-01-01'),
  (8, 2, 1, '2026-03-02 10:00Z', '2026-03-02 11:00Z', 'studio_individuale', 'confirmed', 'manual', '2026-01-01', '2026-01-01');
SELECT setval('bookings_id_seq', 100);
INSERT INTO concert_info (id, "bookingId", title, "posterUrl", "createdAt", "updatedAt") VALUES
  (1, 7, 'Concerto di primavera', '/storage/concert-7-1.webp', '2026-01-01', '2026-01-01');
SELECT setval('concert_info_id_seq', 10);
`

// fileSeed sono i file a cui puntano gli URL del seed (formato della 1.x).
var fileSeed = []string{"room-2-1.webp", "instrument-2-1.webp", "concert-7-1.webp"}

// Istituti dei test.
const (
	tenantIDA = "00000000-0000-4000-8000-0000000000a1"
	tenantIDB = "00000000-0000-4000-8000-0000000000b2"
)

// istituto è un istituto della 2.0 sotto test: il suo database e il suo
// server (host diverso, stesso archivio dei file).
type istituto struct {
	id   string
	pool *pgxpool.Pool
	srv  *httptest.Server
}

// ambiente è la 2.0 con l'archivio vero: le rotte dei quattro pacchetti con
// immagini più /storage, due istituti sullo stesso FS.
type ambiente struct {
	fs     *storage.FS
	files  *storage.Files
	tokens map[string]string
	a, b   *istituto
}

func nuovoAmbiente(t *testing.T, seedA, seedB string) *ambiente {
	t.Helper()
	fs, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e := &ambiente{fs: fs, files: storage.NewFiles(fs, storage.Options{}), tokens: map[string]string{}}
	signer, err := auth.NewTokens([]byte(confronto.JWTSecret), time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	for who, u := range confronto.Users {
		if e.tokens[who], err = signer.Sign(u); err != nil {
			t.Fatal(err)
		}
	}
	e.a = e.nuovoIstituto(t, tenantIDA, seedA)
	e.b = e.nuovoIstituto(t, tenantIDB, seedB)
	return e
}

func (e *ambiente) nuovoIstituto(t *testing.T, id, seed string) *istituto {
	t.Helper()
	pool := testpg.TenantDB(t)
	if _, err := pool.Exec(context.Background(), seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	tn, err := tenancy.New(tenancy.Spec{ID: id, Slug: "ist-" + id[len(id)-2:], Status: tenancy.StatusActive, Modules: tenancy.EntitlementKeys()})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := auth.New(auth.Config{Secret: []byte(confronto.JWTSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	authn := svc.Authenticate(authstore.Store{})
	life, err := lifecycle.New(lifecycle.Config{Validator: validate.New()})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	authapi.Register(mux, authapi.Deps{Auth: svc, RequireAuth: authn, Config: authapi.Config{BcryptCost: 4}, Photos: authapi.NewPhotoStore(e.files)})
	structureapi.Register(mux, structureapi.Deps{Authenticate: authn, Files: e.files})
	loansapi.Register(mux, loansapi.Deps{Authenticate: authn, Loans: loan.New(loan.Config{}), Photos: loansapi.NewPhotoStore(e.files)})
	bookingsextraapi.Register(mux, bookingsextraapi.Deps{Authenticate: authn, Lifecycle: life, Posters: bookingsextraapi.NewPosterStore(e.files, nil)})
	mux.Handle(storage.ServePattern, e.files.Handler())
	handler := apierror.JSONFallback(mux)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		ctx := tenancy.NewContext(reqctx.WithTenantDB(r.Context(), conn), tn)
		handler.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(srv.Close)
	ist := &istituto{id: id, pool: pool, srv: srv}
	for _, name := range fileSeed {
		if err := e.fs.Put(context.Background(), id, name, []byte("vecchio file "+name)); err != nil {
			t.Fatal(err)
		}
	}
	return ist
}

// do fa una richiesta all'istituto ist come who ("" = anonimo).
func (e *ambiente) do(t *testing.T, ist *istituto, method, path, who string, body any) confronto.Response {
	t.Helper()
	return confronto.DoRequest(t, ist.srv.Client(), ist.srv.URL, method, path, e.tokens[who], body)
}

// exists dice se il file name c'è nello spazio dell'istituto ist.
func (e *ambiente) exists(t *testing.T, ist *istituto, name string) bool {
	t.Helper()
	obj, err := e.fs.Open(context.Background(), ist.id, name)
	if err != nil {
		return false
	}
	_ = obj.Body.Close()
	return true
}

// multipartFile è un corpo multipart con il campo "file".
func multipartFile(t *testing.T, contentType, filename string, data []byte) confronto.Raw {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	h.Set("Content-Type", contentType)
	w, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(data)
	_ = mw.Close()
	return confronto.Raw{ContentType: mw.FormDataContentType(), Data: buf.Bytes()}
}

// immaginePNG e immagineJPEG sono immagini di prova a tinta unita con una
// banda diagonale (non tutte uguali, così la compressione è realistica).
func immaginePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, prova(w, h)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func immagineJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, prova(w, h), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func prova(w, h int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{30, 90, 160, 255}
			if (x+y)%97 < 20 {
				c = color.RGBA{240, 200, 40, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}
