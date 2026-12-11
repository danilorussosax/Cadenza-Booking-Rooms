// Package publicapi espone le API pubbliche del kiosk /display e della
// landing dell'istituto, con le stesse risposte di backend/routes/public.js
// della 1.x:
//
//	GET /api/public/display-config  edifici con il display attivo e la rotazione
//	GET /api/public/concerts        concerti dei prossimi ?days= giorni (30)
//	GET /api/public/agenda          prenotazioni per edificio e aula (?date= o ?from=&to=)
//	GET /api/public/stats           indicatori di occupazione (services/kioskStats.js)
//	GET /api/public/announcements   avvisi per il kiosk (?pinned=, ?building=, ?limit=)
//
// GET /api/public/institute è in structureapi.
//
// Nessun login, nessun token né firma: la 1.x non protegge il kiosk, che è
// pubblico per costruzione. Le rotte sono comunque legate all'istituto
// dell'host: la catena del tenant risolve l'istituto e mette nel contesto la
// sua connessione (reqctx), quindi un host sconosciuto non arriva qui. Come
// nella 1.x, il flag displayEnabled filtra solo display-config: agenda,
// stats, concerti e avvisi rispondono per tutti gli edifici.
//
// Giorno, settimana e fasce orarie sono quelli dell'istituto (fuso del
// tenant, altrimenti Europe/Rome), come lib/institutionTime della 1.x.
//
// Differenze volute rispetto alla 1.x:
//
//   - date del filtro (?date, ?from, ?to): solo le forme ISO di ECMAScript;
//     quelle «legacy» di V8 ("March 7, 2026") sono non valide (400);
//   - a parità di inizio, i concerti e le prenotazioni dell'agenda sono in
//     ordine di id (la 1.x lascia l'ordine al database).
package publicapi

