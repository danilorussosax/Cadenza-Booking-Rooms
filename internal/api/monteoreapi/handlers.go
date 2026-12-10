package monteoreapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
)

// Handler delle rotte: leggono corpo e anno, chiamano il Service e rendono
// esito ed errori come la rotta corrispondente della 1.x.

// truthy è la verità di JavaScript di un campo del corpo (assente = undefined).
func truthy(raw []byte) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false
	}
	switch raw[0] {
	case 'n', 'f':
		return false
	case 't', '{', '[':
		return true
	case '"':
		return len(raw) > 2
	}
	f, err := strconv.ParseFloat(string(raw), 64)
	return err != nil || f != 0
}

// isTrue è `campo === true`.
func isTrue(raw []byte) bool { return string(bytes.TrimSpace(raw)) == "true" }

// teacherCall prepara le rotte /me* che leggono l'anno: corpo, anno e
// connessione che apre transazioni.
func (h *handlers) teacherCall(w http.ResponseWriter, r *http.Request) (body, string, monteore.DB, error) {
	b, err := readBody(w, r)
	if err != nil {
		return nil, "", nil, err
	}
	db, err := txDB(r)
	if err != nil {
		return nil, "", nil, err
	}
	year, err := h.teacherYear(r, b)
	if err != nil {
		return nil, "", nil, err
	}
	return b, year, db, nil
}

// threshold è GET /me/threshold.
func (h *handlers) threshold(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	v, err := h.svc.Threshold(r.Context(), db, identity(r).ID, year)
	if err != nil {
		return domainErr(err, direct)
	}
	return writeJSON(w, http.StatusOK, v)
}

// me è GET /me: proposta dell'anno, creata in bozza se manca, con workflow.
func (h *handlers) me(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	v, err := h.svc.CurrentProposal(r.Context(), db, identity(r).ID, year)
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, struct {
		Proposal *monteore.ProposalView `json:"proposal"`
	}{v})
}

// updateMe è PUT /me.
func (h *handlers) updateMe(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	p, err := h.svc.UpdateProposal(r.Context(), db, identity(r).ID, year, monteore.ProposalUpdate{
		Notes: b["notes"], ValidFrom: b["validFrom"], ValidTo: b["validTo"],
	})
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, struct {
		Proposal monteore.ProposalJSON `json:"proposal"`
	}{p})
}

func scheduleInput(b body) monteore.ScheduleInput {
	return monteore.ScheduleInput{
		RoomID: b["roomId"], DayOfWeek: b["dayOfWeek"], StartTime: b["startTime"], EndTime: b["endTime"],
		BookingType: b["bookingType"], Purpose: b["purpose"], Notes: b["notes"], ExcludeDates: b["excludeDates"],
	}
}

type scheduleResponse struct {
	Schedule any `json:"schedule"`
}

// scheduleFields sono i campi di sanitizeSchedule nel suo ordine.
var scheduleFields = []string{"roomId", "dayOfWeek", "startTime", "endTime", "bookingType", "purpose", "notes", "excludeDates"}

// createdSchedule scrive schedule.toJSON() di MonteOreSchedule.create nella
// 1.x: prima i default del modello non passati (excludeDates,
// generatedBookingIds) e la chiave primaria, poi proposalId e i campi di
// sanitizeSchedule presenti nel corpo, bookingType se la rotta l'ha aggiunto,
// i timestamp di save() e infine le colonne lette dal RETURNING.
func createdSchedule(sc monteore.ScheduleJSON, b body) (any, error) {
	raw, err := json.Marshal(sc)
	if err != nil {
		return nil, err
	}
	v, err := monteore.ParseJS(raw)
	if err != nil {
		return nil, err
	}
	o, ok := v.(*monteore.Object)
	if !ok {
		return nil, errors.New("monteoreapi: pattern non serializzabile")
	}
	var order []string
	if b["excludeDates"] == nil {
		order = append(order, "excludeDates")
	}
	order = append(order, "generatedBookingIds", "id", "proposalId")
	for _, f := range scheduleFields {
		if b[f] != nil {
			order = append(order, f)
		}
	}
	if b["bookingType"] == nil {
		order = append(order, "bookingType")
	}
	order = append(order, "updatedAt", "createdAt")
	return monteore.Reorder(o, order), nil
}

// createSchedule è POST /me/schedules (201).
func (h *handlers) createSchedule(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	sc, err := h.svc.CreateSchedule(r.Context(), db, identity(r).ID, year, scheduleInput(b))
	if err != nil {
		return domainErr(err, central)
	}
	out, err := createdSchedule(sc, b)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusCreated, scheduleResponse{out})
}

// updateSchedule è PATCH /me/schedules/{id}.
func (h *handlers) updateSchedule(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	sc, err := h.svc.UpdateSchedule(r.Context(), db, identity(r).ID, year, pathID(r), scheduleInput(b))
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, scheduleResponse{sc})
}

// deleteSchedule è DELETE /me/schedules/{id}: con date selezionate serve
// confirmRemoval.
func (h *handlers) deleteSchedule(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	if err := h.svc.DeleteSchedule(r.Context(), db, identity(r).ID, year, pathID(r), truthy(b["confirmRemoval"])); err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, struct {
		Message string `json:"message"`
	}{"Riga eliminata"})
}

// submit è POST /me/submit.
func (h *handlers) submit(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	p, err := h.svc.Submit(r.Context(), db, identity(r).ID, year)
	if err != nil {
		return domainErr(err, submit)
	}
	return writeJSON(w, http.StatusOK, struct {
		Proposal monteore.ProposalJSON `json:"proposal"`
	}{p})
}

