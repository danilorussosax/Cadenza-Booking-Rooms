package validate

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// checkResourceQuotas è checkResourceQuotas della 1.x: per ogni BookingQuota
// attiva del ruolo che si applica al giorno, alla fascia oraria e all'aula
// della prenotazione, confronta le ore (o il numero di prenotazioni) già
// usate nelle aule dell'ambito con il limite. ub contiene le prenotazioni
// dell'utente nei periodi p, già lette dal chiamante.
func (v *Validator) checkResourceQuotas(
	ctx context.Context, q *tenantdb.Queries, c *cache, it instTime,
	user auth.User, room *tenantdb.Room, durationMin int64, start time.Time,
	p periods, ub userBookingList,
) ([]booking.Issue, error) {
	quotas, err := c.getQuotas(ctx, q, user.Role)
	if err != nil {
		return nil, fmt.Errorf("validate: quote: %w", err)
	}
	if len(quotas) == 0 {
		return nil, nil
	}
	bookingDow := float64(it.dayOfWeek(start))
	// La 1.x ricava la fine da durationMin, non dalla fine richiesta.
	endForOverlap := start.Add(time.Duration(durationMin) * time.Minute)

	var issues []booking.Issue
	for i := range quotas {
		quota := &quotas[i]
		// ---- Applicabilità: giorni e fascia oraria ----
		if days, ok := jsonArray(quota.DaysOfWeek); ok && len(days) > 0 && !includesNumber(days, bookingDow) {
			continue
		}
		if jsTruthyStr(quota.TimeFrom) && jsTruthyStr(quota.TimeTo) &&
			!overlapsWindow(it, start, endForOverlap, quota.TimeFrom, quota.TimeTo) {
			continue
		}

		// ---- L'ambito comprende l'aula richiesta? ----
		applies := false
		switch quota.ScopeKind {
		case tenantdb.EnumBookingQuotasScopeKindGlobal:
			applies = true
		case tenantdb.EnumBookingQuotasScopeKindRoomType:
			applies = room.Type != nil && string(*room.Type) == quota.ScopeValue
		case tenantdb.EnumBookingQuotasScopeKindRoom:
			applies = jsNumber(quota.ScopeValue) == float64(room.ID)
		case tenantdb.EnumBookingQuotasScopeKindBuilding:
			applies = jsNumber(quota.ScopeValue) == float64(room.BuildingId)
		case tenantdb.EnumBookingQuotasScopeKindEquipmentType:
			types, err := c.getRoomEquipmentTypes(ctx, q, room.ID)
			if err != nil {
				return nil, fmt.Errorf("validate: attrezzature dell'aula: %w", err)
			}
			applies = types[quota.ScopeValue]
		}
		if !applies {
			continue
		}

		// ---- Aule dell'ambito (nil = tutte) ----
		var ids []int32
		switch quota.ScopeKind {
		case tenantdb.EnumBookingQuotasScopeKindRoomType:
			ids, err = c.getRoomsByType(ctx, q, quota.ScopeValue)
		case tenantdb.EnumBookingQuotasScopeKindRoom:
			ids = []int32{room.ID} // Number(scopeValue) === room.id
		case tenantdb.EnumBookingQuotasScopeKindBuilding:
			ids, err = c.getRoomsByBuilding(ctx, q, room.BuildingId)
		case tenantdb.EnumBookingQuotasScopeKindEquipmentType:
			ids, err = c.getRoomsByEquipment(ctx, q, quota.ScopeValue)
		}
		if err != nil {
			return nil, fmt.Errorf("validate: aule della quota %d: %w", quota.ID, err)
		}
		var inScope map[int32]bool
		if quota.ScopeKind != tenantdb.EnumBookingQuotasScopeKindGlobal {
			if len(ids) == 0 {
				continue
			}
			inScope = make(map[int32]bool, len(ids))
			for _, id := range ids {
				inScope[id] = true
			}
		}

		// ---- Consumi per settimana, giorno, mese e numero ----
		if quota.MaxHoursPerWeek > 0 {
			used := ub.minutes(p.weekStart, p.weekEnd, inScope)
			if used+durationMin > int64(quota.MaxHoursPerWeek)*60 {
				issues = append(issues, formatQuotaIssue(quota, "week", used))
			}
		}
		if quota.MaxHoursPerDay > 0 {
			used := ub.minutes(p.dayStart, p.dayEnd, inScope)
			if used+durationMin > int64(quota.MaxHoursPerDay)*60 {
				issues = append(issues, formatQuotaIssue(quota, "day", used))
			}
		}
		if quota.MaxHoursPerMonth > 0 {
			used := ub.minutes(p.monthStart, p.monthEnd, inScope)
			if used+durationMin > int64(quota.MaxHoursPerMonth)*60 {
				issues = append(issues, formatQuotaIssue(quota, "month", used))
			}
		}
		if quota.MaxBookings > 0 {
			count := int64(len(ub.between(p.weekStart, p.weekEnd, inScope)))
			if count+1 > int64(quota.MaxBookings) {
				issues = append(issues, formatQuotaIssue(quota, "count", count))
			}
		}
	}
	return issues, nil
}

// quotaCode è SCOPE_TO_CODE della 1.x.
func quotaCode(kind tenantdb.EnumBookingQuotasScopeKind) string {
	switch kind {
	case tenantdb.EnumBookingQuotasScopeKindRoomType:
		return CodeQuotaExceededRoomType
	case tenantdb.EnumBookingQuotasScopeKindEquipmentType:
		return CodeQuotaExceededEquipment
	case tenantdb.EnumBookingQuotasScopeKindRoom:
		return CodeQuotaExceededRoom
	case tenantdb.EnumBookingQuotasScopeKindBuilding:
		return CodeQuotaExceededBuilding
	}
	return CodeQuotaExceededGlobal
}

// formatQuotaIssue è formatQuotaIssue della 1.x. already sono i minuti già
// usati (o le prenotazioni già fatte per kind "count").
func formatQuotaIssue(quota *tenantdb.BookingQuota, kind string, already int64) booking.Issue {
	var scope string
	switch quota.ScopeKind {
	case tenantdb.EnumBookingQuotasScopeKindGlobal:
		scope = "globale"
	case tenantdb.EnumBookingQuotasScopeKindRoomType:
		scope = `tipo aula "` + quota.ScopeValue + `"`
	case tenantdb.EnumBookingQuotasScopeKindRoom:
		scope = "aula #" + quota.ScopeValue
	case tenantdb.EnumBookingQuotasScopeKindBuilding:
		scope = "edificio #" + quota.ScopeValue
	default:
		scope = `strumentazione "` + quota.ScopeValue + `"`
	}
	code := quotaCode(quota.ScopeKind)
	if kind == "count" {
		return booking.Issue{
			Message: fmt.Sprintf("Quota numerica superata per %s: max %d prenotazioni/sett., già fatte %d",
				scope, quota.MaxBookings, already),
			Code: code,
		}
	}
	var limit int32
	var period string
	switch kind {
	case "week":
		limit, period = quota.MaxHoursPerWeek, "settimanale"
	case "day":
		limit, period = quota.MaxHoursPerDay, "giornaliero"
	default:
		limit, period = quota.MaxHoursPerMonth, "mensile"
	}
	return booking.Issue{
		Message: "Quota " + period + " superata per " + scope + ": max " + strconv.Itoa(int(limit)) +
			"h, già usate " + jsToFixed1(float64(already)/60) + "h",
		Code: code,
	}
}
