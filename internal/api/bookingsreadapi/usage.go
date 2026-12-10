package bookingsreadapi

import (
	"errors"
	"math"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// usageMe è GET /api/bookings/usage/me (availability.js): ore prenotate e
// residue dell'utente nella settimana ISO e nel giorno istituzionali
// correnti, rispetto alla BookingRule del suo ruolo e alle BookingQuota
// attive del ruolo (globali, per tipo d'aula, per tipo d'attrezzatura).
//
// Contano le prenotazioni confermate, non cancellate, che non vengono dal
// monte ore e che iniziano nel periodo. Le ore sono minuti / 60 con un
// decimale (Math.round(min / 6) / 10). Per l'admin unlimited è true e i
// residui di weekly/daily sono null.
//
// Query: 3 (regola, prenotazioni della settimana, quote), più 2 (tipi delle
// aule e delle attrezzature) se il ruolo ha quote attive. Le prenotazioni
// del giorno sono un sottoinsieme di quelle della settimana: la 1.x le
// carica con una seconda query, qui si filtrano in memoria.
func (h *handlers) usageMe(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	user := currentUser(r)
	loc := location(r)
	now := h.now()
	weekStart, weekEnd := startOfISOWeek(now, loc), endOfISOWeek(now, loc)
	dayStart, dayEnd := startOfDay(now, loc), endOfDay(now, loc)

	var weekMax, dayMax *int32
	rule, err := q.GetBookingRuleForRole(ctx, user.Role)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	default:
		weekMax, dayMax = rule.MaxHoursPerWeek, rule.MaxHoursPerDay
	}

	week, err := q.ListQuotaBookingsInRange(ctx, tenantdb.ListQuotaBookingsInRangeParams{
		UserID: user.ID,
		From:   pgtype.Timestamptz{Time: weekStart, Valid: true},
		To:     pgtype.Timestamptz{Time: weekEnd, Valid: true},
	})
	if err != nil {
		return err
	}
	var day []tenantdb.ListQuotaBookingsInRangeRow
	for _, b := range week {
		if !b.StartTime.Before(dayStart) && !b.StartTime.After(dayEnd) {
			day = append(day, b)
		}
	}

	quotas, err := q.ListActiveQuotasForRole(ctx, user.Role)
	if err != nil {
		return err
	}

	weekByRoomType, weekByEquip := map[string]int64{}, map[string]int64{}
	dayByRoomType, dayByEquip := map[string]int64{}, map[string]int64{}
	if len(quotas) > 0 && len(week) > 0 {
		roomIDs := make([]int32, 0, len(week))
		for _, b := range week {
			roomIDs = append(roomIDs, b.RoomId)
		}
		roomIDs = uniqueIDs(roomIDs)
		roomTypes, err := q.ListRoomTypesByIDs(ctx, roomIDs)
		if err != nil {
			return err
		}
		eqTypes, err := q.ListEquipmentTypesByRoomIDs(ctx, roomIDs)
		if err != nil {
			return err
		}
		roomTypeByID := make(map[int32]string, len(roomTypes))
		for _, rt := range roomTypes {
			if rt.Type != nil && *rt.Type != "" {
				roomTypeByID[rt.ID] = string(*rt.Type)
			}
		}
		// Insieme dei tipi d'attrezzatura per aula (un tipo conta una volta
		// per aula, anche con più pezzi).
		equipByRoom := map[int32][]string{}
		for _, e := range eqTypes {
			if e.Type == nil {
				continue
			}
			t := string(*e.Type)
			if !containsString(equipByRoom[e.RoomId], t) {
				equipByRoom[e.RoomId] = append(equipByRoom[e.RoomId], t)
			}
		}
		aggregate := func(bookings []tenantdb.ListQuotaBookingsInRangeRow, byRoomType, byEquip map[string]int64) {
			for _, b := range bookings {
				m := minutesOf(b)
				if rt, ok := roomTypeByID[b.RoomId]; ok {
					byRoomType[rt] += m
				}
				for _, et := range equipByRoom[b.RoomId] {
					byEquip[et] += m
				}
			}
		}
		aggregate(week, weekByRoomType, weekByEquip)
		aggregate(day, dayByRoomType, dayByEquip)
	}

	totalWeek, totalDay := totalMinutes(week), totalMinutes(day)
	weekUsed, dayUsed := round1(totalWeek), round1(totalDay)
	isAdmin := user.IsAdmin()

	minutesFor := func(quota tenantdb.BookingQuota, weekly bool) int64 {
		switch quota.ScopeKind {
		case tenantdb.EnumBookingQuotasScopeKindGlobal:
			if weekly {
				return totalWeek
			}
			return totalDay
		case tenantdb.EnumBookingQuotasScopeKindRoomType:
			if weekly {
				return weekByRoomType[quota.ScopeValue]
			}
			return dayByRoomType[quota.ScopeValue]
		case tenantdb.EnumBookingQuotasScopeKindEquipmentType:
			if weekly {
				return weekByEquip[quota.ScopeValue]
			}
			return dayByEquip[quota.ScopeValue]
		}
		return 0
	}

	out := usageJSON{
		Unlimited: isAdmin,
		Weekly: weeklyUsageJSON{
			Max:        weekMax,
			UsedHours:  jsNumber(weekUsed),
			PeriodFrom: todayISO(weekStart, loc),
			PeriodTo:   todayISO(weekEnd, loc),
		},
		Daily:       dailyUsageJSON{Max: dayMax, UsedHours: jsNumber(dayUsed)},
		Global:      []quotaUsageJSON{},
		ByRoomType:  []quotaUsageJSON{},
		ByEquipment: []quotaUsageJSON{},
	}
	if weekMax != nil && !isAdmin {
		out.Weekly.RemainingHours = numPtr(remaining(float64(*weekMax), weekUsed))
	}
	if dayMax != nil && !isAdmin {
		out.Daily.RemainingHours = numPtr(remaining(float64(*dayMax), dayUsed))
	}

	for _, quota := range quotas {
		u := quotaUsageJSON{
			ID:              quota.ID,
			ScopeKind:       quota.ScopeKind,
			MaxHoursPerWeek: quota.MaxHoursPerWeek,
			MaxHoursPerDay:  quota.MaxHoursPerDay,
		}
		if quota.ScopeKind != tenantdb.EnumBookingQuotasScopeKindGlobal {
			v := quota.ScopeValue
			u.ScopeValue = &v
		}
		if quota.MaxHoursPerWeek > 0 {
			used := round1(minutesFor(quota, true))
			u.UsedHoursWeek = jsNumber(used)
			u.RemainingHoursWeek = numPtr(remaining(float64(quota.MaxHoursPerWeek), used))
		}
		if quota.MaxHoursPerDay > 0 {
			used := round1(minutesFor(quota, false))
			u.UsedHoursDay = jsNumber(used)
			u.RemainingHoursDay = numPtr(remaining(float64(quota.MaxHoursPerDay), used))
		}
		switch quota.ScopeKind {
		case tenantdb.EnumBookingQuotasScopeKindRoomType:
			out.ByRoomType = append(out.ByRoomType, u)
		case tenantdb.EnumBookingQuotasScopeKindEquipmentType:
			out.ByEquipment = append(out.ByEquipment, u)
		case tenantdb.EnumBookingQuotasScopeKindGlobal:
			out.Global = append(out.Global, u)
		}
		// Le quote per aula ("room") ed edificio ("building") non compaiono
		// in nessuna delle tre liste, come nella 1.x.
	}
	return writeJSON(w, out)
}

// minutesOf è dayjs(end).diff(dayjs(start), 'minute'): minuti interi,
// troncati verso zero.
func minutesOf(b tenantdb.ListQuotaBookingsInRangeRow) int64 {
	// Date di JavaScript: millisecondi interi.
	ms := b.EndTime.UnixMilli() - b.StartTime.UnixMilli()
	return ms / 60_000 // la divisione intera di Go tronca verso zero
}

func totalMinutes(bookings []tenantdb.ListQuotaBookingsInRangeRow) int64 {
	var sum int64
	for _, b := range bookings {
		sum += minutesOf(b)
	}
	return sum
}

// round1 converte minuti in ore con un decimale: Math.round(min / 6) / 10.
func round1(mins int64) float64 {
	return jsRound(float64(mins)/6) / 10
}

// remaining è Math.max(0, Math.round((max - used) * 10) / 10).
func remaining(maxHours, used float64) float64 {
	return math.Max(0, jsRound((maxHours-used)*10)/10)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
