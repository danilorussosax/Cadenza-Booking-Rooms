package monteore

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Generatore "slot del piano → prenotazioni" (monteOreBookingGenerator.js):
// unico punto che crea e annulla le prenotazioni del Monte Ore. Il legame
// slot ↔ prenotazione è monte_ore_slots."bookingId"; generatedBookingIds dei
// pattern è storico e si legge solo nello sblocco.

// Bypass salta alcune regole della validazione delle prenotazioni.
type Bypass struct {
	Quotas, Advance, Duration, PastDates bool
}

// defaultBypass è DEFAULT_BYPASS del generatore: le lezioni del piano non
// consumano quote e non hanno limiti di anticipo, durata o passato.
var defaultBypass = Bypass{Quotas: true, Advance: true, Duration: true, PastDates: true}

// BookingRequest è una prenotazione del piano da validare o creare.
type BookingRequest struct {
	// Owner è il docente: regole, quote e conflitti sono i suoi.
	Owner      auth.User
	RoomID     int64
	Start, End time.Time
	// Type è il tipo della prenotazione ("" = null).
	Type    string
	Purpose *string
	Notes   *string
	// IgnoreBookingID esclude la prenotazione già collegata allo slot.
	IgnoreBookingID *int64
	Bypass          Bypass
}

// Bookings è ciò che il generatore chiede al dominio delle prenotazioni.
// Ogni metodo lavora nella transazione del Monte Ore (tx): se l'operazione
// fallisce dopo, nessuna prenotazione resta creata o annullata.
type Bookings interface {
	// Check valida senza creare (validateBooking della 1.x).
	Check(ctx context.Context, tx pgx.Tx, req BookingRequest) (booking.Result, error)
	// Create crea una prenotazione confermata con origine monte_ore, senza
	// mail (lifecycle.book della 1.x con status 'confirmed').
	Create(ctx context.Context, tx pgx.Tx, req BookingRequest) (int64, error)
	// Cancel annulla una prenotazione senza mail e promuove la lista
	// d'attesa (lifecycle.cancel).
	Cancel(ctx context.Context, tx pgx.Tx, bookingID int64, reason string) error
	// CancelMany annulla in blocco senza mail e senza promuovere la lista
	// d'attesa (lifecycle.cancelMany con promote false) e restituisce
	// quante prenotazioni ha davvero annullato.
	CancelMany(ctx context.Context, tx pgx.Tx, bookingIDs []int64, reason string) (int, error)
}

// ErrNoBookings: il Service non ha un generatore configurato.
var ErrNoBookings = errors.New("monteore: Bookings non configurato")

func ownerOf(u *tenantdb.User) (auth.User, error) {
	if u == nil {
		// plan.user null nella 1.x: TypeError, risposta 500.
		return auth.User{}, errors.New("monteore: docente del piano inesistente")
	}
	out := auth.User{ID: int64(u.ID), Email: u.Email, Role: string(u.Role), Status: string(u.Status),
		IsActive: u.IsActive != nil && *u.IsActive, TokenVersion: int64(u.TokenVersion)}
	if u.Matricola != nil {
		out.Matricola = *u.Matricola
	}
	if u.CourseId != nil {
		out.CourseID = ptr(int64(*u.CourseId))
	}
	return out, nil
}

// verdict è l'esito di checkSlot.
type verdict struct {
	valid                 bool
	code, reason, message string
	start, end            time.Time
}

type checkOpts struct {
	bypass         Bypass
	noTeacherCheck bool
}

// checkSlot è checkSlot: validazione della prenotazione dello slot e
// controllo che il docente non abbia già una lezione nella fascia.
func (s *Service) checkSlot(ctx context.Context, tx pgx.Tx, plan *Plan, slot *Slot, o checkOpts) (verdict, error) {
	if s.bookings == nil {
		return verdict{}, ErrNoBookings
	}
	it := s.Time(ctx)
	start, end := it.AtLocal(slot.Date, slot.StartTime), it.AtLocal(slot.Date, slot.EndTime)
	owner, err := ownerOf(plan.User)
	if err != nil {
		return verdict{}, err
	}
	req := BookingRequest{Owner: owner, Start: start, End: end, Type: slot.bookingTypeString(), Bypass: o.bypass}
	if slot.RoomID != nil {
		req.RoomID = *slot.RoomID
	}
	if slot.BookingID != nil {
		req.IgnoreBookingID = ptr(int64(*slot.BookingID))
	}
	res, err := s.bookings.Check(ctx, tx, req)
	if err != nil {
		return verdict{}, err
	}
	if !res.Valid() {
		code := res.Issues[0].Code
		if code == "" {
			code = CodeBookingConflict
		}
		reason := res.Issues[0].Message
		if reason == "" {
			reason = "validation_failed"
		}
		return verdict{code: code, reason: reason,
			message: fmt.Sprintf("%s %s: %s", slot.Date, slot.StartTime, strings.Join(res.Messages(), "; "))}, nil
	}
	if !o.noTeacherCheck {
		var exclude *int32
		if slot.BookingID != nil {
			exclude = slot.BookingID
		}
		_, err := tenantdb.New(tx).MoTeacherOverlap(ctx, tenantdb.MoTeacherOverlapParams{
			UserID: plan.User.ID, EndTime: end, StartTime: start, ExcludeID: exclude,
		})
		switch {
		case err == nil:
			return verdict{code: CodeBookingConflict, reason: "teacher_overlap",
				message: slot.Date + ": il docente ha già una lezione in questa fascia"}, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return verdict{}, err
		}
	}
	return verdict{valid: true, start: start, end: end}, nil
}