import (
	"cmp"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsmath"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/announcementsapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze delle rotte (nessuna obbligatoria).
type Deps struct {
	// Location forza il fuso dell'istituto; nil → quello del tenant della
	// richiesta, altrimenti Europe/Rome.
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta le rotte.
type Mux = configkit.Mux

type handlers struct {
	loc *time.Location
	now func() time.Time
}

// Register monta le rotte pubbliche su mux. Il database dell'istituto
// (reqctx) deve essere già nel contesto della richiesta.
func Register(mux Mux, deps Deps) {
	h := &handlers{loc: deps.Location, now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	for path, fn := range map[string]apierror.HandlerFunc{
		"display-config": h.displayConfig,
		"concerts":       h.concerts,
		"agenda":         h.agenda,
		"stats":          h.stats,
		"announcements":  h.announcements,
	} {
		mux.Handle("GET /api/public/"+path, fn)
	}
}

func (h *handlers) location(r *http.Request) *time.Location {
	return configkit.Location(r, h.loc)
}

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// ---------------------------------------------------------------------------
// GET /api/public/display-config
// ---------------------------------------------------------------------------

type displayBuildingJSON struct {
	ID                       int32   `json:"id"`
	Code                     *string `json:"code"`
	Name                     string  `json:"name"`
	IntervalSec              float64 `json:"intervalSec"`
	BookingsEnabled          bool    `json:"bookingsEnabled"`
	ConcertsEnabled          bool    `json:"concertsEnabled"`
	ConcertsDays             float64 `json:"concertsDays"`
	ConcertsCount            float64 `json:"concertsCount"`
	ConcertsIntervalSec      float64 `json:"concertsIntervalSec"`
	AnnouncementsEnabled     bool    `json:"announcementsEnabled"`
	AnnouncementsCount       float64 `json:"announcementsCount"`
	AnnouncementsIntervalSec float64 `json:"announcementsIntervalSec"`
	AnnouncementsPinnedOnly  bool    `json:"announcementsPinnedOnly"`
	ViewMode                 string  `json:"viewMode"`
}

func (h *handlers) displayConfig(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.PublicDisplayBuildings(r.Context())
	if err != nil {
		return err
	}
	out := make([]displayBuildingJSON, 0, len(rows))
	for _, b := range rows {
		interval := float64(b.DisplayIntervalSec)
		if interval == 0 { // `|| 30`
			interval = 30
		}
		view := "weekly"
		if b.DisplayViewMode == tenantdb.EnumBuildingsDisplayViewModeDaily {
			view = "daily"
		}
		out = append(out, displayBuildingJSON{
			ID: b.ID, Code: b.Code, Name: b.Name,
			IntervalSec:              clamp(interval, 5, 600),
			BookingsEnabled:          b.DisplayBookingsEnabled,
			ConcertsEnabled:          b.DisplayConcertsEnabled,
			ConcertsDays:             clamp(float64(b.DisplayConcertsDays), 0, 365),
			ConcertsCount:            clamp(float64(b.DisplayConcertsCount), 0, 50),
			ConcertsIntervalSec:      clamp(float64(b.DisplayConcertsIntervalSec), 5, 600),
			AnnouncementsEnabled:     b.DisplayAnnouncementsEnabled,
			AnnouncementsCount:       clamp(float64(b.DisplayAnnouncementsCount), 0, 30),
			AnnouncementsIntervalSec: clamp(float64(b.DisplayAnnouncementsIntervalSec), 5, 600),
			AnnouncementsPinnedOnly:  b.DisplayAnnouncementsPinnedOnly,
			ViewMode:                 view,
		})
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"buildings": out})
}

// ---------------------------------------------------------------------------
// GET /api/public/concerts
// ---------------------------------------------------------------------------

type idNameJSON struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type concertRoomJSON struct {
	ID       int32       `json:"id"`
	Name     string      `json:"name"`
	Floor    string      `json:"floor"`
	Building *idNameJSON `json:"building"`
}

type concertJSON struct {
	ID          int32            `json:"id"`
	StartTime   jsonx.Time       `json:"startTime"`
	EndTime     jsonx.Time       `json:"endTime"`
	Title       string           `json:"title"`
	Performers  string           `json:"performers"`
	Program     string           `json:"program"`
	PosterURL   *string          `json:"posterUrl"`
	EventType   string           `json:"eventType"`
	Description *string          `json:"description"`
	Language    *string          `json:"language"`
	Room        *concertRoomJSON `json:"room"`
}

// orNull è `x || null` per una stringa nullable.
func orNull(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	return p
}

func orDefault(p *string, def string) string {
	if p == nil || *p == "" {
		return def
	}
	return *p
}

// endOfDay è institutionTime.endOfDay(at, addDays): 23:59:59.999 del giorno
// dell'istituto.
func endOfDay(at time.Time, addDays int, loc *time.Location) time.Time {
	l := at.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day()+addDays, 23, 59, 59, int(999*time.Millisecond), loc)
}

func startOfDay(at time.Time, loc *time.Location) time.Time {
	l := at.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

func (h *handlers) concerts(w http.ResponseWriter, r *http.Request) error {
	// Number(req.query.days): assente, non numerico o infinito → 30; "" → 0.
	days := 30.0
	if raw := configkit.Query(r)["days"]; configkit.KindOf(raw) != configkit.KindAbsent {
		if f, ok := configkit.Number(raw); ok && !math.IsInf(f, 0) {
			days = f
		}
	}
	days = clamp(days, 0, 365)
	if days == 0 {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concerts": []any{}})
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	now := configkit.JSMillis(h.now())
	horizon := endOfDay(now, int(jsmath.Round(days)), h.location(r))
	rows, err := q.PublicConcerts(r.Context(), tenantdb.PublicConcertsParams{Now: now, Horizon: horizon})
	if err != nil {
		return err
	}
	out := make([]concertJSON, 0, len(rows))
	for _, c := range rows {
		cj := concertJSON{
			ID: c.ID, StartTime: jsonx.NewTime(c.StartTime), EndTime: jsonx.NewTime(c.EndTime),
			Title: c.Title, Performers: orDefault(c.Performers, ""), Program: orDefault(c.Program, ""),
			PosterURL: orNull(c.PosterUrl), EventType: orDefault(c.EventType, "concerto"),
			Description: orNull(c.Description), Language: orNull(c.Language),
		}
		if c.RoomID != nil {
			cj.Room = &concertRoomJSON{ID: *c.RoomID, Name: deref(c.RoomName), Floor: deref(c.RoomFloor)}
			if c.BuildingID != nil {
				cj.Room.Building = &idNameJSON{ID: *c.BuildingID, Name: deref(c.BuildingName)}
			}
		}
		out = append(out, cj)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"concerts": out})
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ---------------------------------------------------------------------------
// GET /api/public/agenda
// ---------------------------------------------------------------------------

var (
	dateOnlyRE      = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})$`)
	localDateTimeRE = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2})(?:\.\d{1,3})?)?$`)
)