// calendar è GET /me/calendar.
func (h *handlers) calendar(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	v, err := h.svc.Calendar(r.Context(), db, year)
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, v)
}

// regenerateSlots è POST /me/regenerate-slots.
func (h *handlers) regenerateSlots(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	res, err := h.svc.RegenerateSlots(r.Context(), db, identity(r).ID, year, isTrue(b["confirmRemoval"]))
	if err != nil {
		return domainErr(err, direct)
	}
	return writeJSON(w, http.StatusOK, struct {
		Result monteore.RegenerateResult `json:"result"`
	}{res})
}

// slots è GET /me/slots.
func (h *handlers) slots(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	list, err := h.svc.MySlots(r.Context(), db, identity(r).ID, year)
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, struct {
		Slots []monteore.SlotJSON `json:"slots"`
	}{list})
}

type amendmentResponse struct {
	Amendment monteore.AmendmentResult `json:"amendment"`
}

// toggleSlot è POST /me/slots/{id}/toggle: 200 { slot } in bozza, 201
// { amendment } sul piano approvato.
func (h *handlers) toggleSlot(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	db, err := txDB(r)
	if err != nil {
		return err
	}
	res, err := h.svc.Toggle(r.Context(), db, identity(r).ID, pathID(r), b["notes"],
		monteore.RequestKeyOf(b["requestKey"], true))
	if err != nil {
		return domainErr(err, direct)
	}
	if res.Slot != nil {
		return writeJSON(w, http.StatusOK, struct {
			Slot monteore.SlotJSON `json:"slot"`
		}{*res.Slot})
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{*res.Amendment})
}

func amendmentInput(b body) monteore.AmendmentInput {
	return monteore.AmendmentInput{Notes: b["notes"], RequestKey: b["requestKey"]}
}

// addNewDay è POST /me/amendments/add-new-day (201).
func (h *handlers) addNewDay(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	a, err := h.svc.AddNewDay(r.Context(), db, identity(r).ID, year, monteore.NewDayInput{
		AmendmentInput: amendmentInput(b),
		Date:           b["date"], StartTime: b["startTime"], EndTime: b["endTime"],
		RoomID: b["roomId"], BookingType: b["bookingType"], Purpose: b["purpose"],
	})
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{a})
}

// slotCall prepara le rotte di variazione su uno slot: corpo e connessione.
func slotCall(w http.ResponseWriter, r *http.Request) (body, monteore.DB, error) {
	b, err := readBody(w, r)
	if err != nil {
		return nil, nil, err
	}
	db, err := txDB(r)
	return b, db, err
}

// changeTime è POST /me/slots/{id}/change-time (201).
func (h *handlers) changeTime(w http.ResponseWriter, r *http.Request) error {
	b, db, err := slotCall(w, r)
	if err != nil {
		return err
	}
	a, err := h.svc.ChangeTime(r.Context(), db, identity(r).ID, pathID(r), monteore.ChangeTimeInput{
		AmendmentInput: amendmentInput(b), StartTime: b["startTime"], EndTime: b["endTime"],
	})
	if err != nil {
		return domainErr(err, direct)
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{a})
}

// changeRoom è POST /me/slots/{id}/change-room (201).
func (h *handlers) changeRoom(w http.ResponseWriter, r *http.Request) error {
	b, db, err := slotCall(w, r)
	if err != nil {
		return err
	}
	a, err := h.svc.ChangeRoom(r.Context(), db, identity(r).ID, pathID(r), monteore.ChangeRoomInput{
		AmendmentInput: amendmentInput(b), RoomID: b["roomId"],
	})
	if err != nil {
		return domainErr(err, direct)
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{a})
}

// moveTo è POST /me/slots/{id}/move-to (201).
func (h *handlers) moveTo(w http.ResponseWriter, r *http.Request) error {
	b, db, err := slotCall(w, r)
	if err != nil {
		return err
	}
	a, err := h.svc.MoveTo(r.Context(), db, identity(r).ID, pathID(r), monteore.MoveToInput{
		AmendmentInput: amendmentInput(b), TargetSlotID: b["targetSlotId"],
	})
	if err != nil {
		return domainErr(err, direct)
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{a})
}

// requestAmendment è POST /me/amendments (201): { operations, notes,
// requestKey } con la chiave obbligatoria.
func (h *handlers) requestAmendment(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	a, err := h.svc.RequestOwnAmendment(r.Context(), db, identity(r).ID, year, b["operations"], amendmentInput(b))
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusCreated, amendmentResponse{a})
}

// selectSlots è POST /me/slots/select.
func (h *handlers) selectSlots(w http.ResponseWriter, r *http.Request) error {
	b, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	err = h.svc.SelectSlots(r.Context(), db, identity(r).ID, year, monteore.SlotSelection{
		DateFrom: b["dateFrom"], DateTo: b["dateTo"], DayOfWeek: b["dayOfWeek"], IsActive: b["isActive"],
	})
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, struct {
		OK bool `json:"ok"`
	}{true})
}

// amendments è GET /me/amendments.
func (h *handlers) amendments(w http.ResponseWriter, r *http.Request) error {
	_, year, db, err := h.teacherCall(w, r)
	if err != nil {
		return err
	}
	v, err := h.svc.MyAmendments(r.Context(), db, identity(r).ID, year)
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, v)
}

// academicYears è GET /academic-years.
func (h *handlers) academicYears(w http.ResponseWriter, r *http.Request) error {
	db, err := tenantDB(r)
	if err != nil {
		return err
	}
	u := identity(r)
	v, err := h.svc.AcademicYears(r.Context(), db, u.ID, isAdmin(u))
	if err != nil {
		return domainErr(err, central)
	}
	return writeJSON(w, http.StatusOK, v)
}
