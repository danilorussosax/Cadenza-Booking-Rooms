package analyticsapi

import (
	"context"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Analytics è la risposta di GET /api/admin/analytics (gatherAnalytics di
// services/analyticsMetrics.js), con i campi nello stesso ordine.
type Analytics struct {
	Range    RangeJSON   `json:"range"`
	Summary  Summary     `json:"summary"`
	Heatmap  [7][24]Cell `json:"heatmap"`
	TopRooms []TopRoom   `json:"topRooms"`
	TopUsers []TopUser   `json:"topUsers"`
	Trend    []TrendWeek `json:"trend"`
}

// RangeJSON è il periodo come toISOString.
type RangeJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Summary sono i conteggi del periodo.
type Summary struct {
	ConfirmedBookings int32           `json:"confirmedBookings"`
	GhostedBookings   int32           `json:"ghostedBookings"`
	TotalCreated      int32           `json:"totalCreated"`
	NoShowRatePct     configkit.Float `json:"noShowRatePct"`
}

// Cell è una fascia della heatmap (riga 0 = lunedì, colonna = ora).
type Cell struct {
	Count int64           `json:"count"`
	Hours configkit.Float `json:"hours"`
}

// TopRoom è un'aula della classifica. Nome, edificio e piano mancano (come
// undefined in JSON.stringify) se l'aula o l'edificio sono stati
// cancellati.
type TopRoom struct {
	RoomID   int32           `json:"roomId"`
	Name     *string         `json:"name,omitempty"`
	Building *string         `json:"building,omitempty"`
	Floor    *string         `json:"floor,omitempty"`
	Hours    configkit.Float `json:"hours"`
	Count    int64           `json:"count"`
}

// TopUser è un utente della classifica: i dati dell'utente mancano se è
// stato cancellato; matricola è null se l'utente non ne ha una.
type TopUser struct {
	UserID    int32   `json:"userId"`
	FirstName *string `json:"firstName,omitempty"`
	LastName  *string `json:"lastName,omitempty"`
	Email     *string `json:"email,omitempty"`
	Role      *string `json:"role,omitempty"`
	// Matricola è nil (campo assente) per un utente cancellato, altrimenti
	// un *string (null se vuota nel database).
	Matricola any             `json:"matricola,omitempty"`
	Hours     configkit.Float `json:"hours"`
	Count     int64           `json:"count"`
}

// TrendWeek è una settimana del trend (lunedì nel fuso dell'istituto).
type TrendWeek struct {
	WeekStart string          `json:"weekStart"`
	Count     int32           `json:"count"`
	Hours     configkit.Float `json:"hours"`
}

// gather calcola le statistiche del periodo; il trend copre le ultime 8
// settimane rispetto a now, indipendentemente dal periodo.
func gather(ctx context.Context, q *tenantdb.Queries, rg dateRange, loc *time.Location, now time.Time) (Analytics, error) {
	tz := loc.String()
	out := Analytics{
		Range:    RangeJSON{From: isoString(rg.From), To: isoString(rg.To)},
		TopRooms: []TopRoom{},
		TopUsers: []TopUser{},
		Trend:    []TrendWeek{},
	}

	heat, err := q.AnalyticsHeatmap(ctx, tenantdb.AnalyticsHeatmapParams{Tz: tz, FromTime: rg.From, ToTime: rg.To})
	if err != nil {
		return out, err
	}
	for _, row := range heat {
		day := (int(row.Dow) + 6) % 7 // 0 = lunedì
		hour := max(0, min(23, int(row.Hour)))
		if day < 0 || day > 6 {
			continue
		}
		out.Heatmap[day][hour] = Cell{Count: row.Count, Hours: configkit.Float(minutesToHours(row.Minutes))}
	}

	rooms, err := q.AnalyticsTopRooms(ctx, tenantdb.AnalyticsTopRoomsParams{FromTime: rg.From, ToTime: rg.To})
	if err != nil {
		return out, err
	}
	for _, r := range rooms {
		tr := TopRoom{RoomID: r.RoomID, Hours: configkit.Float(minutesToHours(r.Minutes)), Count: r.Count}
		if r.RoomFound {
			tr.Name, tr.Floor = ptr(r.RoomName), ptr(r.RoomFloor)
			if r.BuildingFound {
				tr.Building = ptr(r.BuildingName)
			}
		}
		out.TopRooms = append(out.TopRooms, tr)
	}

	users, err := q.AnalyticsTopUsers(ctx, tenantdb.AnalyticsTopUsersParams{FromTime: rg.From, ToTime: rg.To})
	if err != nil {
		return out, err
	}
	for _, u := range users {
		tu := TopUser{UserID: u.UserID, Hours: configkit.Float(minutesToHours(u.Minutes)), Count: u.Count}
		if u.UserFound {
			tu.FirstName, tu.LastName, tu.Email, tu.Role = ptr(u.FirstName), ptr(u.LastName), ptr(u.Email), ptr(u.Role)
			tu.Matricola = u.Matricola
		}
		out.TopUsers = append(out.TopUsers, tu)
	}

	sum, err := q.AnalyticsSummary(ctx, tenantdb.AnalyticsSummaryParams{FromTime: rg.From, ToTime: rg.To})
	if err != nil {
		return out, err
	}
	out.Summary = Summary{
		ConfirmedBookings: sum.Confirmed,
		GhostedBookings:   sum.Ghosted,
		TotalCreated:      sum.TotalCreated,
		NoShowRatePct:     configkit.Float(noShowRatePct(sum.Ghosted, sum.TotalCreated)),
	}

	since := startOfISOWeek(now.In(loc).AddDate(0, 0, -56), loc)
	trend, err := q.AnalyticsTrend(ctx, tenantdb.AnalyticsTrendParams{Tz: tz, Since: since})
	if err != nil {
		return out, err
	}
	for _, w := range trend {
		out.Trend = append(out.Trend, TrendWeek{WeekStart: w.WeekStart, Count: w.Count, Hours: configkit.Float(minutesToHours(w.Minutes))})
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }
