package messaging

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Comandi di lettura e di azione singola (services/messaging/readCommands.js
// della 1.x): /list, /cancel, /check, /aule, /agenda, /libere.

// cancelFunc annulla una prenotazione dell'utente se è ancora confermata o
// in attesa; cancelled=false se nel frattempo è cambiata.
type cancelFunc func(ctx context.Context, bookingID int64, reason string) (cancelled bool, err error)

type commands struct {
	q      *tenantdb.Queries
	cat    Catalog
	clock  Clock
	cancel cancelFunc
}

// listMy è handleListMy: le prossime 5 prenotazioni dell'utente.
func (c commands) listMy(ctx context.Context, userID int64) (result, error) {
	rows, err := c.q.MessagingUpcomingBookings(ctx, tenantdb.MessagingUpcomingBookingsParams{
		UserID: int32(userID), Now: c.clock.now(),
	})
	if err != nil {
		return result{}, err
	}
	if len(rows) == 0 {
		return result{Intent: "list_my", Reply: "📅 Nessuna prenotazione futura. Usa */book* per prenotare."}, nil
	}
	lines := make([]string, len(rows))
	for i, b := range rows {
		status := ""
		if b.Status != nil && *b.Status == tenantdb.EnumBookingsStatusPendingApproval {
			status = " ⏳"
		}
		roomName := "?"
		if b.RoomName != nil {
			roomName = *b.RoomName
		}
		building := ""
		if b.BuildingName != nil {
			building = " (" + mdSafe(*b.BuildingName) + ")"
		}
		lines[i] = "• #" + strconv.Itoa(int(b.ID)) + " — *" + mdSafe(roomName) + "*" + building +
			"\n   " + c.clock.formatSlot(b.StartTime, b.EndTime) + status
	}
	return result{
		Intent: "list_my",
		Reply:  "📅 *Le tue prenotazioni future:*\n\n" + strings.Join(lines, "\n") + "\n\nPer annullare: `/cancel <id>`",
	}, nil
}

// cancelBooking è handleCancel. idText sono le cifre del comando: un id
// oltre l'intervallo di INTEGER non esiste (la 1.x va in errore sulla query
// e non risponde).
func (c commands) cancelBooking(ctx context.Context, userID int64, idText, reason string) (result, error) {
	id, _ := strconv.ParseInt(idText, 10, 64)
	idLabel := jsNumberText(idText)
	notFound := result{Intent: "cancel", Reply: "❌ Prenotazione #" + idLabel + " non trovata."}
	if id <= 0 || id > math.MaxInt32 {
		return notFound, nil
	}
	b, err := c.q.MessagingBookingByID(ctx, int32(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound, nil
	}
	if err != nil {
		return result{}, err
	}
	if int64(b.UserId) != userID {
		return result{Intent: "cancel", Reply: "❌ La prenotazione #" + idLabel + " non è tua."}, nil
	}
	status := ""
	if b.Status != nil {
		status = string(*b.Status)
	}
	if status != string(tenantdb.EnumBookingsStatusConfirmed) && status != string(tenantdb.EnumBookingsStatusPendingApproval) {
		return result{Intent: "cancel", Reply: "❌ La prenotazione #" + idLabel + " non è cancellabile (stato: " + mdSafe(status) + ")."}, nil
	}
	if b.EndTime.Before(c.clock.now()) {
		return result{Intent: "cancel", Reply: "❌ La prenotazione #" + idLabel + " è già terminata."}, nil
	}
	cancelReason := "Cancellata via bot"
	if reason != "" {
		cancelReason = sliceUTF16(reason, 255)
	}
	cancelled, err := c.cancel(ctx, id, cancelReason)
	if err != nil {
		return result{}, err
	}
	if !cancelled {
		return result{Intent: "cancel", Reply: "ℹ️ Prenotazione #" + idLabel + " già annullata o non più cancellabile."}, nil
	}
	return result{Intent: "cancel", Reply: "✅ Prenotazione #" + idLabel + " annullata."}, nil
}

// jsNumberText è String(Number(cifre)): senza zeri iniziali.
func jsNumberText(digits string) string {
	f, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		return digits
	}
	return jsNumberToString(f)
}

// check è handleCheck: occupazione di un'aula ("A12", "A12@Sede",
// "Sede/A12") in un giorno.
func (c commands) check(ctx context.Context, roomQuery, dayQuery string) (result, error) {
	roomTerm, buildingTerm := splitRoomBuilding(roomQuery)
	var buildingID *int64
	buildingName := ""
	if buildingTerm != "" {
		buildings, err := c.cat.ActiveBuildings(ctx)
		if err != nil {
			return result{}, err
		}
		match := matchBuilding(buildings, buildingTerm)
		if match == nil {
			return result{Intent: "check", Reply: "❌ Sede \"" + mdSafe(buildingTerm) + "\" non trovata.\n\n" + renderBuildings(buildings)}, nil
		}
		buildingID, buildingName = &match.ID, match.Name
	}
	r, err := c.cat.FindRoom(ctx, roomTerm, buildingID)
	if err != nil {
		return result{}, err
	}
	if r == nil {
		where := ""
		if buildingName != "" {
			where = " in *" + mdSafe(buildingName) + "*"
		}
		return result{Intent: "check", Reply: "❌ Aula \"" + mdSafe(roomTerm) + "\"" + where + " non trovata."}, nil
	}
	day := c.clock.parseDayQuery(dayQuery)
	if day == "" {
		return result{Intent: "check", Reply: "❌ Data \"" + mdSafe(dayQuery) + "\" non valida. Es: `venerdì`, `2026-04-30`."}, nil
	}
	from, to := c.clock.dayBounds(day)
	rows, err := c.q.MessagingRoomConfirmedBookings(ctx, tenantdb.MessagingRoomConfirmedBookingsParams{
		RoomID: int32(r.ID), From: from, To: to,
	})
	if err != nil {
		return result{}, err
	}
	name := mdSafe(r.Name)
	if len(rows) == 0 {
		return result{Intent: "check", Reply: "✅ " + name + " è completamente libera " + dayLabelISO(day, false) + "."}, nil
	}
	spans := make([]string, len(rows))
	for i, b := range rows {
		spans[i] = c.clock.formatTimeSpan(b.StartTime, b.EndTime)
	}
	return result{
		Intent: "check",
		Reply:  "📋 *" + name + "* — " + dayLabelISO(day, false) + "\n\nOccupata: " + strings.Join(spans, ", ") + "\n\nIl resto dell'orario (08–20) è libero.",
	}, nil
}

// buildingGroup sono le aule di una sede, nell'ordine dell'elenco.
type buildingGroup struct {
	name  string
	rooms []tenantdb.MessagingBookableRoomsRow
}

// groupByBuilding raggruppa per sede mantenendo l'ordine di prima comparsa.
func groupByBuilding(rows []tenantdb.MessagingBookableRoomsRow, keep func(tenantdb.MessagingBookableRoomsRow) bool) []*buildingGroup {
	var out []*buildingGroup
	idx := map[int32]*buildingGroup{}
	for _, r := range rows {
		if keep != nil && !keep(r) {
			continue
		}
		g, ok := idx[r.BuildingID]
		if !ok {
			g = &buildingGroup{name: r.BuildingName}
			idx[r.BuildingID] = g
			out = append(out, g)
		}
		g.rooms = append(g.rooms, r)
	}
	return out
}

func codeSuffix(code *string) string {
	if code == nil || *code == "" {
		return ""
	}
	return " `" + mdSafe(*code) + "`"
}

// listRooms è handleListRooms: /aule.
func (c commands) listRooms(ctx context.Context) (result, error) {
	rows, err := c.q.MessagingBookableRooms(ctx, nil)
	if err != nil {
		return result{}, err
	}
	if len(rows) == 0 {
		return result{Intent: "list_rooms", Reply: "🏛 Nessuna aula prenotabile configurata. Contatta la segreteria."}, nil
	}
	groups := groupByBuilding(rows, nil)
	lines := []string{"🏛 *Aule prenotabili*", ""}
	for _, g := range groups {
		lines = append(lines, "🏢 *"+mdSafe(g.name)+"*")
		for _, r := range g.rooms {
			var meta []string
			if r.Type != nil && *r.Type != "" {
				meta = append(meta, mdSafe(string(*r.Type)))
			}
			if r.Capacity != nil && *r.Capacity != 0 {
				meta = append(meta, strconv.Itoa(int(*r.Capacity))+" posti")
			}
			metaStr := ""
			if len(meta) > 0 {
				metaStr = " — _" + strings.Join(meta, " · ") + "_"
			}
			lines = append(lines, "• "+mdSafe(r.Name)+codeSuffix(r.Code)+metaStr)
		}
		lines = append(lines, "")
	}
	sedi := "sedi"
	if len(groups) == 1 {
		sedi = "sede"
	}
	lines = append(lines,
		"📊 *"+strconv.Itoa(len(rows))+"* aule in *"+strconv.Itoa(len(groups))+"* "+sedi,
		"Per prenotare: `/book <codice>` oppure `/agenda` per vedere il giorno.")
	return result{
		Intent: "list_rooms",
		Reply:  truncateForTelegram(strings.Join(lines, "\n"), "\n\n…_(elenco troncato — contatta la segreteria per la lista completa)_", 4000),
	}, nil
}

func roomIDs(rows []tenantdb.MessagingBookableRoomsRow) []int32 {
	ids := make([]int32, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

// agenda è handleAgenda: /agenda [giorno], /oggi, /domani.
func (c commands) agenda(ctx context.Context, dayQuery string) (result, error) {
	day := c.clock.parseDayQuery(dayQuery)
	if day == "" {
		return result{Intent: "agenda", Reply: "❌ Data \"" + mdSafe(dayQuery) + "\" non valida. Esempi: `oggi`, `domani`, `venerdì`, `2026-04-30`."}, nil
	}
	rows, err := c.q.MessagingBookableRooms(ctx, nil)
	if err != nil {
		return result{}, err
	}
	if len(rows) == 0 {
		return result{Intent: "agenda", Reply: "🏛 Nessuna aula prenotabile configurata. Contatta la segreteria."}, nil
	}
	from, to := c.clock.dayBounds(day)
	busy, err := c.q.MessagingBusyBookings(ctx, tenantdb.MessagingBusyBookingsParams{RoomIds: roomIDs(rows), From: from, To: to})
	if err != nil {
		return result{}, err
	}
	byRoom := map[int32][]tenantdb.MessagingBusyBookingsRow{}
	for _, b := range busy {
		byRoom[b.RoomId] = append(byRoom[b.RoomId], b)
	}
	lines := []string{"📅 *Agenda · " + dayLabelISO(day, true) + "*", ""}
	free := 0
	for _, g := range groupByBuilding(rows, nil) {
		lines = append(lines, "🏢 *"+mdSafe(g.name)+"*")
		for _, r := range g.rooms {
			slots := byRoom[r.ID]
			if len(slots) == 0 {
				lines = append(lines, "🟢 *"+mdSafe(r.Name)+"*"+codeSuffix(r.Code)+" — libera")
				free++
				continue
			}
			lines = append(lines, "🟡 *"+mdSafe(r.Name)+"*"+codeSuffix(r.Code))
			for _, b := range slots {
				typ, pend := "", ""
				if b.Type != nil && *b.Type != "" {
					typ = " _" + mdSafe(string(*b.Type)) + "_"
				}
				if b.Status != nil && *b.Status == tenantdb.EnumBookingsStatusPendingApproval {
					pend = " ⏳"
				}
				lines = append(lines, "   ▸ "+c.clock.formatTimeSpan(b.StartTime, b.EndTime)+typ+pend)
			}
		}
		lines = append(lines, "")
	}
	lines = append(lines, "📊 Libere: *"+strconv.Itoa(free)+"/"+strconv.Itoa(len(rows))+"* aule")
	if free > 0 {
		lines = append(lines, "Per prenotare una di queste: `/book` o `/book <codice>`.")
	}
	return result{
		Intent: "agenda",
		Reply:  truncateForTelegram(strings.Join(lines, "\n"), "\n\n…_(agenda troncata per lunghezza — usa `/check <aula> <data>` per il dettaglio)_", 4000),
	}, nil
}

var (
	atQuotedRE = regexp.MustCompile(`@"([^"]+)"`)
	atSimpleRE = regexp.MustCompile(`@([^` + jsSpaceClass + `]+)`)
)

// cutFirst è s.replace(match, ' ') seguito da replace(/\s+/g, ' ').trim().
func cutFirst(s, match string) string {
	return jsTrim(collapseSpaces(strings.Replace(s, match, " ", 1)))
}

// freeRooms è handleFreeRooms: /libere [@sede] [giorno] [ora], in qualunque
// ordine.
func (c commands) freeRooms(ctx context.Context, argsLine string) (result, error) {
	rest := jsTrim(argsLine)
	buildingQuery := ""
	hasBuilding := false
	if m := atQuotedRE.FindStringSubmatch(rest); m != nil {
		buildingQuery, hasBuilding = jsTrim(m[1]), true
		rest = cutFirst(rest, m[0])
	} else if m := atSimpleRE.FindStringSubmatch(rest); m != nil {
		buildingQuery, hasBuilding = jsTrim(m[1]), true
		rest = cutFirst(rest, m[0])
	}
	timeQuery := ""
	if m := timeRangeRE.FindString(rest); m != "" {
		timeQuery = m
		rest = cutFirst(rest, m)
	}
	dayQuery := rest
	if dayQuery == "" {
		dayQuery = "oggi"
	}
	day := c.clock.parseDayQuery(dayQuery)
	if day == "" {
		return result{Intent: "free", Reply: "❌ Data \"" + mdSafe(dayQuery) + "\" non valida. Esempi: `oggi`, `domani`, `venerdì`, `2026-04-30`."}, nil
	}
	var rng *timeRange
	if timeQuery != "" {
		r, ok := parseTimeRange(timeQuery)
		if !ok {
			return result{Intent: "free", Reply: "❌ Orario \"" + mdSafe(timeQuery) + "\" non valido. Esempi: `14-15`, `14:00-15:30`."}, nil
		}
		rng = &r
	}
	var filter *building
	if hasBuilding {
		buildings, err := c.cat.ActiveBuildings(ctx)
		if err != nil {
			return result{}, err
		}
		if len(buildings) == 0 {
			return result{Intent: "free", Reply: "🏛 Nessuna sede configurata. Contatta la segreteria."}, nil
		}
		if filter = matchBuilding(buildings, buildingQuery); filter == nil {
			return result{Intent: "free", Reply: "❌ Sede \"" + mdSafe(buildingQuery) + "\" non trovata.\n\n" + renderBuildings(buildings)}, nil
		}
	}
	var bid *int32
	if filter != nil {
		v := int32(filter.ID)
		bid = &v
	}
	rows, err := c.q.MessagingBookableRooms(ctx, bid)
	if err != nil {
		return result{}, err
	}
	if len(rows) == 0 {
		scope := ""
		if filter != nil {
			scope = " in *" + mdSafe(filter.Name) + "*"
		}
		return result{Intent: "free", Reply: "🏛 Nessuna aula prenotabile" + scope + ". Contatta la segreteria."}, nil
	}
	var from, to time.Time
	if rng != nil {
		from, to = c.clock.instants(day, *rng)
	} else {
		from, to = c.clock.dayBounds(day)
	}
	busy, err := c.q.MessagingBusyBookings(ctx, tenantdb.MessagingBusyBookingsParams{RoomIds: roomIDs(rows), From: from, To: to})
	if err != nil {
		return result{}, err
	}
	busyRoom := map[int32]bool{}
	for _, b := range busy {
		busyRoom[b.RoomId] = true
	}
	groups := groupByBuilding(rows, func(r tenantdb.MessagingBookableRoomsRow) bool { return !busyRoom[r.ID] })
	total := 0
	for _, g := range groups {
		total += len(g.rooms)
	}
	timeLabel := " (tutto il giorno)"
	if rng != nil {
		timeLabel = " " + rng.label()
	}
	scopeLabel := ""
	if filter != nil {
		scopeLabel = " · 🏢 " + mdSafe(filter.Name)
	}
	header := "🟢 *Aule libere — " + dayLabelISO(day, false) + timeLabel + "*" + scopeLabel
	if total == 0 {
		safeDay := mdSafe(dayQuery)
		hint := "Nessuna aula completamente libera quel giorno. Usa `/agenda " + safeDay + "` per vedere le fasce libere."
		if rng != nil {
			hint = "Nessuna aula libera nella fascia richiesta. Prova a cambiare orario o usa `/agenda " + safeDay + "` per vedere chi prenota cosa."
		}
		return result{Intent: "free", Reply: header + "\n\n" + hint}, nil
	}
	lines := []string{header, ""}
	for _, g := range groups {
		if filter == nil {
			lines = append(lines, "🏢 *"+mdSafe(g.name)+"*")
		}
		for _, r := range g.rooms {
			lines = append(lines, "• "+mdSafe(r.Name)+codeSuffix(r.Code))
		}
		if filter == nil {
			lines = append(lines, "")
		}
	}
	lines = append(lines,
		"📊 *"+strconv.Itoa(total)+"/"+strconv.Itoa(len(rows))+"* aule libere",
		"Per prenotare: `/book <codice>` (oppure `/book` per il wizard).")
	return result{
		Intent: "free",
		Reply:  truncateForTelegram(strings.Join(lines, "\n"), "\n\n…_(elenco troncato — restringi con `@sede` o un orario specifico)_", 4000),
	}, nil
}
