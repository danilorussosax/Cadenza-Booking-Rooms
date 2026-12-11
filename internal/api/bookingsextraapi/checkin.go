package bookingsextraapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// checkInConfigJSON è { earlyMinutes, graceMinutes }.
type checkInConfigJSON struct {
	EarlyMinutes int `json:"earlyMinutes"`
	GraceMinutes int `json:"graceMinutes"`
}

func (h *handlers) checkInConfig() checkInConfigJSON {
	return checkInConfigJSON{EarlyMinutes: h.thr.EarlyMinutes, GraceMinutes: h.thr.GraceMinutes}
}

// checkIn è POST /api/bookings/{id}/checkin: solo il proprietario (anche un
// admin riceve 403 sulle prenotazioni altrui), prenotazione confermata e
// senza check-in, aula che lo richiede, QR uguale a quello attuale dell'aula
// (obbligatorio salvo per l'admin approvato), rete d'istituto se richiesta, dentro la finestra. La
// scrittura è un UPDATE condizionale: due check-in concorrenti non passano
// entrambi (409 ALREADY_CHECKED_IN al secondo).
func (h *handlers) checkIn(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := tenantdb.New(db)
	user := configkit.Identity(r)

	bk, err := loadBooking(ctx, q, pathID(r, "id"))
	if err != nil {
		return err
	}
	if bk == nil {
		return apierror.New(apierror.CodeNotFound, "Prenotazione non trovata", apierror.WithStatus(http.StatusNotFound))
	}
	if int64(bk.UserId) != user.ID {
		return apierror.New(apierror.CodeForbidden, "Non autorizzato", apierror.WithStatus(http.StatusForbidden))
	}
	if bk.CheckedInAt != nil {
		return apierror.New(apierror.CodeAlreadyCheckedIn, "Check-in già effettuato",
			apierror.WithStatus(http.StatusConflict), apierror.WithExtra("checkedInAt", jsonx.NewTime(*bk.CheckedInAt)))
	}
	if statusString(bk.Status) != lifecycle.StatusConfirmed {
		return apierror.New(apierror.CodeCheckinInvalidStatus, "La prenotazione non è confermata")
	}

	room, err := q.BxCheckInRoom(ctx, bk.RoomId)
	hasRoom := true
	if errors.Is(err, pgx.ErrNoRows) {
		hasRoom = false
	} else if err != nil {
		return err
	}
	if hasRoom && !checkin.Required(room.RequireCheckIn, room.BuildingCheckInDefault) {
		return apierror.New(apierror.CodeCheckinNotRequired, "Il check-in non è richiesto per questa aula")
	}

	// Prova di presenza (qrProofError della 1.x): senza QR passa solo l'admin
	// approvato; un token fornito deve coincidere con quello attuale dell'aula.
	tok := ""
	if s, ok := configkit.StringOf(b["qrToken"]); ok {
		tok = configkit.JSTrim(s)
	}
	var roomToken *string
	if hasRoom {
		roomToken = room.QrToken
	}
	switch checkin.QRProofError(roomToken, tok, user.IsAdmin()) {
	case checkin.QRRequired:
		return apierror.New(apierror.CodeCheckinQRRequired,
			"Per confermare la presenza inquadra il QR-code affisso all'aula",
			apierror.WithStatus(http.StatusForbidden))
	case checkin.QRInvalid:
		return apierror.New(apierror.CodeCheckinInvalidQRToken,
			"QR-code non valido o scaduto: chiedere all'admin di stampare il QR aggiornato")
	}

	if err := h.checkNetwork(r, q); err != nil {
		return err
	}

	now := h.now()
	opens, closes := h.thr.Window(bk.StartTime)
	switch h.thr.PhaseAt(bk.StartTime, now) {
	case checkin.TooEarly:
		return apierror.New(apierror.CodeCheckinTooEarly,
			"Il check-in apre "+itoa(h.thr.EarlyMinutes)+" minuti prima dell'inizio",
			apierror.WithExtra("opensAt", jsonx.NewTime(opens)))
	case checkin.TooLate:
		return apierror.New(apierror.CodeCheckinTooLate,
			"Il check-in si chiude "+itoa(h.thr.GraceMinutes)+" minuti dopo l'inizio",
			apierror.WithExtra("closedAt", jsonx.NewTime(closes)))
	}

	at := configkit.JSMillis(h.now())
	ok, err := lifecycle.MarkCheckedIn(ctx, db, int64(bk.ID), at)
	if err != nil {
		return err
	}
	if !ok {
		return apierror.New(apierror.CodeAlreadyCheckedIn, "Check-in già effettuato", apierror.WithStatus(http.StatusConflict))
	}
	// Come la 1.x: la prenotazione letta prima, con il solo checkedInAt
	// aggiornato (updatedAt resta quello letto).
	bk.CheckedInAt = &at
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"booking": newBooking(*bk),
		"message": "Check-in registrato",
	})
}

