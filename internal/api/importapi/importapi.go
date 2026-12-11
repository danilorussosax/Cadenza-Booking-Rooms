// Package importapi espone le rotte degli import e degli export di file con
// le stesse risposte della 1.x, sopra internal/importer:
//
//	GET  /api/admin/monte-ore/import-template.xlsx          modello Excel del Monte Ore
//	POST /api/admin/monte-ore/import                        import del piano compilato (multipart, campo "file")
//	POST /api/courses/import                                import CSV dei corsi ({ csv })
//	POST /api/admin/integrations/isidata-csv/preview        anteprima Isidata (multipart, campo "file")
//	POST /api/admin/integrations/isidata-csv/apply          applicazione Isidata
//	POST /api/admin/integrations/esse3-csv/preview          anteprima ESSE3
//	POST /api/admin/integrations/esse3-csv/apply            applicazione ESSE3
//	GET  /api/admin/integrations/runs                       storico degli import
//	GET  /api/admin/integrations/runs/{id}/compare-previous confronto col run precedente
//	GET  /api/admin/excel-export/status                     stato dell'export Excel
//	POST /api/admin/excel-export/export-now                 export immediato
//	GET  /api/admin/excel-export/download                   scarica il file
//
// Le rotte rispondono in modo sincrono, come nella 1.x (routes/monteOre/
// imports.js, routes/courses.js, routes/integrations.js,
// routes/excelExport.js): il file si elabora nella richiesta, dal core. Il
// processor (cmd/processor) fa solo l'export Excel periodico, che nella 1.x
// è un job.
//
// Permessi: authenticate + requireRole('admin') con l'admin approvato
// (decisione del 10/12); le due rotte del Monte Ore hanno prima la guardia
// del modulo (404 MODULE_DISABLED anche senza login).
//
// Anteprima di Isidata/ESSE3: gli errori di caricamento rispondono come la
// 1.x dalla correzione 7a16663: file oltre i 10 MB → 413 FILE_TOO_LARGE,
// ogni altro errore di multer (tipo non ammesso, campo inatteso, corpo
// malformato) → 400 UPLOAD_FAILED con il suo messaggio.
//
// Differenze volute rispetto alla 1.x (oltre a quelle di internal/importer):
//
//   - i nomi dei file caricati si leggono in UTF-8 (busboy li decodifica
//     come Latin-1);
//   - un id o un configId non numerici non trovano nulla (404 o lista
//     vuota) invece del 500 dell'errore di cast di PostgreSQL.
package importapi

import (
	"errors"
	"log/slog"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate verifica il token e mette l'identità nel contesto.
	// Obbligatorio.
	Authenticate func(http.Handler) http.Handler
	// MonteOre è il nucleo del Monte Ore (lo stesso Service delle altre
	// rotte del Monte Ore). Obbligatorio.
	MonteOre *monteore.Service
	// Exporter è l'export Excel (config.LoadExcelExport). Obbligatorio.
	Exporter *importer.Exporter
	// TempDir è la cartella dei file fra anteprima e applicazione degli
	// import di Isidata/ESSE3; vuota → <os.TempDir()>/cadenza-imports. Con
	// più istanze del core dev'essere condivisa.
	TempDir string
	Logger  *slog.Logger
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	mo     *monteore.Service
	exp    *importer.Exporter
	integr *importer.Integrations
	log    *slog.Logger
}

// Register monta le rotte su mux. La connessione al database dell'istituto
// (reqctx) deve essere nel contesto e saper aprire transazioni
// (*pgxpool.Conn nel core). Con dipendenze mancanti va in panic.
func Register(mux Mux, deps Deps) {
	if deps.MonteOre == nil {
		panic("importapi: Deps.MonteOre obbligatorio")
	}
	if deps.Exporter == nil {
		panic("importapi: Deps.Exporter obbligatorio")
	}
	rt := configkit.NewRoutes("importapi", mux, deps.Authenticate)
	log := deps.Logger
	if log == nil {
		log = slog.Default()
	}
	h := &handlers{mo: deps.MonteOre, exp: deps.Exporter, log: log,
		integr: &importer.Integrations{Temp: importer.TempStore{Dir: deps.TempDir}, Logger: log}}

	monteOre := func(pattern string, fn apierror.HandlerFunc) {
		inner := &capture{}
		rt2 := configkit.NewRoutes("importapi", inner, deps.Authenticate)
		rt2.Admin(pattern, fn)
		mux.Handle(pattern, moduleGuard(inner.h))
	}
	monteOre("GET /api/admin/monte-ore/import-template.xlsx", h.monteOreTemplate)
	monteOre("POST /api/admin/monte-ore/import", h.monteOreImport)

	rt.Admin("POST /api/courses/import", h.importCourses)

	for _, src := range []string{"isidata", "esse3"} {
		rt.Admin("POST /api/admin/integrations/"+src+"-csv/preview", h.preview(src))
		rt.Admin("POST /api/admin/integrations/"+src+"-csv/apply", h.apply(src))
	}
	rt.Admin("GET /api/admin/integrations/runs", h.listRuns)
	rt.Admin("GET /api/admin/integrations/runs/{id}/compare-previous", h.comparePrevious)

	rt.Admin("GET /api/admin/excel-export/status", h.exportStatus)
	rt.Admin("POST /api/admin/excel-export/export-now", h.exportNow)
	rt.Admin("GET /api/admin/excel-export/download", h.exportDownload)
}