// toInstant è institutionTime.toInstant per un parametro della query:
// assente o vuoto → adesso; 'YYYY-MM-DD' → mezzanotte dell'istituto;
// data e ora senza fuso → ora dell'istituto; altrimenti new Date(x).
func toInstant(raw json.RawMessage, now time.Time, loc *time.Location) (time.Time, bool) {
	switch configkit.KindOf(raw) {
	case configkit.KindAbsent, configkit.KindNull:
		return now, true
	case configkit.KindString:
		s, _ := configkit.StringOf(raw)
		if s == "" {
			return now, true
		}
		t := configkit.JSTrim(s)
		if m := dateOnlyRE.FindStringSubmatch(t); m != nil {
			return localTime(loc, m[1], m[2], m[3], "0", "0", "0"), true
		}
		if m := localDateTimeRE.FindStringSubmatch(t); m != nil {
			return localTime(loc, m[1], m[2], m[3], m[4], m[5], m[6]), true
		}
		return announcementsapi.ParseJSDateString(s, loc)
	}
	return announcementsapi.JSDate(raw, loc)
}

// localTime è dayjs.tz("Y-M-D h:m:s", fuso): ora locale dell'istituto, con
// i valori fuori intervallo che scorrono come in new Date (30 febbraio → 2
// marzo).
func localTime(loc *time.Location, parts ...string) time.Time {
	n := make([]int, len(parts))
	for i, p := range parts {
		n[i], _ = strconv.Atoi(p)
	}
	return time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], 0, loc)
}

// todayISO è la data 'YYYY-MM-DD' dell'istituto.
func todayISO(t time.Time, loc *time.Location) string { return t.In(loc).Format("2006-01-02") }

// dayDiff è dayjs(to).diff(from, 'day'): giorni interi troncati, corretti
// della differenza di fuso fra i due istanti (cambio dell'ora).
func dayDiff(to, from time.Time, loc *time.Location) float64 {
	_, offFrom := from.In(loc).Zone()
	_, offTo := to.In(loc).Zone()
	ms := float64(to.UnixMilli()-from.UnixMilli()) - float64(offFrom-offTo)*1000
	return math.Trunc(ms / 86_400_000)
}

type agendaUserJSON struct {
	Role        tenantdb.EnumUsersRole `json:"role"`
	DisplayName string                 `json:"displayName"`
	FirstName   *string                `json:"firstName"`
	LastName    *string                `json:"lastName"`
}

type agendaBookingJSON struct {
	ID           int32                      `json:"id"`
	StartTime    jsonx.Time                 `json:"startTime"`
	EndTime      jsonx.Time                 `json:"endTime"`
	Type         *tenantdb.EnumBookingsType `json:"type"`
	Purpose      *string                    `json:"purpose"`
	ConcertTitle *string                    `json:"concertTitle"`
	BookedBy     *agendaUserJSON            `json:"bookedBy"`
}