// checkNetwork applica checkInRequireInstituteNetwork del primo istituto:
// l'IP del client deve cadere in uno dei CIDR (lista vuota → nessuno).
func (h *handlers) checkNetwork(r *http.Request, q *tenantdb.Queries) error {
	inst, err := q.BxInstituteNetwork(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !inst.CheckInRequireInstituteNetwork {
		return nil
	}
	var cidrs []string
	var raw []json.RawMessage
	if json.Unmarshal(inst.InstituteNetworkCidrs, &raw) == nil {
		for _, c := range raw {
			cidrs = append(cidrs, configkit.ToString(c))
		}
	}
	ip := h.clientIP(r)
	if len(cidrs) == 0 || !checkin.IPInCIDRList(ip, cidrs) {
		var shown any
		if n := checkin.NormalizeIP(ip); n != "" {
			shown = n
		}
		return apierror.New(apierror.CodeCheckinNetworkRestricted, "Check-in consentito solo dalla rete d'istituto",
			apierror.WithStatus(http.StatusForbidden), apierror.WithExtra("clientIp", shown))
	}
	return nil
}

// checkInCandidates è GET /api/bookings/checkin-candidates?roomId=: le
// prenotazioni confermate dell'utente in quell'aula che iniziano fra
// GhostCutoff e 24 ore avanti. Aula con il check-in spento → lista vuota e
// roomCheckInDisabled.
func (h *handlers) checkInCandidates(w http.ResponseWriter, r *http.Request) error {
	query := configkit.Query(r)
	f, ok := configkit.Number(query["roomId"])
	if !ok || f == 0 {
		return apierror.New(apierror.CodeValidationFailed, "roomId mancante")
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	q := tenantdb.New(db)
	cfg := h.checkInConfig()
	roomID, valid := jsNumberID(f)
	if !valid {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"bookings": []any{}, "config": cfg})
	}
	room, err := q.BxCheckInRoom(ctx, roomID)
	switch {
	case err == nil:
		if !checkin.Required(room.RequireCheckIn, room.BuildingCheckInDefault) {
			return configkit.WriteJSON(w, http.StatusOK, map[string]any{
				"bookings": []any{}, "roomCheckInDisabled": true, "config": cfg,
			})
		}
	case !errors.Is(err, pgx.ErrNoRows):
		return err
	}
	from, to := h.thr.CandidateRange(h.now())
	rows, err := q.BxCheckInCandidates(ctx, tenantdb.BxCheckInCandidatesParams{
		RoomID: roomID, UserID: int32(configkit.Identity(r).ID), FromTime: from, ToTime: to,
	})
	if err != nil {
		return err
	}
	list, err := withRooms(ctx, q, rows)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"bookings": list, "config": cfg})
}

// ---------------------------------------------------------------------------
// Approvazioni: elenchi e conteggio
// ---------------------------------------------------------------------------

