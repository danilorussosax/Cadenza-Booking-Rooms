package loansapi_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit/confronto"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/loansapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/loan"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// TestIntegrazioneRichiesteConcorrenti: 12 richieste parallele sullo stesso
// strumento e periodo, da 12 studenti diversi → un solo prestito, gli
// altri 409 LOAN_CONFLICT (o TOO_MUCH_CONTENTION a retry esauriti), una
// sola mail.
func TestIntegrazioneRichiesteConcorrenti(t *testing.T) {
	g := newGiorni()
	var extra strings.Builder
	for i := 11; i <= 22; i++ {
		fmt.Fprintf(&extra, `INSERT INTO users (id, email, "firstName", "lastName", role, status, "isActive", "courseId", "createdAt", "updatedAt")
		  VALUES (%d, 'stu%d@test.local', 'Stu', '%d', 'studente', 'approved', true, 1, now(), now());`, i, i, i)
	}
	srv := newGoServer(t, newSeededDB(t, seedSQL(g)+extra.String()), nil)
	body := map[string]any{"instrumentId": 9, "fromDate": g.d(4), "toDate": g.d(6)}

	statuses := make([]int, 12)
	codes := make([]string, 12)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, err := srv.auth.Sign(auth.User{ID: int64(11 + i)})
			if err != nil {
				t.Error(err)
				return
			}
			<-start
			res := confronto.DoRequest(t, srv.srv.Client(), srv.srv.URL, "POST", "/api/loans", tok, body)
			statuses[i] = res.Status
			codes[i] = string(res.Body)
		}()
	}
	close(start)
	wg.Wait()
	created := 0
	for i, st := range statuses {
		switch {
		case st == http.StatusCreated:
			created++
		case st == http.StatusConflict && (strings.Contains(codes[i], "LOAN_CONFLICT") || strings.Contains(codes[i], "TOO_MUCH_CONTENTION")):
		default:
			t.Errorf("richiesta %d: stato %d %s", i, st, codes[i])
		}
	}
	if created != 1 {
		t.Errorf("prestiti creati: %d, atteso 1 (%v)", created, statuses)
	}
	if n := count(t, srv.pool, `SELECT count(*)::int FROM instrument_loans WHERE "instrumentId" = 9`); n != 1 {
		t.Errorf("righe di instrument_loans per lo strumento 9: %d", n)
	}
	if n := count(t, srv.pool, `SELECT count(*)::int FROM mail_outbox WHERE kind = 'loan_requested'`); n != 1 {
		t.Errorf("mail loan_requested: %d", n)
	}
}

// TestIntegrazioneTransizioniConcorrenti: 8 approvazioni e 8 rifiuti
// paralleli della stessa richiesta → una sola transizione, una sola mail.
func TestIntegrazioneTransizioniConcorrenti(t *testing.T) {
	srv := newGoServer(t, newSeededDB(t, seedSQL(newGiorni())), nil)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	start := make(chan struct{})
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			action := "approve"
			if i%2 == 1 {
				action = "reject"
			}
			<-start
			res := srv.do(t, "POST", "/api/loans/2/"+action, "admin", nil)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case res.Status == http.StatusOK:
				ok++
			case res.Status == http.StatusBadRequest && strings.Contains(string(res.Body), "LOAN_INVALID_STATE"):
			default:
				t.Errorf("%s: %d %s", action, res.Status, res.Body)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok != 1 {
		t.Errorf("transizioni riuscite: %d, attesa 1", ok)
	}
	if n := count(t, srv.pool, `SELECT count(*)::int FROM mail_outbox WHERE "idempotencyKey" LIKE 'loan:2:%'`); n != 1 {
		t.Errorf("mail del prestito 2: %d", n)
	}
}

