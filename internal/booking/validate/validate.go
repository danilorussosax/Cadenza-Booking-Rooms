// Package validate porta nella 2.0 le regole di prenotazione della 1.x:
//
//   - Validator implementa booking.Validator: è validateBooking di
//     services/bookingValidator.js con le regole pure di bookingRules.js;
//   - Suggester implementa booking.Suggester: è findAlternatives di
//     services/bookingSuggestions.js.
//
// L'obiettivo è la parità: stessi rifiuti, stessi messaggi, stessi codici,
// nello stesso ordine. Per questo il pacchetto riproduce anche le semantiche
// JavaScript da cui i messaggi dipendono (toFixed, null nei confronti, campi
// JSON non array, ore locali di dayjs): vedi js.go. Il test opt-in
// TestIntegrazioneConfronto1x* confronta i due lati sullo stesso database.
//
// Dove la 1.x non ordina (quote, eccezioni, prenotazioni vicine per
// l'intervallo minimo) l'ordine è quello fisico delle righe, lo stesso che la
// 1.x ottiene dai suoi piani: vedi queries/tenant/booking_validate.sql. I
// conteggi orari usano una sola lettura delle prenotazioni dell'utente invece
// di una per periodo, quota ed eccezione: stesso risultato, meno round trip.
//
// Differenze volute:
//   - "+1 giorno" delle alternative tiene l'ora locale dell'istituto, come la
//     1.x con il processo Node nel fuso dell'istituto; con il processo in UTC
//     la 1.x somma 24 ore e a cavallo del cambio dell'ora sbaglia di un'ora;
//   - un id di aula o di prenotazione fuori dall'intervallo di integer è
//     un'aula inesistente o un'esclusione senza effetto (nella 1.x un errore
//     500 di PostgreSQL).
package validate

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Codici stabili dei rifiuti (gli altri motivi della 1.x hanno code null).
const (
	CodeBookingConflict        = "BOOKING_CONFLICT"
	CodeUserLogicalConflict    = "USER_LOGICAL_CONFLICT"
	CodeMinIntervalViolated    = "MIN_INTERVAL_VIOLATED"
	CodeQuotaExceededGlobal    = "QUOTA_EXCEEDED_GLOBAL"
	CodeQuotaExceededRoomType  = "QUOTA_EXCEEDED_ROOM_TYPE"
	CodeQuotaExceededEquipment = "QUOTA_EXCEEDED_EQUIPMENT_TYPE"
	CodeQuotaExceededRoom      = "QUOTA_EXCEEDED_ROOM"
	CodeQuotaExceededBuilding  = "QUOTA_EXCEEDED_BUILDING"
)

// defaultCapacityForSimilarity è la capienza minima delle aule simili quando
// l'aula richiesta non la indica (sourceRoom.capacity ?? 1).
const defaultCapacityForSimilarity = 1

var defaultLoc = mustLoadLocation(tenancy.DefaultTimeZone)

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Option configura Validator e Suggester.
type Option func(*Validator)

// WithClock sostituisce l'orologio (institutionTime.now della 1.x): per i
// test o per allineare più validazioni allo stesso istante.
func WithClock(now func() time.Time) Option {
	return func(v *Validator) {
		if now != nil {
			v.now = now
		}
	}
}

// WithLocation impone il fuso dell'istituto. Senza, il fuso è quello del
// tenant nel contesto (tenancy.FromContext) o, in mancanza, Europe/Rome.
func WithLocation(loc *time.Location) Option {
	return func(v *Validator) { v.loc = loc }
}

// Validator applica le regole della 1.x. È senza stato e sicuro per l'uso
// concorrente; ogni chiamata a Validate rilegge regole e quote. Per una serie
// di validazioni nella stessa transazione usare Batch.
type Validator struct {
	now func() time.Time
	loc *time.Location
}

var _ booking.Validator = (*Validator)(nil)

// New crea un Validator con l'orologio di sistema.
func New(opts ...Option) *Validator {
	v := &Validator{now: time.Now}
	for _, o := range opts {
		o(v)
	}
	return v
}

// Validate implementa booking.Validator.
func (v *Validator) Validate(ctx context.Context, db tenantdb.DBTX, req booking.Request) (booking.Result, error) {
	return v.validate(ctx, tenantdb.New(db), req, newCache())
}