// capture raccoglie l'handler composto da configkit per avvolgerlo con la
// guardia del modulo.
type capture struct{ h http.Handler }

func (c *capture) Handle(_ string, h http.Handler) { c.h = h }

// moduleGuard è requireModuleEnabled('monteOre'): modulo spento → 404
// MODULE_DISABLED prima dell'autenticazione.
func moduleGuard(next http.Handler) http.Handler {
	return apierror.HandlerFunc(func(w http.ResponseWriter, r *http.Request) error {
		q, err := configkit.Queries(r)
		if err != nil {
			return err
		}
		enabled, err := q.MoAdmModuleEnabled(r.Context())
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			enabled = true // nessun istituto: moduli attivi per default
		case err != nil:
			return err
		}
		// Entitlement: il modulo deve essere anche acquistato dall'istituto.
		if !tenancy.ModuleEnabledInContext(r.Context(), tenancy.ModuleMonteOre, enabled) {
			return configkit.WriteJSON(w, http.StatusNotFound, struct {
				Error  string `json:"error"`
				Code   string `json:"code"`
				Module string `json:"module"`
			}{"Modulo non attivo per questa installazione", "MODULE_DISABLED", "monteOre"})
		}
		next.ServeHTTP(w, r)
		return nil
	})
}

// tenantID è l'istituto della richiesta ("" nei test senza tenant).
func tenantID(r *http.Request) string {
	if t, ok := tenancy.FromContext(r.Context()); ok {
		return t.ID()
	}
	return ""
}

// txDB è la connessione dell'istituto che apre transazioni.
func txDB(r *http.Request) (importer.TxDB, error) {
	db, err := configkit.DB(r)
	if err != nil {
		return nil, err
	}
	d, ok := db.(importer.TxDB)
	if !ok {
		return nil, errors.New("importapi: la connessione dell'istituto non apre transazioni")
	}
	return d, nil
}

// writeShortError è { error, code } (code assente se vuoto).
func writeShortError(w http.ResponseWriter, status int, code, msg string) error {
	if code == "" {
		return configkit.WriteJSON(w, status, struct {
			Error string `json:"error"`
		}{msg})
	}
	return configkit.WriteJSON(w, status, struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}{msg, code})
}

// ---------------------------------------------------------------------------
// Corsi
// ---------------------------------------------------------------------------

// importCourses è POST /api/courses/import: { csv } → { result }.
func (h *handlers) importCourses(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	csv, _ := configkit.StringOf(b["csv"])
	if configkit.JSTrim(csv) == "" {
		return apierror.HTTP(http.StatusBadRequest, `Body "csv" mancante`)
	}
	parsed := importer.ParseCoursesCSV(csv)
	if parsed.Error != "" {
		return apierror.HTTP(http.StatusBadRequest, parsed.Error)
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	res, err := importer.ImportCourses(r.Context(), db, parsed.Rows)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Result importer.CourseImportResult `json:"result"`
	}{res})
}

// ---------------------------------------------------------------------------
// Isidata / ESSE3
// ---------------------------------------------------------------------------

var (
	integrationsMimeRE = regexp.MustCompile(`(?i)(spreadsheetml|excel|csv|text/plain|octet-stream)`)
	integrationsExtRE  = regexp.MustCompile(`(?i)\.(xlsx|xls|csv|tsv|txt)$`)
)

var integrationsUpload = uploadSpec{
	maxBytes: 10 * 1024 * 1024,
	accept: func(name, mt string) bool {
		return integrationsMimeRE.MatchString(mt) || integrationsExtRE.MatchString(name)
	},
	rejectMsg: "Tipo file non supportato (atteso .xlsx o .csv)",
}

func (h *handlers) preview(source string) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		up, err := readUpload(w, r, integrationsUpload)
		var ue *uploadError
		if errors.As(err, &ue) {
			if ue.code == "LIMIT_FILE_SIZE" {
				return apierror.New(apierror.CodeFileTooLarge, "File troppo grande (massimo 10 MB)",
					apierror.WithStatus(http.StatusRequestEntityTooLarge))
			}
			return apierror.New(apierror.CodeUploadFailed, ue.msg)
		}
		if err != nil {
			return err
		}
		db, err := configkit.DB(r)
		if err != nil {
			return err
		}
		in := importer.PreviewInput{Tenant: tenantID(r), Source: source, File: up.file,
			ActorID: int32(configkit.Identity(r).ID)}
		if v, ok := up.fields["mappingOverrides"]; ok {
			in.MappingOverrides = formValue(v)
		}
		res, err := h.integr.Preview(r.Context(), db, in)
		if err != nil {
			return err
		}
		return configkit.WriteJSON(w, http.StatusOK, res)
	}
}