// TestIntegrazioneMailPreferenze: chi ha disattivato le email non riceve
// le mail del prestito (la 1.x le manda comunque: vedi loan.Mailer).
func TestIntegrazioneMailPreferenze(t *testing.T) {
	g := newGiorni()
	srv := newGoServer(t, newSeededDB(t, seedSQL(g)), nil)
	out := srv.json(t, "POST", "/api/loans", "muto", map[string]any{"instrumentId": 8, "fromDate": g.d(40), "toDate": g.d(41)}, http.StatusCreated)
	id := out["loan"].(map[string]any)["id"].(float64)
	srv.json(t, "POST", fmt.Sprintf("/api/loans/%.0f/approve", id), "admin", nil, http.StatusOK)
	if n := count(t, srv.pool, `SELECT count(*)::int FROM mail_outbox WHERE "to" = 'muto@test.local'`); n != 0 {
		t.Errorf("mail a chi ha disattivato le notifiche: %d", n)
	}
	// Lo studente con le notifiche attive la riceve, con il replyTo della
	// configurazione SMTP.
	srv.json(t, "POST", "/api/loans/2/reject", "admin", nil, http.StatusOK)
	var subject, replyTo string
	if err := srv.pool.QueryRow(context.Background(),
		`SELECT subject, "replyTo" FROM mail_outbox WHERE "idempotencyKey" = 'loan:2:loan_rejected'`).Scan(&subject, &replyTo); err != nil {
		t.Fatal(err)
	}
	if subject != "Prestito non approvato · Conservatorio" || replyTo != "segreteria@example.it" {
		t.Errorf("mail: %q %q", subject, replyTo)
	}
}

// notifierGuasto fallisce sempre: la transizione resta valida (mail
// best-effort come nella 1.x) e il savepoint non lascia righe.
type notifierGuasto struct{}

func (notifierGuasto) LoanEmail(ctx context.Context, db tenantdb.DBTX, id int32, kind string) error {
	if _, err := db.Exec(ctx, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", priority, status, attempts, "maxAttempts", "nextAttemptAt", "createdAt", "updatedAt")
		VALUES (gen_random_uuid(), 'x', 'x', 'x', 'x', 5, 'pending', 0, 5, now(), now(), now())`); err != nil {
		return err
	}
	return errors.New("smtp guasto")
}

func TestIntegrazioneMailGuasta(t *testing.T) {
	g := newGiorni()
	pool := newSeededDB(t, seedSQL(g))
	svc := loan.New(loan.Config{Notifier: notifierGuasto{}, Location: rome})
	id, err := svc.Request(context.Background(), pool, loan.RequestInput{
		User: auth.User{ID: 1, Role: auth.RoleAdmin, Status: auth.StatusApproved}, InstrumentID: 9, From: g.d(1), To: g.d(2),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Approve(context.Background(), pool, id, auth.User{ID: 1, Role: auth.RoleAdmin, Status: auth.StatusApproved}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `SELECT count(*)::int FROM instrument_loans WHERE id = $1 AND status = 'active'`, id); n != 1 {
		t.Errorf("prestito non approvato")
	}
	if n := mailCount(t, pool); n != 0 {
		t.Errorf("righe di mail_outbox rimaste dal savepoint: %d", n)
	}
}

// TestIntegrazionePDF: il modulo è un PDF con i testi della 1.x.
func TestIntegrazionePDF(t *testing.T) {
	srv := newGoServer(t, newSeededDB(t, seedSQL(newGiorni())), nil)
	for _, c := range []struct{ path, title, who string }{
		{"/api/loans/1/pdf", "Modulo di consegna in prestito", "studente"},
		{"/api/loans/4/pdf?kind=return", "Modulo di restituzione strumento", "admin"},
	} {
		res := srv.do(t, "GET", c.path, c.who, nil)
		if res.Status != http.StatusOK || res.Header.Get("Content-Type") != "application/pdf" {
			t.Fatalf("%s: %d %s", c.path, res.Status, res.Header.Get("Content-Type"))
		}
		for _, want := range []string{"%PDF-1.4", c.title, "Violino 4/4", "Monopoli", "%%EOF"} {
			if !bytes.Contains(res.Body, []byte(want)) {
				t.Errorf("%s: manca %q", c.path, want)
			}
		}
	}
}

// fotoFinte è un PhotoStore in memoria.
type fotoFinte struct {
	mu      sync.Mutex
	removed []string
}

func (f *fotoFinte) Replace(_ context.Context, old string, data []byte, id int32) (string, error) {
	if !bytes.HasPrefix(data, []byte("\x89PNG")) {
		return "", loansapi.ErrImageFormat
	}
	if old != "" {
		_ = f.Remove(context.Background(), old)
	}
	return fmt.Sprintf("/storage/instrument-%d.webp", id), nil
}

func (f *fotoFinte) Remove(_ context.Context, url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, url)
	return nil
}

func multipartPhoto(t *testing.T, contentType string, data []byte) confronto.Raw {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="foto.png"`)
	h.Set("Content-Type", contentType)
	w, err := mw.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write(data)
	_ = mw.Close()
	return confronto.Raw{ContentType: mw.FormDataContentType(), Data: buf.Bytes()}
}

