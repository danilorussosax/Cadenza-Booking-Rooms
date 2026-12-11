package publicapi

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsmath"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Fasce orarie di bookingsByHour (services/kioskStats.js).
const (
	hourFrom      = 7
	hourTo        = 23
	minutesPerDay = 24 * 60
)

// StatsBooking è una prenotazione confermata con aula ed edificio (nil se
// cancellati), l'ingresso di ComputeKioskStats.
type StatsBooking struct {
	RoomID       int32
	Start, End   time.Time
	Type         *string // null possibile nella colonna
	Purpose      *string
	Room         *StatsRoom
	BuildingName *string
}

// StatsRoom è l'aula di una prenotazione.
type StatsRoom struct {
	ID   int32
	Name string
}

// KioskStats è la risposta di GET /api/public/stats.
type KioskStats struct {
	Timestamp      jsonx.Time       `json:"timestamp"`
	Today          todayStats       `json:"today"`
	Week           weekStats        `json:"week"`
	TopRooms       []topRoom        `json:"topRooms"`
	ByType         []typeCount      `json:"byType"`
	BookingsByHour []hourCount      `json:"bookingsByHour"`
	NextConcert    *nextConcertJSON `json:"nextConcert"`
}

type todayStats struct {
	Bookings     int             `json:"bookings"`
	InUse        int             `json:"inUse"`
	RoomsTotal   int             `json:"roomsTotal"`
	Hours        configkit.Float `json:"hours"`
	OccupancyPct configkit.Float `json:"occupancyPct"`
}

type weekStats struct {
	Bookings int             `json:"bookings"`
	Hours    configkit.Float `json:"hours"`
}

type topRoom struct {
	ID       int32           `json:"id"`
	Name     string          `json:"name"`
	Building string          `json:"building"`
	Minutes  configkit.Float `json:"minutes"`
	Count    int             `json:"count"`
}

type typeCount struct {
	Type  *string `json:"type"`
	Count int     `json:"count"`
}

type hourCount struct {
	Hour  int `json:"hour"`
	Count int `json:"count"`
}

type nextConcertRoom struct {
	Name     string `json:"name"`
	Building string `json:"building"`
}

type nextConcertJSON struct {
	StartTime jsonx.Time       `json:"startTime"`
	EndTime   jsonx.Time       `json:"endTime"`
	Purpose   *string          `json:"purpose"`
	Room      *nextConcertRoom `json:"room"`
}

func minutesBetween(start, end time.Time) float64 {
	return math.Max(0, float64(end.UnixMilli()-start.UnixMilli())/60000)
}

// jsRound è Math.round di JavaScript.
func jsRound(x float64) float64 { return jsmath.Round(x) }

func round1(x float64) float64 { return jsRound(x*10) / 10 }

// minutesOfDay sono i minuti dalla mezzanotte dell'istituto (secondi
// ignorati).
func minutesOfDay(t time.Time, loc *time.Location) int {
	l := t.In(loc)
	return l.Hour()*60 + l.Minute()
}

// occupiedHours sono le fasce orarie (0-23) occupate da b nel giorno today:
// la fine è esclusiva, le parti fuori dal giorno sono tagliate e una durata
// nulla occupa la sola fascia d'inizio.
func occupiedHours(b StatsBooking, today string, loc *time.Location) []int {
	startMin := 0
	if todayISO(b.Start, loc) >= today {
		startMin = minutesOfDay(b.Start, loc)
	}
	endMin := minutesPerDay
	if todayISO(b.End, loc) <= today {
		endMin = minutesOfDay(b.End, loc)
	}
	if endMin <= startMin {
		endMin = startMin + 1
	}
	var hours []int
	for h := startMin / 60; h <= min(23, (endMin-1)/60); h++ {
		hours = append(hours, h)
	}
	return hours
}

