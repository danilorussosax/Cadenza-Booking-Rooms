package monteoreadminapi

import (
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
)

// Calendario dell'anno: impostazioni, sospensioni, sessioni d'esame e anni
// accademici (settings.js, suspensions.js, examSessions.js e
// adminAcademicYears.js della 1.x).

// adminYear è resolveAdminYear: l'anno esplicito o quello del calendario.
func (h *handlers) adminYear(r *http.Request, b body) string {
	return h.mo.AdminYear(r.Context(), readYearParam(r, b))
}

// settingsList è GET /settings/list.
func (h *handlers) settingsList(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	var year *string
	if s, ok := queryString(r.URL.Query(), "academicYear"); ok && s != "" {
		year = &s
	}
	list, err := h.mo.SettingsList(r.Context(), db, year)
	return respond(w, http.StatusOK, struct {
		Settings []*monteore.Settings `json:"settings"`
	}{list}, err)
}

type settingsResponse struct {
	Settings *monteore.Settings `json:"settings"`
}

// getSettings è GET /settings: { settings } (null se l'anno non c'è).
func (h *handlers) getSettings(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	st, err := h.mo.YearSettings(r.Context(), db, h.adminYear(r, b))
	if err != nil {
		return writeStatusError(w, err)
	}
	return writeJSON(w, http.StatusOK, settingsResponse{st})
}

// putSettings è PUT /settings: crea l'anno o ne aggiorna le impostazioni
// (con conferma d'impatto). Gli errori dei validatori del modello sono
// 400 INVALID_SETTINGS con il primo messaggio.
func (h *handlers) putSettings(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.PutSettings(r.Context(), db, h.adminYear(r, b), identity(r), b, b.isTrue("confirmImpact"))
	if err != nil {
		if e, ok := monteore.AsError(err); ok && len(e.Details) > 0 && e.Code == monteore.CodeValidationFailed {
			return writeJSON(w, http.StatusBadRequest, struct {
				Error string `json:"error"`
				Code  string `json:"code"`
			}{e.Details[0].Message, monteore.CodeInvalidSettings})
		}
		return writeStatusError(w, err)
	}
	return writeJSON(w, http.StatusOK, settingsResponse{res.Settings})
}

// suspensionInput sono i campi della sospensione nel corpo.
func suspensionInput(b body) monteore.SuspensionInput {
	return monteore.SuspensionInput{
		Name: b["name"], DateFrom: b["dateFrom"], DateTo: b["dateTo"], Kind: b["kind"], Notes: b["notes"],
		ConfirmImpact: b.isTrue("confirmImpact"), ApplyToAllBookings: b.isTrue("applyToAllBookings"),
	}
}

// listSuspensions è GET /suspensions.
func (h *handlers) listSuspensions(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	list, err := h.mo.Suspensions(r.Context(), db, h.adminYear(r, b))
	return respond(w, http.StatusOK, struct {
		Suspensions []monteore.SuspensionJSON `json:"suspensions"`
	}{list}, err)
}

// listExamSessions è GET /exam-sessions.
func (h *handlers) listExamSessions(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	list, err := h.mo.ExamSessions(r.Context(), db, h.adminYear(r, b))
	return respond(w, http.StatusOK, struct {
		ExamSessions []monteore.SuspensionJSON `json:"examSessions"`
	}{list}, err)
}

// suspensionKey è la chiave della risposta: suspension o examSession.
func suspensionKey(exam bool) string {
	if exam {
		return "examSession"
	}
	return "suspension"
}

// createSuspension è POST /suspensions e POST /exam-sessions (201).
func (h *handlers) createSuspension(exam bool) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		b, err := readBody(w, r)
		if err != nil {
			return err
		}
		db, err := txDB(r)
		if err != nil {
			return err
		}
		row, err := h.mo.CreateSuspension(r.Context(), db, h.adminYear(r, b), identity(r), suspensionInput(b), exam)
		if err != nil {
			return writeStatusError(w, err)
		}
		return writeJSON(w, http.StatusCreated, monteore.NewObject(suspensionKey(exam), mustJS(row)))
	}
}

// updateSuspension è PATCH /suspensions/:id e /exam-sessions/:id.
func (h *handlers) updateSuspension(exam bool) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		b, err := readBody(w, r)
		if err != nil {
			return err
		}
		db, err := txDB(r)
		if err != nil {
			return err
		}
		row, err := h.mo.UpdateSuspension(r.Context(), db, pathNumber(r, "id"), identity(r), suspensionInput(b), exam)
		if err != nil {
			return writeError(w, err)
		}
		return writeJSON(w, http.StatusOK, monteore.NewObject(suspensionKey(exam), mustJS(row)))
	}
}

// deleteSuspension è DELETE /suspensions/:id e /exam-sessions/:id.
func (h *handlers) deleteSuspension(exam bool) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		db, err := txDB(r)
		if err != nil {
			return err
		}
		if err := h.mo.DeleteSuspension(r.Context(), db, pathNumber(r, "id"), identity(r), exam); err != nil {
			return writeError(w, err)
		}
		msg := "Sospensione eliminata"
		if exam {
			msg = "Sessione esame eliminata"
		}
		return writeJSON(w, http.StatusOK, messageResponse{msg})
	}
}

// yearInput è academicYearInput: i campi ammessi del corpo.
func yearInput(b body) monteore.YearInput {
	return monteore.YearInput{
		AcademicYear: b["academicYear"], Mode: b["mode"], PreviousYear: b["previousYear"],
		CopyRules: b["copyRules"], CopyCalendar: b["copyCalendar"], CopyCustom: b["copyCustom"],
		CopyExamSessions: b["copyExamSessions"], Settings: b["settings"], Publish: b["publish"],
	}
}

// previewYear è POST /academic-years/preview.
func (h *handlers) previewYear(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.PreviewAcademicYear(r.Context(), db, yearInput(b))
	return respond(w, http.StatusOK, res, err)
}

// createYear è POST /academic-years (201 { settings, suspensionsCreated,
// suspensionsSkipped }).
func (h *handlers) createYear(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.CreateAcademicYear(r.Context(), db, identity(r), yearInput(b), b.isTrue("overwrite"), b.isTrue("confirmImpact"))
	return respond(w, http.StatusCreated, res, err)
}

// yearStatus è POST /academic-years/:academicYear/status.
func (h *handlers) yearStatus(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	var status any
	if s, ok := b.str("status"); ok {
		status = s
	}
	st, err := h.mo.SetYearStatus(r.Context(), db, r.PathValue("academicYear"), status)
	return respond(w, http.StatusOK, settingsResponse{st}, err)
}

// activateYear è POST /academic-years/:academicYear/activate-for-teachers
// (body.active === false toglie l'attivazione).
func (h *handlers) activateYear(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.mo.ActivateForTeachers(r.Context(), db, r.PathValue("academicYear"), !b.isFalse("active"))
	return respond(w, http.StatusOK, res, err)
}