// checkBooking è checkBooking del workflow: un esito negativo è un errore.
func (s *Service) checkBooking(ctx context.Context, tx pgx.Tx, plan *Plan, slot *Slot) error {
	v, err := s.checkSlot(ctx, tx, plan, slot, checkOpts{bypass: defaultBypass})
	if err != nil {
		return err
	}
	if !v.valid {
		return failCode(v.message, v.code)
	}
	return nil
}

// saveSlot è MonteOreSlot.update({ ...slot }, { where: { id } }): tutti i
// campi dello slot risolto.
func (s *Service) saveSlot(ctx context.Context, q *tenantdb.Queries, slot *Slot, bookingID *int32) error {
	date, ok := parseDay(slot.Date)
	if !ok {
		return fmt.Errorf("monteore: data dello slot non valida %q", slot.Date)
	}
	room, err := roomParam(slot.RoomID)
	if err != nil {
		return err
	}
	id, ok := int32Of(slot.ID)
	if !ok {
		return fmt.Errorf("monteore: slot %d non salvato", slot.ID)
	}
	return q.MoSaveSlot(ctx, tenantdb.MoSaveSlotParams{
		ScheduleID: slot.ScheduleID, Date: date, DayOfWeek: int32(slot.DayOfWeek),
		StartTime: slot.StartTime, EndTime: slot.EndTime, IsActive: slot.IsActive, IsLocked: slot.IsLocked,
		LockReason: slot.LockReason, OriginalActive: slot.OriginalActive, BookingID: bookingID,
		RoomID: room, BookingType: textParam(slot.BookingType), Purpose: textParam(slot.Purpose),
		Now: s.now(), ID: id,
	})
}

// roomParam converte l'aula per una colonna integer.
func roomParam(id *int64) (*int32, error) {
	if id == nil {
		return nil, nil
	}
	if *id < math.MinInt32 || *id > math.MaxInt32 {
		return nil, fmt.Errorf("monteore: aula %d fuori dall'intervallo di integer", *id)
	}
	v := int32(*id)
	return &v, nil
}

// textParam è il valore JSON scritto in una colonna di testo (null → NULL).
func textParam(v any) *string {
	if v == nil {
		return nil
	}
	s := jsString(v)
	return &s
}

// reconcileOpts sono le opzioni di reconcile.
type reconcileOpts struct {
	changed      idSet // nil = tutti gli slot
	cancelReason string
}

// reconcile è reconcile del generatore con onConflict 'fail' e
// cancelExisting true (l'unico uso del workflow con calendario): annulla le
// prenotazioni collegate agli slot toccati e le ricrea per gli slot attivi;
// un conflitto fa fallire tutto. Restituisce le prenotazioni create.
func (s *Service) reconcile(ctx context.Context, tx pgx.Tx, plan *Plan, slots []*Slot, o reconcileOpts) (int, error) {
	if s.bookings == nil {
		return 0, ErrNoBookings
	}
	q := tenantdb.New(tx)
	reason := o.cancelReason
	if reason == "" {
		reason = "Revisione monte ore"
	}
	var changed []*Slot
	for _, sl := range slots {
		if o.changed == nil || o.changed[sl.ID] {
			changed = append(changed, sl)
		}
	}
	now := s.now()
	for _, sl := range changed {
		if sl.BookingID == nil {
			continue
		}
		b, err := optional(q.MoBookingByID(ctx, *sl.BookingID))
		if err != nil {
			return 0, err
		}
		if b == nil || b.UserId != plan.Proposal.UserId {
			return 0, fail("Collegamento prenotazione non valido")
		}
		if o.changed != nil && pastBooking(b.CheckedInAt, b.StartTime, now) {
			return 0, failCode("Una prenotazione svolta richiede rettifica amministrativa", CodePastSlot)
		}
		if b.Status != nil && (*b.Status == tenantdb.EnumBookingsStatusConfirmed || *b.Status == tenantdb.EnumBookingsStatusPendingApproval) {
			if err := s.bookings.Cancel(ctx, tx, int64(b.ID), reason); err != nil {
				return 0, err
			}
		}
	}
	created := 0
	for _, sl := range changed {
		if !sl.IsActive {
			if err := s.saveSlot(ctx, q, sl, nil); err != nil {
				return 0, err
			}
			continue
		}
		v, err := s.checkSlot(ctx, tx, plan, sl, checkOpts{bypass: defaultBypass})
		if err != nil {
			return 0, err
		}
		if !v.valid {
			return 0, failCode(v.message, v.code)
		}
		req := BookingRequest{Start: v.start, End: v.end, Type: sl.bookingTypeString(), Bypass: defaultBypass}
		req.Owner, _ = ownerOf(plan.User)
		if sl.RoomID != nil {
			req.RoomID = *sl.RoomID
		}
		if p, ok := sl.Purpose.(string); ok {
			req.Purpose = &p
		} else if sl.Purpose != nil {
			req.Purpose = textParam(sl.Purpose)
		}
		if sc := plan.schedule(sl.ScheduleID); sc != nil && sc.Notes != nil && *sc.Notes != "" {
			req.Notes = sc.Notes
		}
		if sl.BookingID != nil {
			req.IgnoreBookingID = ptr(int64(*sl.BookingID))
		}
		id, err := s.bookings.Create(ctx, tx, req)
		if err != nil {
			return 0, err
		}
		bid, _ := int32Of(id)
		if err := s.saveSlot(ctx, q, sl, &bid); err != nil {
			return 0, err
		}
		created++
	}
	return created, nil
}

