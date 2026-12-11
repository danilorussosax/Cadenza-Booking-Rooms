package analyticsapi

import (
	"context"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// csvColumns sono le colonne dell'export, nell'ordine della 1.x.
var csvColumns = []string{"id", "start", "end", "durationHours", "status", "ghosted",
	"building", "room", "user", "email", "matricola", "role"}

// exportCSV è GET /export.csv: csv-stringify/sync con le opzioni della 1.x
// (intestazione, virgola, "\n" dopo ogni riga, virgolette solo per i campi
// con virgola, virgolette o a capo) preceduto dal BOM per Excel.
func exportCSV(ctx context.Context, q *tenantdb.Queries, rg dateRange, loc *time.Location) ([]byte, error) {
	rows, err := q.AnalyticsExportRows(ctx, tenantdb.AnalyticsExportRowsParams{FromTime: rg.From, ToTime: rg.To})
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("\ufeff")
	writeCSVRecord(&b, csvColumns)
	for _, r := range rows {
		minutes := r.EndTime.Sub(r.StartTime).Milliseconds() / 60_000 // diff('minute') tronca
		ghosted := "no"
		if r.Ghosted {
			ghosted = "yes"
		}
		writeCSVRecord(&b, []string{
			configkit.JSNumberString(float64(r.ID)),
			r.StartTime.In(loc).Format("2006-01-02 15:04"),
			r.EndTime.In(loc).Format("2006-01-02 15:04"),
			configkit.JSNumberString(jsRound(float64(minutes)/6) / 10),
			r.Status,
			ghosted,
			r.BuildingName,
			r.RoomName,
			strings.TrimFunc(r.FirstName+" "+r.LastName, isJSSpace),
			r.Email,
			r.Matricola,
			r.Role,
		})
	}
	return []byte(b.String()), nil
}

func writeCSVRecord(b *strings.Builder, fields []string) {
	for i, f := range fields {
		if i > 0 {
			b.WriteByte(',')
		}
		if strings.ContainsAny(f, ",\"\n\r") {
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(f, `"`, `""`))
			b.WriteByte('"')
			continue
		}
		b.WriteString(f)
	}
	b.WriteByte('\n')
}