// TestIntegrazioneFoto: senza PhotoStore le rotte non esistono; con un
// PhotoStore caricamento, formato non valido e rimozione.
func TestIntegrazioneFoto(t *testing.T) {
	pool := newSeededDB(t, seedSQL(newGiorni()))
	senza := newGoServer(t, pool, nil)
	if res := senza.do(t, "POST", "/api/instruments/1/photo", "admin", multipartPhoto(t, "image/png", []byte("\x89PNG"))); res.Status != http.StatusNotFound {
		t.Errorf("senza PhotoStore: %d", res.Status)
	}

	store := &fotoFinte{}
	srv := newGoServer(t, pool, func(d *loansapi.Deps) { d.Photos = store })
	if res := srv.do(t, "POST", "/api/instruments/1/photo", "studente", multipartPhoto(t, "image/png", []byte("\x89PNG"))); res.Status != http.StatusForbidden {
		t.Errorf("studente: %d", res.Status)
	}
	if res := srv.do(t, "POST", "/api/instruments/1/photo", "admin", multipartPhoto(t, "text/plain", []byte("x"))); res.Status != http.StatusBadRequest {
		t.Errorf("formato non ammesso: %d %s", res.Status, res.Body)
	}
	if res := srv.do(t, "POST", "/api/instruments/1/photo", "admin", multipartPhoto(t, "image/png", []byte("GIF"))); res.Status != http.StatusBadRequest ||
		!strings.Contains(string(res.Body), "FILE_FORMAT_UNSUPPORTED") {
		t.Errorf("immagine non valida: %d %s", res.Status, res.Body)
	}
	if res := srv.do(t, "POST", "/api/instruments/999/photo", "admin", multipartPhoto(t, "image/png", []byte("\x89PNG"))); res.Status != http.StatusNotFound {
		t.Errorf("strumento inesistente: %d", res.Status)
	}
	out := srv.json(t, "POST", "/api/instruments/1/photo", "admin", multipartPhoto(t, "image/png", []byte("\x89PNG")), http.StatusOK)
	if out["photoUrl"] != "/storage/instrument-1.webp" {
		t.Errorf("photoUrl: %v", out["photoUrl"])
	}
	out = srv.json(t, "DELETE", "/api/instruments/1/photo", "admin", nil, http.StatusOK)
	if out["instrument"].(map[string]any)["photoUrl"] != nil {
		t.Errorf("foto non rimossa: %v", out)
	}
	if len(store.removed) != 1 || store.removed[0] != "/storage/instrument-1.webp" {
		t.Errorf("file rimossi: %v", store.removed)
	}
}

// TestIntegrazioneModuloSpento: senza login e con login la guardia
// risponde prima di tutto.
func TestIntegrazioneModuloSpento(t *testing.T) {
	srv := newGoServer(t, newSeededDB(t, seedSQL(newGiorni())+`UPDATE institutes SET "moduleInstrumentLoansEnabled" = false;`), nil)
	for _, who := range []string{"", "admin"} {
		out := srv.json(t, "GET", "/api/loans/mine", who, nil, http.StatusNotFound)
		if out["code"] != "MODULE_DISABLED" || out["module"] != "instrumentLoans" {
			t.Errorf("%q: %v", who, out)
		}
	}
}