// pending è GET /api/bookings/pending (admin): richieste in attesa per data
// di creazione, con user (id, nome, email, ruolo, matricola) e room.
func (h *handlers) pending(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := q.BxPendingBookings(ctx)
	if err != nil {
		return err
	}
	withRoom, err := withRooms(ctx, q, rows)
	if err != nil {
		return err
	}
	ids := make([]int32, 0, len(rows))
	for _, b := range rows {
		ids = append(ids, b.UserId)
	}
	users, err := q.BxUsersByIDs(ctx, unique(ids))
	if err != nil {
		return err
	}
	byID := map[int32]*pendingUserJSON{}
	for _, u := range users {
		byID[u.ID] = &pendingUserJSON{ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Email: u.Email, Role: u.Role, Matricola: u.Matricola}
	}
	out := make([]pendingBookingJSON, len(rows))
	for i, b := range withRoom {
		out[i] = pendingBookingJSON{bookingJSON: b.bookingJSON, User: byID[rows[i].UserId], Room: b.Room}
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"bookings": out})
}

// pendingCount è GET /api/bookings/pending/count (admin).
func (h *handlers) pendingCount(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	n, err := q.BxCountPending(r.Context())
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"count": n})
}

// minePending è GET /api/bookings/mine/pending: le proprie in attesa, per
// inizio, con room.
func (h *handlers) minePending(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := q.BxMyPendingBookings(ctx, int32(configkit.Identity(r).ID))
	if err != nil {
		return err
	}
	list, err := withRooms(ctx, q, rows)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"bookings": list})
}

// ---------------------------------------------------------------------------
// Attrezzi
// ---------------------------------------------------------------------------

// loadBooking legge la prenotazione (non cancellata logicamente); nil se
// non esiste.
func loadBooking(ctx context.Context, q *tenantdb.Queries, id int32) (*tenantdb.Booking, error) {
	if id <= 0 {
		return nil, nil
	}
	b, err := q.LifecycleBookingByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

// withRooms aggiunge l'include room (+ building) a ogni prenotazione, con
// due query in tutto.
func withRooms(ctx context.Context, q *tenantdb.Queries, rows []tenantdb.Booking) ([]bookingWithRoomJSON, error) {
	ids := make([]int32, 0, len(rows))
	for _, b := range rows {
		ids = append(ids, b.RoomId)
	}
	rooms, buildings, err := loadRooms(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := make([]bookingWithRoomJSON, len(rows))
	for i, b := range rows {
		out[i] = bookingWithRoomJSON{bookingJSON: newBooking(b)}
		if rm, ok := rooms[b.RoomId]; ok {
			out[i].Room = newRoom(&rm, buildingOf(buildings, rm.BuildingId))
		}
	}
	return out, nil
}

// loadRooms legge aule ed edifici (non cancellati) per id.
func loadRooms(ctx context.Context, q *tenantdb.Queries, ids []int32) (map[int32]tenantdb.Room, map[int32]tenantdb.Building, error) {
	rooms := map[int32]tenantdb.Room{}
	buildings := map[int32]tenantdb.Building{}
	if len(ids) == 0 {
		return rooms, buildings, nil
	}
	rs, err := q.BxRoomsByIDs(ctx, unique(ids))
	if err != nil {
		return nil, nil, err
	}
	bids := make([]int32, 0, len(rs))
	for _, r := range rs {
		rooms[r.ID] = r
		bids = append(bids, r.BuildingId)
	}
	if len(bids) > 0 {
		bs, err := q.BxBuildingsByIDs(ctx, unique(bids))
		if err != nil {
			return nil, nil, err
		}
		for _, b := range bs {
			buildings[b.ID] = b
		}
	}
	return rooms, buildings, nil
}

func buildingOf(m map[int32]tenantdb.Building, id int32) *tenantdb.Building {
	if b, ok := m[id]; ok {
		return &b
	}
	return nil
}

func unique(ids []int32) []int32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func statusString(s *tenantdb.EnumBookingsStatus) string {
	if s == nil {
		return ""
	}
	return string(*s)
}