// releasePlan è releasePlan: annulla le prenotazioni future, confermate e
// senza check-in del piano (anche quelle storiche in generatedBookingIds) e
// azzera il legame degli slot rimasti senza prenotazione. Non promuove la
// lista d'attesa, come l'update di massa della 1.x.
func (s *Service) releasePlan(ctx context.Context, tx pgx.Tx, proposalID int32, reason string) (int, error) {
	if s.bookings == nil {
		return 0, ErrNoBookings
	}
	q := tenantdb.New(tx)
	slots, err := q.MoSlots(ctx, proposalID)
	if err != nil {
		return 0, err
	}
	schedules, err := q.MoSchedules(ctx, proposalID)
	if err != nil {
		return 0, err
	}
	seen := map[int32]bool{}
	var all []int32
	add := func(id int32) {
		if !seen[id] {
			seen[id] = true
			all = append(all, id)
		}
	}
	var linked []tenantdb.MonteOreSlot
	for _, sl := range slots {
		if sl.BookingId != nil {
			linked = append(linked, sl)
			add(*sl.BookingId)
		}
	}
	legacy := make([][]any, len(schedules))
	for i, sc := range schedules {
		if arr, ok := parseArray(sc.GeneratedBookingIds); ok {
			legacy[i] = arr
			for _, v := range arr {
				if isInteger(v) && math.Abs(v.(float64)) <= math.MaxInt32 {
					add(int32(v.(float64)))
				}
			}
		}
	}
	if len(all) == 0 {
		return 0, nil
	}
	ids, err := q.MoBookingsToRelease(ctx, tenantdb.MoBookingsToReleaseParams{Ids: all, Now: s.now()})
	if err != nil {
		return 0, err
	}
	toCancel := make([]int64, len(ids))
	for i, id := range ids {
		toCancel[i] = int64(id)
	}
	cleared := 0
	if len(toCancel) > 0 {
		if cleared, err = s.bookings.CancelMany(ctx, tx, toCancel, reason); err != nil {
			return 0, err
		}
	}
	survivors, err := q.MoConfirmedBookingIDs(ctx, all)
	if err != nil {
		return 0, err
	}
	alive := map[int32]bool{}
	for _, id := range survivors {
		alive[id] = true
	}
	var orphaned []int32
	for _, sl := range linked {
		if !alive[*sl.BookingId] {
			orphaned = append(orphaned, sl.ID)
		}
	}
	if len(orphaned) > 0 {
		if err := q.MoClearSlotBookings(ctx, tenantdb.MoClearSlotBookingsParams{Now: s.now(), Ids: orphaned}); err != nil {
			return 0, err
		}
	}
	for i, sc := range schedules {
		if len(legacy[i]) == 0 {
			continue
		}
		kept := []any{}
		for _, v := range legacy[i] {
			if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) <= math.MaxInt32 && alive[int32(f)] {
				kept = append(kept, v)
			}
		}
		if _, err := q.MoSaveSchedule(ctx, tenantdb.MoSaveScheduleParams{
			RoomID: sc.RoomId, DayOfWeek: sc.DayOfWeek, StartTime: sc.StartTime, EndTime: sc.EndTime,
			BookingType: sc.BookingType, Purpose: sc.Purpose, Notes: sc.Notes, ExcludeDates: sc.ExcludeDates,
			GeneratedBookingIds: []byte(StringifyJS(kept)), Now: s.now(), ID: sc.ID,
		}); err != nil {
			return 0, err
		}
	}
	return cleared, nil
}

// parseArray restituisce gli elementi di una colonna JSON se è un array.
func parseArray(raw []byte) ([]any, bool) {
	v, err := ParseJS(raw)
	if err != nil {
		return nil, false
	}
	arr, ok := v.([]any)
	return arr, ok
}