// Batch restituisce un validatore che condivide fra le chiamate regola,
// quote, eccezioni, aule e liste di aule per ambito (createValidationCache
// della 1.x): da usare per le N occorrenze di una ricorrenza nella stessa
// transazione, evitando di rileggere ogni volta gli stessi dati. Le
// prenotazioni sono sempre rilette. Non va conservato oltre la transazione.
func (v *Validator) Batch() *Batch { return &Batch{v: v, c: newCache()} }

// Batch è un Validator con cache condivisa; vedi Validator.Batch.
type Batch struct {
	v *Validator
	c *cache
}

var _ booking.Validator = (*Batch)(nil)

// Validate implementa booking.Validator con la cache del lotto.
func (b *Batch) Validate(ctx context.Context, db tenantdb.DBTX, req booking.Request) (booking.Result, error) {
	return b.v.validate(ctx, tenantdb.New(db), req, b.c)
}

func (v *Validator) location(ctx context.Context) *time.Location {
	if v.loc != nil {
		return v.loc
	}
	if t, ok := tenancy.FromContext(ctx); ok && t.TimeZone() != nil {
		return t.TimeZone()
	}
	return defaultLoc
}

func only(msg string) booking.Result {
	return booking.Result{Issues: []booking.Issue{{Message: msg}}}
}

func int32Of(n int64) (int32, bool) {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, false
	}
	return int32(n), true
}

// ignoreID è ignoreBookingId della 1.x: 0 o assente non escludono nulla.
func ignoreID(req booking.Request) *int32 {
	if req.IgnoreBookingID == nil || *req.IgnoreBookingID == 0 {
		return nil
	}
	id, ok := int32Of(*req.IgnoreBookingID)
	if !ok {
		return nil // nessuna prenotazione ha quell'id
	}
	return &id
}