type agendaRoomJSON struct {
	ID       int32                   `json:"id"`
	Name     string                  `json:"name"`
	Code     *string                 `json:"code"`
	Floor    string                  `json:"floor"`
	Type     *tenantdb.EnumRoomsType `json:"type"`
	Capacity *int32                  `json:"capacity"`
	Bookings []agendaBookingJSON     `json:"bookings"`
}

type agendaBuildingJSON struct {
	ID              int32            `json:"id"`
	Code            *string          `json:"code"`
	Name            string           `json:"name"`
	Floors          json.RawMessage  `json:"floors"`
	DisplayViewMode string           `json:"displayViewMode"`
	Institute       *idNameJSON      `json:"institute"`
	Rooms           []agendaRoomJSON `json:"rooms"`
}

var spacesRE = regexp.MustCompile(`[\s\x{feff}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]+`)

// bookedByLabel è l'etichetta pubblica del prenotante: "Direzione" per gli
// admin, "Prof. Nome Cognome" per i docenti, "Stud." per gli altri.
func bookedByLabel(role tenantdb.EnumUsersRole, first, last string) string {
	switch role {
	case tenantdb.EnumUsersRoleAdmin:
		return "Direzione"
	case tenantdb.EnumUsersRoleDocente:
		return configkit.JSTrim(spacesRE.ReplaceAllString("Prof. "+first+" "+last, " "))
	}
	return "Stud."
}

func (h *handlers) agenda(w http.ResponseWriter, r *http.Request) error {
	loc := h.location(r)
	now := configkit.JSMillis(h.now())
	qs := configkit.Query(r)
	var rangeStart, rangeEnd time.Time
	var responseDate string
	if configkit.Truthy(qs["from"]) || configkit.Truthy(qs["to"]) {
		from, okF := toInstant(qs["from"], now, loc)
		to, okT := toInstant(qs["to"], now, loc)
		if !okF || !okT {
			return apierror.HTTP(http.StatusBadRequest, "Range non valido")
		}
		if dayDiff(to, from, loc) > 14 {
			return apierror.HTTP(http.StatusBadRequest, "Range troppo ampio (max 14 giorni)")
		}
		rangeStart, rangeEnd = startOfDay(from, loc), endOfDay(to, 0, loc)
		responseDate = todayISO(from, loc)
	} else {
		raw := qs["date"]
		if !configkit.Truthy(raw) {
			raw = nil
		}
		date, ok := toInstant(raw, now, loc)
		if !ok {
			return apierror.HTTP(http.StatusBadRequest, "Data non valida")
		}
		rangeStart, rangeEnd = startOfDay(date, loc), endOfDay(date, 0, loc)
		responseDate = todayISO(date, loc)
	}

	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	buildings, err := q.PublicAgendaBuildings(ctx)
	if err != nil {
		return err
	}
	rooms, err := q.PublicAgendaRooms(ctx)
	if err != nil {
		return err
	}
	bookings, err := q.PublicAgendaBookings(ctx, tenantdb.PublicAgendaBookingsParams{RangeStart: rangeStart, RangeEnd: rangeEnd})
	if err != nil {
		return err
	}
	byRoom := map[int32][]agendaBookingJSON{}
	for _, b := range bookings {
		bj := agendaBookingJSON{
			ID: b.ID, StartTime: jsonx.NewTime(b.StartTime), EndTime: jsonx.NewTime(b.EndTime),
			Type: b.Type, Purpose: orNull(b.Purpose),
		}
		if b.ConcertID != nil {
			bj.ConcertTitle = b.ConcertTitle
		}
		if b.UserID != nil && b.UserRole != nil {
			u := &agendaUserJSON{
				Role:        *b.UserRole,
				DisplayName: bookedByLabel(*b.UserRole, deref(b.UserFirstName), deref(b.UserLastName)),
			}
			if *b.UserRole == tenantdb.EnumUsersRoleDocente {
				u.FirstName, u.LastName = b.UserFirstName, b.UserLastName
			}
			bj.BookedBy = u
		}
		byRoom[b.RoomId] = append(byRoom[b.RoomId], bj)
	}
	roomsByBuilding := map[int32][]agendaRoomJSON{}
	for _, rm := range rooms {
		list := byRoom[rm.ID]
		if list == nil {
			list = []agendaBookingJSON{}
		}
		slices.SortStableFunc(list, func(a, b agendaBookingJSON) int {
			return cmp.Compare(time.Time(a.StartTime).UnixMilli(), time.Time(b.StartTime).UnixMilli())
		})
		roomsByBuilding[rm.BuildingId] = append(roomsByBuilding[rm.BuildingId], agendaRoomJSON{
			ID: rm.ID, Name: rm.Name, Code: rm.Code, Floor: rm.Floor, Type: rm.Type, Capacity: rm.Capacity,
			Bookings: list,
		})
	}
	out := make([]agendaBuildingJSON, 0, len(buildings))
	for _, b := range buildings {
		view := string(b.DisplayViewMode)
		if view == "" {
			view = "weekly"
		}
		bj := agendaBuildingJSON{
			ID: b.ID, Code: b.Code, Name: b.Name, Floors: configkit.RawJSON(b.Floors),
			DisplayViewMode: view, Rooms: roomsByBuilding[b.ID],
		}
		if bj.Rooms == nil {
			bj.Rooms = []agendaRoomJSON{}
		}
		if b.InstituteID != nil {
			bj.Institute = &idNameJSON{ID: *b.InstituteID, Name: deref(b.InstituteName)}
		}
		out = append(out, bj)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"date": responseDate, "buildings": out})
}