// ComputeKioskStats è computeKioskStats della 1.x: calcolo puro sulle
// prenotazioni di oggi e della settimana (giorno e fasce dell'istituto).
func ComputeKioskStats(today, week []StatsBooking, now time.Time, roomsTotal int, loc *time.Location) KioskStats {
	nowMs := now.UnixMilli()
	todayStr := todayISO(now, loc)

	inUse := map[int32]bool{}
	var todayMin, weekMin float64
	for _, b := range today {
		if b.Start.UnixMilli() <= nowMs && b.End.UnixMilli() > nowMs {
			inUse[b.RoomID] = true
		}
		todayMin += minutesBetween(b.Start, b.End)
	}
	for _, b := range week {
		weekMin += minutesBetween(b.Start, b.End)
	}

	// Aule più usate nella settimana, nell'ordine di prima apparizione a
	// parità di minuti (sort stabile della 1.x).
	var rooms []*topRoom
	byID := map[int32]*topRoom{}
	for _, b := range week {
		if b.Room == nil {
			continue
		}
		e, ok := byID[b.Room.ID]
		if !ok {
			e = &topRoom{ID: b.Room.ID, Name: b.Room.Name}
			if b.BuildingName != nil {
				e.Building = *b.BuildingName
			}
			byID[b.Room.ID] = e
			rooms = append(rooms, e)
		}
		e.Minutes += configkit.Float(minutesBetween(b.Start, b.End))
		e.Count++
	}
	slices.SortStableFunc(rooms, func(a, b *topRoom) int { return cmp.Compare(b.Minutes, a.Minutes) })
	top := []topRoom{}
	for _, e := range rooms[:min(5, len(rooms))] {
		top = append(top, *e)
	}

	var types []typeCount
	typeIdx := map[string]int{}
	for _, b := range today {
		key := "\x00null"
		if b.Type != nil {
			key = *b.Type
		}
		i, ok := typeIdx[key]
		if !ok {
			i = len(types)
			typeIdx[key] = i
			types = append(types, typeCount{Type: b.Type})
		}
		types[i].Count++
	}
	slices.SortStableFunc(types, func(a, b typeCount) int { return cmp.Compare(b.Count, a.Count) })
	if types == nil {
		types = []typeCount{}
	}

	var buckets [24]int
	for _, b := range today {
		for _, h := range occupiedHours(b, todayStr, loc) {
			buckets[h]++
		}
	}
	byHour := make([]hourCount, 0, hourTo-hourFrom+1)
	for h := hourFrom; h <= hourTo; h++ {
		byHour = append(byHour, hourCount{Hour: h, Count: buckets[h]})
	}

	var next *StatsBooking
	for i := range today {
		b := &today[i]
		if b.Type != nil && *b.Type == "concerto" && b.Start.UnixMilli() > nowMs && (next == nil || b.Start.Before(next.Start)) {
			next = b
		}
	}

	pct := 0.0
	if roomsTotal > 0 {
		pct = jsRound(float64(len(inUse)) / float64(roomsTotal) * 100)
	}
	out := KioskStats{
		Timestamp: jsonx.NewTime(now),
		Today: todayStats{
			Bookings: len(today), InUse: len(inUse), RoomsTotal: roomsTotal,
			Hours: configkit.Float(round1(todayMin / 60)), OccupancyPct: configkit.Float(pct),
		},
		Week:           weekStats{Bookings: len(week), Hours: configkit.Float(round1(weekMin / 60))},
		TopRooms:       top,
		ByType:         types,
		BookingsByHour: byHour,
	}
	if next != nil {
		nc := &nextConcertJSON{StartTime: jsonx.NewTime(next.Start), EndTime: jsonx.NewTime(next.End), Purpose: orNull(next.Purpose)}
		if next.Room != nil {
			nc.Room = &nextConcertRoom{Name: next.Room.Name}
			if next.BuildingName != nil {
				nc.Room.Building = *next.BuildingName
			}
		}
		out.NextConcert = nc
	}
	return out
}

func statsBookings(rows []tenantdb.PublicStatsBookingsRow) []StatsBooking {
	out := make([]StatsBooking, 0, len(rows))
	for _, r := range rows {
		b := StatsBooking{RoomID: r.RoomId, Start: r.StartTime, End: r.EndTime, Purpose: r.Purpose}
		if r.Type != nil {
			t := string(*r.Type)
			b.Type = &t
		}
		if r.RoomID != nil {
			b.Room = &StatsRoom{ID: *r.RoomID, Name: deref(r.RoomName)}
			if r.BuildingID != nil {
				b.BuildingName = r.BuildingName
			}
		}
		out = append(out, b)
	}
	return out
}

// startOfISOWeek è il lunedì 00:00 della settimana dell'istituto.
func startOfISOWeek(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	offset := (int(l.Weekday()) + 6) % 7
	return time.Date(l.Year(), l.Month(), l.Day()-offset, 0, 0, 0, 0, loc)
}

func (h *handlers) stats(w http.ResponseWriter, r *http.Request) error {
	loc := h.location(r)
	now := configkit.JSMillis(h.now())
	dayStart, dayEnd := startOfDay(now, loc), endOfDay(now, 0, loc)
	weekStart := startOfISOWeek(now, loc)
	weekEnd := endOfDay(weekStart, 6, loc)

	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	total, err := q.PublicStatsRoomsTotal(ctx)
	if err != nil {
		return err
	}
	today, err := q.PublicStatsBookings(ctx, tenantdb.PublicStatsBookingsParams{RangeStart: dayStart, RangeEnd: dayEnd})
	if err != nil {
		return err
	}
	week, err := q.PublicStatsBookings(ctx, tenantdb.PublicStatsBookingsParams{RangeStart: weekStart, RangeEnd: weekEnd})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, ComputeKioskStats(statsBookings(today), statsBookings(week), now, int(total), loc))
}
