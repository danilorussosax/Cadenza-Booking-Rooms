// Package analyticsapi espone le statistiche di utilizzo degli admin con
// le stesse risposte della 1.x (backend/routes/analytics.js,
// services/analyticsMetrics.js e services/analyticsPdf.js):
//
//	GET /api/admin/analytics             heatmap 7×24, top 10 aule e utenti,
//	                                     no-show rate, trend di 8 settimane
//	GET /api/admin/analytics/export.csv  prenotazioni del periodo in CSV
//	GET /api/admin/analytics/export.pdf  report PDF del periodo
//
// Tutte richiedono un admin approvato (configkit.Routes.Admin). Periodo:
// ?dateFrom&dateTo, di default gli ultimi 30 giorni, al massimo 366 giorni
// (vedi parseRange). Le query, sul database dell'istituto della richiesta,
// sono in queries/tenant/analytics.sql; giorni, ore e settimane sono nel
// fuso dell'istituto (tenant), come INSTITUTION_TZ nella 1.x.
//
// Differenze volute rispetto alla 1.x:
//
//   - il nome del file scaricato (analytics-AAAAMMGG-AAAAMMGG) e le date
//     dell'intestazione del PDF sono nel fuso dell'istituto: la 1.x usa il
//     fuso del processo Node, e su un server in UTC con un istituto a est di
//     Greenwich il file e il PDF riportano il giorno prima dell'inizio;
//   - a parità di ore le classifiche sono ordinate per id (la 1.x lascia
//     l'ordine a PostgreSQL); l'export CSV a parità di inizio per id;
//   - il PDF è scritto con internal/simplepdf invece di pdfkit: stesse
//     sezioni, testi, cifre, colori e posizioni, ma testo non compresso,
//     nessuna crenatura, font standard Helvetica senza incorporarli, e
//     un'aula cancellata compare come «—» invece di «undefined»;
//   - i parametri ripetuti (?dateTo=a&dateTo=b) rispondono 400 come una data
//     non valida (nella 1.x diventano un array, che new Date rifiuta: stesso
//     esito).
package analyticsapi

import (
	"bytes"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto
	// (authenticate della 1.x). Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// Location impone il fuso dell'istituto (test); nil → quello del tenant
	// della richiesta, altrimenti Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte (vedi configkit.Mux).
type Mux = configkit.Mux

type handlers struct {
	loc *time.Location
	now func() time.Time
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere già nel contesto. Senza Authenticate va in panic.
func Register(mux Mux, deps Deps) {
	rt := configkit.NewRoutes("analyticsapi", mux, deps.Authenticate)
	h := &handlers{loc: deps.Location, now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	rt.Admin("GET /api/admin/analytics", h.analytics)
	rt.Admin("GET /api/admin/analytics/{$}", h.analytics)
	rt.Admin("GET /api/admin/analytics/export.csv", h.exportCSV)
	rt.Admin("GET /api/admin/analytics/export.pdf", h.exportPDF)
}

var errRange = apierror.New(apierror.CodeValidationFailed, "Range date non valido")

// prepare legge fuso, istante e periodo della richiesta.
func (h *handlers) prepare(r *http.Request) (*time.Location, time.Time, dateRange, error) {
	loc := configkit.Location(r, h.loc)
	now := h.now()
	rg, ok := parseRange(r.URL.Query(), loc, now)
	if !ok {
		return nil, now, rg, errRange
	}
	return loc, now, rg, nil
}

func (h *handlers) analytics(w http.ResponseWriter, r *http.Request) error {
	loc, now, rg, err := h.prepare(r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	data, err := gather(r.Context(), q, rg, loc, now)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, data)
}

func (h *handlers) exportCSV(w http.ResponseWriter, r *http.Request) error {
	loc, _, rg, err := h.prepare(r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	body, err := exportCSV(r.Context(), q, rg, loc)
	if err != nil {
		return err
	}
	return writeFile(w, "text/csv; charset=utf-8", fileName(rg, loc, "csv"), body)
}

func (h *handlers) exportPDF(w http.ResponseWriter, r *http.Request) error {
	loc, now, rg, err := h.prepare(r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	data, err := gather(r.Context(), q, rg, loc, now)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := renderPDF(&buf, data, rg, loc, now); err != nil {
		return err
	}
	return writeFile(w, "application/pdf", fileName(rg, loc, "pdf"), buf.Bytes())
}

var unsafeFileChars = regexp.MustCompile(`[^\w\-.]`)

// fileName è analytics-<inizio>-<fine>.<ext> con le date nel fuso
// dell'istituto (la 1.x usa il fuso del processo).
func fileName(rg dateRange, loc *time.Location, ext string) string {
	name := fmt.Sprintf("analytics-%s-%s.%s", rg.From.In(loc).Format("20060102"), rg.To.In(loc).Format("20060102"), ext)
	return unsafeFileChars.ReplaceAllString(name, "_")
}

// writeFile risponde come res.send di Express con un allegato.
func writeFile(w http.ResponseWriter, contentType, name string, body []byte) error {
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", `attachment; filename="`+name+`"`)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}
