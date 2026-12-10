package importapi

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Rotte del Monte Ore: routes/monteOre/imports.js della 1.x.

// monteOreUpload è l'istanza di multer dell'import: 5 MB, .xlsx (o un tipo
// Excel, o octet-stream che alcuni browser usano per i .xlsx).
var monteOreUpload = uploadSpec{
	maxBytes: 5 * 1024 * 1024,
	accept: func(name, mt string) bool {
		return slices.Contains([]string{
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			"application/vnd.ms-excel",
			"application/octet-stream",
		}, mt) || xlsxExtRE.MatchString(name)
	},
	rejectMsg: "Formato non supportato (atteso .xlsx)",
}

var xlsxExtRE = regexp.MustCompile(`(?i)\.xlsx$`)

const xlsxContentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// monteOreTemplate è GET /import-template.xlsx?academicYear=: il modello
// dell'anno (quello corrente se non indicato).
func (h *handlers) monteOreTemplate(w http.ResponseWriter, r *http.Request) error {
	explicit := ""
	q := r.URL.Query()
	for _, k := range []string{"academicYear", "year"} {
		if v := q[k]; len(v) == 1 && configkit.JSTrim(v[0]) != "" {
			explicit = v[0]
			break
		}
	}
	year := h.mo.AdminYear(r.Context(), explicit)
	db, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	var settings *importer.TemplateSettings
	row, err := db.MoSettingsByYear(r.Context(), year)
	switch {
	case err == nil:
		minHours := row.MinRequiredHours
		settings = &importer.TemplateSettings{LessonsStartDate: row.LessonsStartDate.Format("2006-01-02"),
			LessonsEndDate: row.LessonsEndDate.Format("2006-01-02"), MinRequiredHours: &minHours}
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	rows, err := db.ImpMoSuspensionsSorted(r.Context(), year)
	if err != nil {
		return err
	}
	susp := make([]importer.TemplateSuspension, len(rows))
	for i, s := range rows {
		susp[i] = templateSuspension(s)
	}
	data, err := importer.BuildMonteOreTemplate(year, settings, susp)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", xlsxContentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+importer.TemplateFileName(year)+`"`)
	_, _ = w.Write(data)
	return nil
}

func templateSuspension(s tenantdb.MonteOreSuspension) importer.TemplateSuspension {
	out := importer.TemplateSuspension{DateFrom: s.DateFrom.Format("2006-01-02"), DateTo: s.DateTo.Format("2006-01-02"),
		Kind: string(s.Kind), Name: s.Name, Notes: s.Notes}
	if s.Category != "" {
		c := string(s.Category)
		out.Category = &c
	}
	return out
}

// monteOreImport è POST /import (multipart, campo "file"; overwrite e force
// nel corpo o nella query).
func (h *handlers) monteOreImport(w http.ResponseWriter, r *http.Request) error {
	up, err := readUpload(w, r, monteOreUpload)
	var ue *uploadError
	if errors.As(err, &ue) {
		code := ue.code
		if code == "" {
			code = string(apierror.CodeUploadFailed)
		}
		return writeShortError(w, ue.status, code, ue.msg)
	}
	if err != nil {
		return err
	}
	if up.file == nil {
		return writeShortError(w, http.StatusBadRequest, "NO_FILE", "Nessun file caricato")
	}
	// String(req.body?.overwrite ?? req.query?.overwrite ?? '').
	param := func(k string) string {
		if v, ok := up.field(k); ok {
			return v
		}
		return strings.Join(r.URL.Query()[k], ",")
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := importer.ImportMonteOre(r.Context(), db, h.mo, importer.MonteOreImportRequest{
		Data: up.file.Data, FileName: up.file.Name,
		Overwrite: strings.ToLower(param("overwrite")) != "false",
		Force:     strings.ToLower(param("force")) == "true",
		ActorID:   int32(configkit.Identity(r).ID),
	})
	if err != nil {
		return writeImportError(w, err)
	}
	return configkit.WriteJSON(w, http.StatusCreated, res)
}

// writeImportError rende gli errori come il catch della rotta: { error,
// code } per gli errori con stato, il gestore centrale per quelli di
// Sequelize (validazione e vincoli) e per gli altri.
func writeImportError(w http.ResponseWriter, err error) error {
	var se *importer.StatusError
	if errors.As(err, &se) {
		return writeShortError(w, se.Status, se.Code, se.Message)
	}
	e, ok := monteore.AsError(err)
	if !ok {
		return err
	}
	if len(e.Details) > 0 || slices.Contains([]string{"UNIQUE_VIOLATION", "EXCLUSION_VIOLATION", "FK_VIOLATION", "CHECK_VIOLATION"}, e.Code) {
		opts := []apierror.Option{apierror.WithStatus(e.Status)}
		if len(e.Details) > 0 {
			opts = append(opts, apierror.WithDetails(e.Details))
		}
		if len(e.Fields) > 0 {
			opts = append(opts, apierror.WithFields(e.Fields...))
		}
		return apierror.New(apierror.Code(e.Code), e.Message, opts...)
	}
	return writeShortError(w, e.Status, e.Code, e.Message)
}