// validate è validateBooking della 1.x, con lo stesso ordine dei controlli.
func (v *Validator) validate(ctx context.Context, q *tenantdb.Queries, req booking.Request, c *cache) (booking.Result, error) {
	it := instTime{loc: v.location(ctx)}
	user := req.User
	var issues []booking.Issue
	push := func(msg, code string) { issues = append(issues, booking.Issue{Message: msg, Code: code}) }

	if req.Start.IsZero() || req.End.IsZero() {
		return only("Date non valide"), nil
	}
	start, end := jsMillis(req.Start), jsMillis(req.End)
	now := jsMillis(v.now())

	issues = append(issues, endAfterStartIssues(start, end)...)
	issues = append(issues, notInPastIssues(start, now, req.BypassPastDates)...)

	// ---- Aula ----
	roomID, ok := int32Of(req.RoomID)
	var room *tenantdb.Room
	if ok {
		var err error
		if room, err = c.getRoom(ctx, q, roomID); err != nil {
			return booking.Result{}, fmt.Errorf("validate: aula: %w", err)
		}
	}
	if room == nil {
		return only("Aula non trovata"), nil
	}
	if room.IsBookable == nil || !*room.IsBookable {
		push("Questa aula non è prenotabile", "")
	}

	// ---- Ruoli e corsi ammessi dall'aula ----
	if roles, ok := jsonArray(room.AllowedRoles); ok && len(roles) > 0 && !includesString(roles, user.Role) {
		push(fmt.Sprintf("Il tuo ruolo (%s) non può prenotare questa aula", user.Role), "")
	}
	if courses, ok := jsonArray(room.AllowedCourseIds); ok && len(courses) > 0 && user.Role != auth.RoleAdmin &&
		(user.CourseID == nil || *user.CourseID == 0 || !includesNumber(courses, float64(*user.CourseID))) {
		push("Il tuo corso non è abilitato a prenotare questa aula", "")
	}

	// ---- Regola del ruolo ----
	rule, err := c.getRule(ctx, q, user.Role)
	if err != nil {
		return booking.Result{}, fmt.Errorf("validate: regola: %w", err)
	}
	if rule == nil {
		return only("Nessuna regola configurata per il ruolo " + user.Role), nil
	}

	durationMin := minutesDiff(end, start)
	issues = append(issues, durationIssues(durationMin, rule, req.Type, req.BypassDuration)...)
	issues = append(issues, advanceIssues(it, start, now, rule, req.BypassAdvance)...)
	issues = append(issues, allowedWindowIssues(it, start, end, rule)...)

	// ---- Conflitti: aula occupata, utente in un'altra aula, attive ----
	userID, ok := int32Of(user.ID)
	if !ok {
		return booking.Result{}, fmt.Errorf("validate: id utente %d fuori intervallo", user.ID)
	}
	ign := ignoreID(req)
	checks, err := q.ValBookingChecks(ctx, tenantdb.ValBookingChecksParams{
		RoomID: room.ID, StartTime: start, EndTime: end, IgnoreID: ign, UserID: userID, Now: now,
	})
	if err != nil {
		return booking.Result{}, fmt.Errorf("validate: conflitti: %w", err)
	}
	if checks.RoomConflict {
		push("Aula già prenotata in questa fascia oraria", CodeBookingConflict)
	}
	// Bypassato per l'admin che prenota per altri e per il generatore del
	// monte ore (bypassQuotas).
	if !req.BypassQuotas && checks.UserOverlap {
		push("Hai già una prenotazione in un'altra aula in questa fascia oraria", CodeUserLogicalConflict)
	}

	// Gli admin e chi ha bypassQuotas saltano i limiti quantitativi.
	if user.Role == auth.RoleAdmin || req.BypassQuotas {
		return booking.Result{Issues: issues}, nil
	}

	if float64(checks.ActiveCount) >= jsIntNum(rule.MaxActiveBookings) {
		push("Hai raggiunto il limite di "+jsIntStr(rule.MaxActiveBookings)+" prenotazioni attive", "")
	}

	// Una sola lettura copre settimana ISO, giorno e mese della prenotazione.
	p := periodsOf(it, start)
	rows, err := q.ValUserBookingsStartingIn(ctx, tenantdb.ValUserBookingsStartingInParams{
		UserID: userID, FromTime: p.from(), ToTime: p.to(), IgnoreID: ign,
	})
	if err != nil {
		return booking.Result{}, fmt.Errorf("validate: prenotazioni dell'utente: %w", err)
	}
	ub := userBookings(rows)

	// ---- Ore nella settimana ISO ----
	minutesThisWeek := ub.minutes(p.weekStart, p.weekEnd, nil)
	if float64(minutesThisWeek+durationMin) > jsIntNum(rule.MaxHoursPerWeek)*60 {
		push("Limite settimanale superato: max "+jsIntStr(rule.MaxHoursPerWeek)+"h, "+
			"già prenotate "+jsToFixed1(float64(minutesThisWeek)/60)+"h", "")
	}

	// ---- Ore nel giorno ----
	minutesThisDay := ub.minutes(p.dayStart, p.dayEnd, nil)
	if float64(minutesThisDay+durationMin) > jsIntNum(rule.MaxHoursPerDay)*60 {
		push("Limite giornaliero superato: max "+jsIntStr(rule.MaxHoursPerDay)+"h al giorno", "")
	}

	// ---- Intervallo minimo fra prenotazioni ----
	if rule.MinIntervalBetweenBookingsMinutes != nil && *rule.MinIntervalBetweenBookingsMinutes > 0 {
		cooldown := int64(*rule.MinIntervalBetweenBookingsMinutes)
		nearby, err := q.ValUserBookingsNear(ctx, tenantdb.ValUserBookingsNearParams{
			UserID:      userID,
			WindowStart: start.Add(-time.Duration(cooldown) * time.Minute),
			WindowEnd:   end.Add(time.Duration(cooldown) * time.Minute),
			IgnoreID:    ign,
		})
		if err != nil {
			return booking.Result{}, fmt.Errorf("validate: intervallo minimo: %w", err)
		}
		for _, b := range nearby {
			bStart, bEnd := jsMillis(b.StartTime), jsMillis(b.EndTime)
			// Le sovrapposizioni vere sono già BOOKING_CONFLICT o
			// USER_LOGICAL_CONFLICT: qui conta solo il distacco.
			if bStart.Before(end) && bEnd.After(start) {
				continue
			}
			var gap int64
			if !bEnd.After(start) {
				gap = minutesDiff(start, bEnd)
			} else {
				gap = minutesDiff(bStart, end)
			}
			if gap < cooldown {
				push(fmt.Sprintf("Devono passare almeno %d minuti tra una prenotazione e l'altra (gap attuale: %d min)",
					cooldown, gap), CodeMinIntervalViolated)
				break
			}
		}
	}

	// ---- Quote per risorsa ----
	quotaIssues, err := v.checkResourceQuotas(ctx, q, c, it, user, room, durationMin, start, p, ub)
	if err != nil {
		return booking.Result{}, err
	}
	issues = append(issues, quotaIssues...)

	// ---- Eccezioni (block / time_window) ----
	exceptions, err := c.getExceptions(ctx, q, user.Role)
	if err != nil {
		return booking.Result{}, fmt.Errorf("validate: eccezioni: %w", err)
	}
	for i := range exceptions {
		exc := &exceptions[i]
		if exc.RoomId != nil && *exc.RoomId != room.ID {
			continue
		}
		if !exceptionAppliesToDate(it, exc, start) {
			continue
		}
		switch exc.Kind {
		case tenantdb.EnumBookingRuleExceptionsKindBlock:
			if overlapsWindow(it, start, end, exc.StartTime, exc.EndTime) {
				push("Prenotazione non consentita: "+exc.Name, "")
			}
		case tenantdb.EnumBookingRuleExceptionsKindTimeWindow:
			newMins := minutesInsideWindow(it, start, end, exc.StartTime, exc.EndTime)
			if newMins == 0 {
				continue
			}
			// Eccezione per un'aula: contano solo le ore in quell'aula.
			var inRoom map[int32]bool
			if exc.RoomId != nil {
				inRoom = map[int32]bool{*exc.RoomId: true}
			}
			already := 0.0
			for _, b := range ub.between(p.dayStart, p.dayEnd, inRoom) {
				already += minutesInsideWindow(it, b.start, b.end, exc.StartTime, exc.EndTime)
			}
			maxH := 0.0
			if exc.MaxHoursInWindow != nil && !math.IsNaN(*exc.MaxHoursInWindow) {
				maxH = *exc.MaxHoursInWindow
			}
			limit := jsRound(maxH * 60)
			if already+newMins > limit {
				win := ""
				if jsTruthyStr(exc.StartTime) && jsTruthyStr(exc.EndTime) {
					win = " (" + *exc.StartTime + "-" + *exc.EndTime + ")"
				}
				push(exc.Name+win+": max "+jsFloatStr(exc.MaxHoursInWindow)+"h, "+
					"già prenotate "+jsToFixed1(already/60)+"h", "")
			}
		}
	}

	return booking.Result{Issues: issues}, nil
}

