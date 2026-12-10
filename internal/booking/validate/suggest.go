package validate

import (
	"context"
	"fmt"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// MaxSuggestions è il numero massimo di alternative (MAX_SUGGESTIONS).
const MaxSuggestions = 5

// maxSameRoomShifts lascia posto ad almeno un'alternativa in un'altra aula o
// in un altro giorno (MAX_A della 1.x).
const maxSameRoomShifts = 3

// Motivi delle alternative, come nella 1.x.
const (
	ReasonShifted30After  = "same_room_shifted_30_after"
	ReasonShifted30Before = "same_room_shifted_30_before"
	ReasonShifted60After  = "same_room_shifted_60_after"
	ReasonShifted60Before = "same_room_shifted_60_before"
	ReasonShifted120After = "same_room_shifted_120_after"
	ReasonSimilarRoom     = "similar_room_same_time"
	ReasonNextDay         = "same_room_next_day"
	ReasonTwoDaysLater    = "same_room_two_days_later"
)

const (
	shiftAfter  = true
	shiftBefore = false
)

// shiftOffsets sono le strategie A*: stessa aula, a gap minuti dopo la fine o
// prima dell'inizio della richiesta.
var shiftOffsets = []struct {
	after  bool
	gap    int
	reason string
}{
	{shiftAfter, 30, ReasonShifted30After},
	{shiftBefore, 30, ReasonShifted30Before},
	{shiftAfter, 60, ReasonShifted60After},
	{shiftBefore, 60, ReasonShifted60Before},
	{shiftAfter, 120, ReasonShifted120After},
}

// dayOffsets sono le strategie C*: stessa aula e ora, giorni dopo.
var dayOffsets = []struct {
	days   int
	reason string
}{
	{1, ReasonNextDay},
	{2, ReasonTwoDaysLater},
}

// Suggester implementa booking.Suggester (findAlternatives della 1.x).
type Suggester struct{ v *Validator }

var _ booking.Suggester = (*Suggester)(nil)

// NewSuggester crea un Suggester; le opzioni sono quelle di New.
func NewSuggester(opts ...Option) *Suggester { return &Suggester{v: New(opts...)} }

// Suggester restituisce un Suggester con l'orologio e il fuso di v.
func (v *Validator) Suggester() *Suggester { return &Suggester{v: v} }

// Alternatives propone fino a MaxSuggestions fasce libere e valide per
// l'utente della richiesta, nell'ordine della 1.x:
//
//	A  stessa aula spostata di +30, -30, +60, -60, +120 minuti (al massimo 3);
//	B  aule prenotabili dello stesso edificio, con capienza almeno pari e
//	   tipo compatibile, stesso orario;
//	C  stessa aula, stesso orario il giorno dopo e (se le alternative sono
//	   meno di 3) due giorni dopo.
//
// Ogni candidata deve essere libera e superare la validazione completa con
// bypassAdvance (e nessun altro bypass: i flag di req sono ignorati, come
// IgnoreBookingID). Un errore di validazione di una candidata la scarta; un
// errore di database fuori dalla validazione è restituito (il chiamante
// risponde con una lista vuota, come findAlternativesWithTimeout).
func (s *Suggester) Alternatives(ctx context.Context, db tenantdb.DBTX, req booking.Request) ([]booking.Suggestion, error) {
	out := []booking.Suggestion{}
	if req.Start.IsZero() || req.End.IsZero() {
		return out, nil
	}
	start, end := jsMillis(req.Start), jsMillis(req.End)
	if !end.After(start) {
		return out, nil
	}
	durationMin := minutesDiff(end, start)
	duration := time.Duration(durationMin) * time.Minute
	loc := s.v.location(ctx)

	q := tenantdb.New(db)
	c := newCache() // condivisa fra le candidate, come validationCache
	roomID, ok := int32Of(req.RoomID)
	if !ok {
		return out, nil
	}
	src, err := c.getRoom(ctx, q, roomID)
	if err != nil {
		return nil, fmt.Errorf("validate: alternative: aula: %w", err)
	}
	if src == nil {
		return out, nil
	}

	seen := map[string]bool{}
	pushIfValid := func(roomID int32, cs, ce time.Time, reason string) error {
		if len(out) >= MaxSuggestions {
			return nil
		}
		key := fmt.Sprintf("%d|%d|%d", roomID, cs.UnixMilli(), ce.UnixMilli())
		if seen[key] {
			return nil
		}
		seen[key] = true
		ok, err := s.candidateValid(ctx, q, c, req, roomID, cs, ce)
		if err != nil {
			return err
		}
		if ok {
			out = append(out, booking.Suggestion{RoomID: int64(roomID), Start: cs, End: ce, Reason: reason})
		}
		return nil
	}

	// ---- A: stessa aula, orario spostato ----
	for _, off := range shiftOffsets {
		if len(out) >= maxSameRoomShifts {
			break
		}
		var cs, ce time.Time
		if off.after {
			cs = end.Add(time.Duration(off.gap) * time.Minute)
			ce = cs.Add(duration)
		} else {
			ce = start.Add(-time.Duration(off.gap) * time.Minute)
			cs = ce.Add(-duration)
		}
		if err := pushIfValid(src.ID, cs, ce, off.reason); err != nil {
			return nil, err
		}
	}

	// ---- B: aula simile, stesso edificio e orario ----
	minCap := int32(defaultCapacityForSimilarity)
	if src.Capacity != nil {
		minCap = *src.Capacity
	}
	similar, err := q.ValSimilarRooms(ctx, tenantdb.ValSimilarRoomsParams{
		BuildingID: src.BuildingId, MinCapacity: minCap, ExcludeID: src.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("validate: alternative: aule simili: %w", err)
	}
	srcType := ""
	if src.Type != nil {
		srcType = string(*src.Type)
	}
	for _, r := range similar {
		if len(out) >= MaxSuggestions {
			break
		}
		if srcType != "" && r.Type != "" && srcType != r.Type {
			continue
		}
		if err := pushIfValid(r.ID, start, end, ReasonSimilarRoom); err != nil {
			return nil, err
		}
	}

	// ---- C: stessa aula, giorni dopo ----
	for _, off := range dayOffsets {
		if len(out) >= MaxSuggestions {
			break
		}
		if off.days == 2 && len(out) >= 3 {
			continue
		}
		cs := addDaysJS(start, off.days, loc)
		if err := pushIfValid(src.ID, cs, cs.Add(duration), off.reason); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// candidateValid è isCandidateValid della 1.x: aula libera e validazione
// completa con bypassAdvance. Solo l'errore del controllo rapido è propagato.
func (s *Suggester) candidateValid(ctx context.Context, q *tenantdb.Queries, c *cache,
	req booking.Request, roomID int32, cs, ce time.Time,
) (bool, error) {
	busy, err := q.ValRoomConflict(ctx, tenantdb.ValRoomConflictParams{RoomID: roomID, StartTime: cs, EndTime: ce})
	if err != nil {
		return false, fmt.Errorf("validate: alternative: aula occupata: %w", err)
	}
	if busy {
		return false, nil
	}
	res, err := s.v.validate(ctx, q, booking.Request{
		User: req.User, RoomID: int64(roomID), Start: cs, End: ce, Type: req.Type, BypassAdvance: true,
	}, c)
	if err != nil {
		return false, nil //nolint:nilerr // la 1.x scarta la candidata (catch → false)
	}
	return res.Valid(), nil
}