// ---------------------------------------------------------------------------
// GET /api/public/announcements
// ---------------------------------------------------------------------------

type kioskAnnouncementJSON struct {
	ID          int32       `json:"id"`
	Title       string      `json:"title"`
	Body        string      `json:"body"`
	PublishedAt jsonx.Time  `json:"publishedAt"`
	ExpiresAt   *jsonx.Time `json:"expiresAt"`
	IsPinned    bool        `json:"isPinned"`
}

func (h *handlers) announcements(w http.ResponseWriter, r *http.Request) error {
	qs := configkit.Query(r)
	// Math.max(1, Math.min(30, parseInt(limit, 10) || 10))
	limit := 10.0
	if n, ok := jsParseInt(configkit.ToString(qs["limit"])); ok && n != 0 {
		limit = n
	}
	limit = clamp(limit, 1, 30)
	pinned, _ := configkit.StringOf(qs["pinned"])
	var building *float64
	if configkit.Truthy(qs["building"]) {
		f, ok := configkit.Number(qs["building"])
		if !ok {
			f = math.NaN()
		}
		building = &f
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.AnnActiveFeed(r.Context(), tenantdb.AnnActiveFeedParams{
		Now: configkit.JSMillis(h.now()), PinnedOnly: pinned == "true", Lim: int32(limit * 2),
	})
	if err != nil {
		return err
	}
	out := []kioskAnnouncementJSON{}
	for _, a := range rows {
		if len(out) == int(limit) {
			break
		}
		if !announcementsapi.ParseAudience(a.Audience).MatchesKiosk(building) {
			continue
		}
		out = append(out, kioskAnnouncementJSON{
			ID: a.ID, Title: a.Title, Body: a.Body, PublishedAt: jsonx.NewTime(a.PublishedAt),
			ExpiresAt: jsonx.TimePtr(a.ExpiresAt), IsPinned: a.IsPinned,
		})
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"announcements": out})
}

// jsParseInt è parseInt(s, 10): spazi iniziali, segno, cifre decimali;
// ok=false per NaN.
func jsParseInt(s string) (float64, bool) {
	s = strings.TrimLeftFunc(s, configkit.IsJSSpace)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n, digits := 0.0, 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + float64(c-'0')
		digits++
	}
	if digits == 0 {
		return 0, false
	}
	if neg {
		n = -n
	}
	return n, true
}
