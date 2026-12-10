package gdprapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/authapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
)

// Forma dell'export (exportPayload della 1.x), nello stesso ordine dei campi.
type (
	exportJSON struct {
		GeneratedAt     jsonx.Time          `json:"generatedAt"`
		GdprArticle     string              `json:"gdprArticle"`
		Profile         *authapi.SafeUser   `json:"profile"`
		Bookings        []exportBooking     `json:"bookings"`
		InstrumentLoans []exportLoan        `json:"instrumentLoans"`
		Consents        []consentJSON       `json:"consents"`
		AuditTrail      []exportAuditRecord `json:"auditTrail"`
	}
	exportBooking struct {
		ID        int32       `json:"id"`
		StartTime jsonx.Time  `json:"startTime"`
		EndTime   jsonx.Time  `json:"endTime"`
		Type      *string     `json:"type"`
		Purpose   *string     `json:"purpose"`
		Status    *string     `json:"status"`
		Room      *exportRoom `json:"room"`
		CreatedAt jsonx.Time  `json:"createdAt"`
	}
	exportRoom struct {
		ID       int32           `json:"id"`
		Name     *string         `json:"name"`
		Floor    *string         `json:"floor"`
		Building *exportBuilding `json:"building"`
	}
	exportBuilding struct {
		ID   int32   `json:"id"`
		Name *string `json:"name"`
	}
	exportLoan struct {
		ID         int32             `json:"id"`
		StartDate  string            `json:"startDate"`
		EndDate    string            `json:"endDate"`
		Status     string            `json:"status"`
		Instrument *exportInstrument `json:"instrument"`
		CreatedAt  jsonx.Time        `json:"createdAt"`
	}
	exportInstrument struct {
		ID     int32   `json:"id"`
		Name   *string `json:"name"`
		Family *string `json:"family"`
	}
	exportAuditRecord struct {
		Action     string     `json:"action"`
		TargetType string     `json:"targetType"`
		TargetID   *int32     `json:"targetId"`
		StatusCode int32      `json:"statusCode"`
		Timestamp  jsonx.Time `json:"timestamp"`
	}
)

const gdprArticle = "Art. 20 GDPR — Portabilità dei dati"

// export è GET /export: tutti i dati personali dell'utente in un JSON da
// scaricare (JSON.stringify(payload, null, 2)).
func (h *handlers) export(w http.ResponseWriter, r *http.Request) error {
	u := identity(r)
	uid, err := userID(u)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	out := exportJSON{
		GdprArticle:     gdprArticle,
		Bookings:        []exportBooking{},
		InstrumentLoans: []exportLoan{},
		Consents:        []consentJSON{},
		AuditTrail:      []exportAuditRecord{},
	}

	user, err := q.GdprUser(ctx, uid)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	default:
		safe := authapi.NewSafeUser(user)
		out.Profile = &safe
	}

	bookings, err := q.GdprBookings(ctx, uid)
	if err != nil {
		return err
	}
	for _, b := range bookings {
		eb := exportBooking{
			ID: b.ID, StartTime: jsonx.NewTime(b.StartTime), EndTime: jsonx.NewTime(b.EndTime),
			Purpose: b.Purpose, CreatedAt: jsonx.NewTime(b.CreatedAt),
		}
		if b.Type != nil {
			s := string(*b.Type)
			eb.Type = &s
		}
		if b.Status != nil {
			s := string(*b.Status)
			eb.Status = &s
		}
		if b.RoomID != nil {
			eb.Room = &exportRoom{ID: *b.RoomID, Name: b.RoomName, Floor: b.RoomFloor}
			if b.BuildingID != nil {
				eb.Room.Building = &exportBuilding{ID: *b.BuildingID, Name: b.BuildingName}
			}
		}
		out.Bookings = append(out.Bookings, eb)
	}

	loans, err := q.GdprLoans(ctx, uid)
	if err != nil {
		return err
	}
	for _, l := range loans {
		el := exportLoan{ID: l.ID, StartDate: l.FromDate, EndDate: l.ToDate, Status: l.Status, CreatedAt: jsonx.NewTime(l.CreatedAt)}
		if l.InstrumentID != nil {
			el.Instrument = &exportInstrument{ID: *l.InstrumentID, Name: l.InstrumentName}
			if l.InstrumentFamily != nil {
				f := string(*l.InstrumentFamily)
				el.Instrument.Family = &f
			}
		}
		out.InstrumentLoans = append(out.InstrumentLoans, el)
	}

	consents, err := q.GdprConsents(ctx, uid)
	if err != nil {
		return err
	}
	for _, c := range consents {
		out.Consents = append(out.Consents, consentJSON{c.ConsentType, c.Granted, c.PolicyVersion, jsonx.NewTime(c.CreatedAt)})
	}

	trail, err := q.GdprAuditTrail(ctx, &uid)
	if err != nil {
		return err
	}
	for _, a := range trail {
		out.AuditTrail = append(out.AuditTrail, exportAuditRecord{a.Action, a.TargetType, a.TargetId, a.StatusCode, jsonx.NewTime(a.CreatedAt)})
	}

	now := h.now()
	out.GeneratedAt = jsonx.NewTime(now)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return err
	}
	data := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))

	h.writeAudit(r, "GDPR_EXPORT", http.StatusOK,
		counts("bookings", len(bookings), "loans", len(loans), "consents", len(consents)))

	hd := w.Header()
	hd.Set("Content-Disposition", `attachment; filename="dati-personali-`+itoa64(u.ID)+"-"+
		strconv.FormatInt(now.UnixMilli(), 10)+`.json"`)
	hd.Set("Content-Type", "application/json; charset=utf-8")
	hd.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	return nil
}