// formValue è req.body[k] di multer come valore JSON: una stringa, o un
// array di stringhe se il campo è ripetuto.
func formValue(v []string) []byte {
	if len(v) == 1 {
		return configkit.JSON(v[0])
	}
	return configkit.JSON(v)
}

func (h *handlers) apply(source string) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		b, err := configkit.ReadBody(w, r)
		if err != nil {
			return err
		}
		db, err := txDB(r)
		if err != nil {
			return err
		}
		res, err := h.integr.Apply(r.Context(), db, importer.ApplyInput{
			Tenant: tenantID(r), Source: source, ActorID: int32(configkit.Identity(r).ID), Body: b,
		})
		if err != nil {
			return err
		}
		return configkit.WriteJSON(w, http.StatusCreated, res)
	}
}

// listRuns è GET /runs?provider=&configId=&limit=.
func (h *handlers) listRuns(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	f := importer.RunsFilter{}
	// req.query.provider "vero": stringa non vuota o parametro ripetuto
	// (un array, che String() unisce con ",").
	if v := strings.Join(q["provider"], ","); v != "" || len(q["provider"]) > 1 {
		if !slices.Contains([]string{"isidata", "esse3"}, v) {
			return apierror.New(apierror.CodeValidationFailed, "provider non valido")
		}
		f.Provider = &v
	}
	if v := q["configId"]; len(v) > 1 || len(v) == 1 && v[0] != "" {
		// Number(...): un valore non intero non trova nulla (la 1.x
		// risponde 500 per NaN).
		id := int32(-1)
		if n, ok := configkit.ParseJSNumber(v[0]); ok && len(v) == 1 && n == math.Trunc(n) && math.Abs(n) <= math.MaxInt32 {
			id = int32(n)
		}
		f.ConfigID = &id
	}
	f.Limit = int32(parseLimit(q["limit"], 50, 200))
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	runs, err := importer.ListRuns(r.Context(), db, f)
	if err != nil {
		return err
	}
	if runs == nil {
		runs = []importer.RunJSON{}
	}
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Runs []importer.RunJSON `json:"runs"`
	}{runs})
}

// parseLimit è parseLimit di lib/pagination.js: assente, non numerico o 0
// → def; decimali per difetto; sotto 1 → 1; oltre maxV → maxV.
func parseLimit(v []string, def, maxV int) int {
	if len(v) != 1 {
		return def
	}
	n, ok := jsParseFloat(v[0])
	if !ok || n == 0 {
		return def
	}
	l := math.Floor(n)
	if l < 1 {
		return 1
	}
	return int(math.Min(l, float64(maxV)))
}

var floatPrefixRE = regexp.MustCompile(`^[+-]?(Infinity|([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?)`)

// jsParseFloat è Number.parseFloat (ok=false per NaN o infinito).
func jsParseFloat(s string) (float64, bool) {
	m := floatPrefixRE.FindString(strings.TrimLeftFunc(s, configkit.IsJSSpace))
	if m == "" || strings.Contains(m, "Infinity") {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

func (h *handlers) comparePrevious(w http.ResponseWriter, r *http.Request) error {
	n, ok := configkit.ParseJSNumber(r.PathValue("id"))
	if !ok || n <= 0 || n != float64(int64(n)) {
		return apierror.New(apierror.CodeValidationFailed, "id non valido")
	}
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	var res *importer.CompareResponse
	if n <= 2147483647 {
		res, err = importer.ComparePrevious(r.Context(), db, int32(n))
	} else {
		err = importer.ErrRunNotFound
	}
	if errors.Is(err, importer.ErrRunNotFound) {
		return apierror.New(apierror.CodeNotFound, "Run non trovato", apierror.WithStatus(http.StatusNotFound))
	}
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, res)
}

// ---------------------------------------------------------------------------
// Export Excel
// ---------------------------------------------------------------------------

func (h *handlers) exportStatus(w http.ResponseWriter, r *http.Request) error {
	return configkit.WriteJSON(w, http.StatusOK, h.exp.Status(tenantID(r)))
}

func (h *handlers) exportNow(w http.ResponseWriter, r *http.Request) error {
	db, err := configkit.DB(r)
	if err != nil {
		return err
	}
	res := h.exp.ExportNow(r.Context(), db, tenantID(r), configkit.Location(r, nil))
	if !res.OK {
		return apierror.HTTP(http.StatusBadRequest, res.Reason)
	}
	return configkit.WriteJSON(w, http.StatusOK, res)
}

func (h *handlers) exportDownload(w http.ResponseWriter, r *http.Request) error {
	if !h.exp.Config.Enabled {
		return apierror.HTTP(http.StatusBadRequest, "Export disabilitato (EXCEL_EXPORT_ENABLED=false)")
	}
	tenant := tenantID(r)
	path := h.exp.Path(tenant)
	if !h.exp.Status(tenant).FileExists {
		db, err := configkit.DB(r)
		if err != nil {
			return err
		}
		if res := h.exp.ExportNow(r.Context(), db, tenant, configkit.Location(r, nil)); !res.OK {
			return writeShortError(w, http.StatusInternalServerError, "", res.Reason)
		}
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+importer.ExportFileName+`"`)
	http.ServeFile(w, r, path)
	return nil
}