// periods sono i confini (estremi inclusi) dei periodi della prenotazione.
type periods struct {
	weekStart, weekEnd   time.Time
	dayStart, dayEnd     time.Time
	monthStart, monthEnd time.Time
}

func periodsOf(it instTime, start time.Time) periods {
	return periods{
		weekStart: it.startOfIsoWeek(start), weekEnd: it.endOfIsoWeek(start),
		dayStart: it.startOfDay(start), dayEnd: it.endOfDay(start),
		monthStart: it.startOfMonth(start), monthEnd: it.endOfMonth(start),
	}
}

func (p periods) from() time.Time {
	if p.monthStart.Before(p.weekStart) {
		return p.monthStart
	}
	return p.weekStart
}

func (p periods) to() time.Time {
	if p.monthEnd.After(p.weekEnd) {
		return p.monthEnd
	}
	return p.weekEnd
}

type userBooking struct {
	roomID int32
	// rawStart è l'inizio con la precisione del database, per i filtri di
	// periodo (in SQL nella 1.x); start/end sono troncati al millisecondo come
	// le Date della 1.x, per le durate.
	rawStart   time.Time
	start, end time.Time
}

type userBookingList []userBooking

func userBookings(rows []tenantdb.ValUserBookingsStartingInRow) userBookingList {
	out := make(userBookingList, len(rows))
	for i, r := range rows {
		out[i] = userBooking{roomID: r.RoomId, rawStart: r.StartTime, start: jsMillis(r.StartTime), end: jsMillis(r.EndTime)}
	}
	return out
}

// between: prenotazioni che iniziano in [from, to], nelle aule indicate
// (nil = tutte).
func (l userBookingList) between(from, to time.Time, rooms map[int32]bool) userBookingList {
	var out userBookingList
	for _, b := range l {
		if b.rawStart.Before(from) || b.rawStart.After(to) {
			continue
		}
		if rooms != nil && !rooms[b.roomID] {
			continue
		}
		out = append(out, b)
	}
	return out
}

// minutes: somma delle durate in minuti (troncate) di between.
func (l userBookingList) minutes(from, to time.Time, rooms map[int32]bool) int64 {
	var sum int64
	for _, b := range l.between(from, to, rooms) {
		sum += minutesDiff(b.end, b.start)
	}
	return sum
}
