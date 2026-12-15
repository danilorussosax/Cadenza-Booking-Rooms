package structureapi

import (
	"errors"
	"math"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Rotte di /api/structure/* aggiunte dopo le prime letture e scritture
// (queries/tenant/structure_extra.sql):
//
//   - backend/routes/structure/rooms.js: GET /rooms/:id, /rooms/search,
//     /rooms/qr-overview
//   - buildings.js: GET /buildings/checkin-defaults
//   - checkInSettings.js e moduleSettings.js: le impostazioni in lettura
//   - equipment.js ed equipmentTemplates.js: le liste
//   - institutes.js: GET /institutes e /institutes/:id
//   - importExport.js, equipmentTemplates.js: import ed export CSV (csv.go)
//
// Le tre rotte che producono immagini (POST /rooms/:id/photo, GET
// /rooms/:id/qr, GET /rooms/qr/download-all) sono in images.go e qr.go,
// montate solo con Deps.Files (internal/storage, Go puro).
//
// Differenze volute rispetto alla 1.x, oltre a quelle del pacchetto (id non
// numerici → 404, filtri per id non numerici che non trovano nulla):
//
//   - GET /rooms/search: un type fuori dall'ENUM delle aule e una capienza
//     minima infinita non trovano nulla (la 1.x risponde 500 per l'errore di
//     PostgreSQL); from e to si leggono solo nel formato ISO di ECMAScript
//     (le forme "legacy" di new Date, come "Feb 1 2026", danno 400 "from non
//     valido") e un'ora senza offset vale nel fuso dell'istituto (la 1.x usa
//     quello del processo Node); building non intero o fuori da INTEGER non
//     trova nulla (la 1.x lo passa a PostgreSQL: niente o 500).
//   - GET /checkin-settings: callerIp viene da Deps.ClientIP, lo stesso
//     risolutore dell'IP del rate limit e dell'audit (req.ip della 1.x).

// registerExtra monta le rotte di questo file e di csv.go.
func registerExtra(mux Mux, deps Deps) {
	x := &extra{clientIP: deps.ClientIP}
	adminOnly := access.Require(access.StructureManage)
	admin := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(adminOnly(requireIdentity(fn))))
	}
	private := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(requireIdentity(fn)))
	}

	private("GET /api/structure/rooms/{id}", getRoom)
	private("GET /api/structure/rooms/search", searchRooms)
	admin("GET /api/structure/rooms/qr-overview", qrOverview)

	admin("GET /api/structure/buildings/checkin-defaults", buildingsCheckInDefaults)
	admin("GET /api/structure/checkin-settings", x.checkInSettings)
	admin("GET /api/structure/module-settings", moduleSettings)
	admin("GET /api/structure/module-settings/registry", moduleRegistry)

	private("GET /api/structure/equipment", listEquipment)
	private("GET /api/structure/equipment-templates", listTemplates)
	admin("GET /api/structure/equipment-templates/export.csv", exportTemplatesCSV)
	admin("POST /api/structure/equipment-templates/import", importTemplatesCSV)

	private("GET /api/structure/institutes", listInstitutes)
	private("GET /api/structure/institutes/{id}", getInstitute)

	admin("GET /api/structure/export.csv", exportStructureCSV)
	admin("POST /api/structure/import", importStructureCSV)
}

// extra porta le dipendenze delle rotte di questo gruppo.
type extra struct {
	clientIP func(*http.Request) string
}

// ---------------------------------------------------------------------------
// DTO con gli include di queste rotte
// ---------------------------------------------------------------------------

// roomDetailJSON è GET /rooms/:id: l'include "building" c'è sempre (null se
// l'edificio è cancellato: LEFT JOIN nella 1.x), poi "equipment". I campi
// meno profondi nascondono quelli omonimi (omitempty) di roomJSON.
type roomDetailJSON struct {
	roomJSON
	Building  *buildingJSON   `json:"building"`
	Equipment []equipmentJSON `json:"equipment"`
}

// equipmentWithRoomJSON è un'attrezzatura con l'include "room" (senza
// include annidati; null se l'aula è cancellata).
type equipmentWithRoomJSON struct {
	equipmentJSON
	Room *roomJSON `json:"room"`
}

// nestedBuildingJSON è un edificio dentro "buildings" di un istituto: senza
// "institute", con "rooms" (ognuna con "equipment").
type nestedBuildingJSON struct {
	*buildingJSON
	Institute *struct{}  `json:"institute,omitempty"`
	Rooms     []roomJSON `json:"rooms"`
}

// instituteTreeJSON è un istituto con l'include facoltativo "buildings".
type instituteTreeJSON struct {
	*instituteJSON
	Buildings *[]nestedBuildingJSON `json:"buildings,omitempty"`
}

// ---------------------------------------------------------------------------
// Aule
// ---------------------------------------------------------------------------

// getRoom è GET /api/structure/rooms/{id}: l'aula con building (e il suo
// institute) ed equipment. Query: 4.
func getRoom(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	errNotFound := apierror.HTTP(http.StatusNotFound, msgRoomNotFound)
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		return errNotFound
	}
	ctx := r.Context()
	room, err := q.ExtraGetRoom(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	out := roomDetailJSON{roomJSON: newRoom(room)}
	b, err := q.GetBuilding(ctx, room.BuildingId)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return err
	default:
		institutes, err := loadInstitutes(r, q, []int32{b.InstituteId})
		if err != nil {
			return err
		}
		out.Building = newBuilding(b, institutes[b.InstituteId])
	}
	equipment, err := loadEquipment(r, q, []int32{room.ID})
	if err != nil {
		return err
	}
	out.Equipment = equipment[room.ID]
	return writeJSON(w, map[string]any{"room": out})
}

// searchFiltersJSON è "filters" di GET /rooms/search: i filtri come li ha
// capiti il server.
type searchFiltersJSON struct {
	EquipmentTypes []string `json:"equipmentTypes"`
	MinCapacity    jsNum    `json:"minCapacity"`
	BuildingID     *jsNum   `json:"buildingId"`
	Type           *string  `json:"type"`
	From           *string  `json:"from"`
	To             *string  `json:"to"`
}

// jsNum è un numero serializzato come JSON.stringify (NaN e ±Infinity →
// null).
type jsNum float64

// MarshalJSON implementa json.Marshaler.
func (n jsNum) MarshalJSON() ([]byte, error) {
	f := float64(n)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return []byte("null"), nil
	}
	return []byte(jsNumberString(f)), nil
}

// searchRooms è GET /api/structure/rooms/search: aule prenotabili filtrate
// per attrezzature (tutte quelle chieste, quantity ≥ 1 e non guaste),
// capienza minima, edificio, tipo e disponibilità in [from, to). Query: 3 o
// 4 (le prenotazioni solo con from e to).
func searchRooms(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	query := r.URL.Query()
	loc := instituteLocation(r)

	// equipmentType: più valori → ognuno com'è; uno solo → diviso sulle virgole.
	var eqTypes []string
	rawEq := query["equipmentType"]
	if len(rawEq) == 1 {
		rawEq = strings.Split(rawEq[0], ",")
	}
	for _, s := range rawEq {
		if s = jsTrim(s); s != "" {
			eqTypes = append(eqTypes, s)
		}
	}
	if eqTypes == nil {
		eqTypes = []string{}
	}

	// minCapacity: Math.max(0, Number(x) || 0). Più valori → NaN → 0.
	minCapacity := 0.0
	if vals := query["minCapacity"]; len(vals) == 1 {
		if n := parseJSNumber(vals[0]); !math.IsNaN(n) && n > 0 {
			minCapacity = n
		}
	}

	// building: Number(x) || null se valorizzato.
	var buildingID *jsNum
	if vals := query["building"]; len(vals) > 0 && !(len(vals) == 1 && vals[0] == "") {
		n := math.NaN()
		if len(vals) == 1 {
			n = parseJSNumber(vals[0])
		}
		if !math.IsNaN(n) && n != 0 {
			v := jsNum(n)
			buildingID = &v
		}
	}

	roomType := ""
	if vals := query["type"]; len(vals) == 1 {
		roomType = jsTrim(vals[0])
	}

	from, err := searchInstant(query["from"], "from", loc)
	if err != nil {
		return err
	}
	to, err := searchInstant(query["to"], "to", loc)
	if err != nil {
		return err
	}
	if from != nil && to != nil && !from.Before(*to) {
		return apierror.New(apierror.CodeValidationFailed, "from deve precedere to")
	}

	filters := searchFiltersJSON{EquipmentTypes: eqTypes, MinCapacity: jsNum(minCapacity), BuildingID: buildingID}
	if roomType != "" {
		filters.Type = &roomType
	}
	if from != nil {
		s := jsISOString(*from)
		filters.From = &s
	}
	if to != nil {
		s := jsISOString(*to)
		filters.To = &s
	}

	rooms := []roomJSON{}
	params := tenantdb.ExtraSearchRoomsParams{MinCapacity: minCapacity}
	if roomType != "" {
		params.RoomType = &roomType
	}
	skip := false
	if buildingID != nil {
		f := float64(*buildingID)
		if f != math.Trunc(f) || f < math.MinInt32 || f > math.MaxInt32 {
			skip = true // nessun edificio ha un id così
		} else {
			id := int32(f)
			params.BuildingID = &id
		}
	}
	if math.IsInf(minCapacity, 1) {
		skip = true
	}
	if !skip {
		rooms, err = searchRoomRows(r, q, params, eqTypes, from, to)
		if err != nil {
			return err
		}
	}
	return writeJSON(w, struct {
		Rooms   []roomJSON        `json:"rooms"`
		Filters searchFiltersJSON `json:"filters"`
		Total   int               `json:"total"`
	}{rooms, filters, len(rooms)})
}

// searchRoomRows esegue la ricerca vera e propria.
func searchRoomRows(r *http.Request, q *tenantdb.Queries, params tenantdb.ExtraSearchRoomsParams, eqTypes []string, from, to *time.Time) ([]roomJSON, error) {
	ctx := r.Context()
	rows, err := q.ExtraSearchRooms(ctx, params)
	if err != nil {
		return nil, err
	}
	rooms := []roomJSON{}
	if len(rows) == 0 {
		return rooms, nil
	}
	roomIDs := make([]int32, 0, len(rows))
	instituteIDs := make([]int32, 0, 1)
	for _, row := range rows {
		roomIDs = append(roomIDs, row.Room.ID)
		instituteIDs = append(instituteIDs, row.Building.InstituteId)
	}
	equipment, err := loadEquipment(r, q, roomIDs)
	if err != nil {
		return nil, err
	}

	// Attrezzature richieste: l'aula deve averle tutte, funzionanti.
	kept := rows[:0:0]
	for _, row := range rows {
		owned := map[string]bool{}
		for _, e := range equipment[row.Room.ID] {
			if e.Quantity != nil && *e.Quantity >= 1 && (e.IsWorking == nil || *e.IsWorking) && e.Type != nil {
				owned[string(*e.Type)] = true
			}
		}
		ok := true
		for _, t := range eqTypes {
			if !owned[t] {
				ok = false
				break
			}
		}
		if ok {
			kept = append(kept, row)
		}
	}

	// Disponibilità: via le aule con una prenotazione confermata sovrapposta.
	if from != nil && to != nil && len(kept) > 0 {
		ids := make([]int32, 0, len(kept))
		for _, row := range kept {
			ids = append(ids, row.Room.ID)
		}
		busy, err := q.ExtraBusyRoomIDs(ctx, tenantdb.ExtraBusyRoomIDsParams{
			RoomIds: ids, RangeFrom: clampPG(*from), RangeTo: clampPG(*to),
		})
		if err != nil {
			return nil, err
		}
		busySet := map[int32]bool{}
		for _, id := range busy {
			busySet[id] = true
		}
		free := kept[:0:0]
		for _, row := range kept {
			if !busySet[row.Room.ID] {
				free = append(free, row)
			}
		}
		kept = free
	}
	if len(kept) == 0 {
		return rooms, nil
	}

	institutes, err := loadInstitutes(r, q, instituteIDs)
	if err != nil {
		return nil, err
	}
	buildings := make(map[int32]*buildingJSON)
	for _, row := range kept {
		b, ok := buildings[row.Building.ID]
		if !ok {
			b = newBuilding(row.Building, institutes[row.Building.InstituteId])
			buildings[row.Building.ID] = b
		}
		room := newRoom(row.Room)
		room.Building = b
		eq := equipment[row.Room.ID]
		room.Equipment = &eq
		rooms = append(rooms, room)
	}
	return rooms, nil
}

// searchInstant legge from/to: assente o vuoto → nil; altrimenti new Date
// (un parametro ripetuto diventa "a,b" e non è una data) e 400 se non vale.
func searchInstant(vals []string, name string, loc *time.Location) (*time.Time, error) {
	if len(vals) == 0 || (len(vals) == 1 && vals[0] == "") {
		return nil, nil
	}
	t, ok := parseJSDate(strings.Join(vals, ","), loc)
	if !ok {
		return nil, apierror.New(apierror.CodeValidationFailed, name+" non valido")
	}
	return &t, nil
}

// instituteLocation è il fuso dell'istituto della richiesta (INSTITUTION_TZ
// della 1.x, che lo allinea a Institute.timezone), Europe/Rome di ripiego.
func instituteLocation(r *http.Request) *time.Location {
	if t, ok := tenancy.FromContext(r.Context()); ok && t.TimeZone() != nil {
		return t.TimeZone()
	}
	if loc, err := time.LoadLocation(tenancy.DefaultTimeZone); err == nil {
		return loc
	}
	return time.UTC
}

// qrOverviewJSON è una riga di GET /rooms/qr-overview.
type qrOverviewJSON struct {
	ID                    int32              `json:"id"`
	Name                  string             `json:"name"`
	Code                  *string            `json:"code"`
	Building              *qrOverviewBuildig `json:"building"`
	RequireCheckIn        *bool              `json:"requireCheckIn"`
	EffectiveCheckIn      bool               `json:"effectiveCheckIn"`
	InheritedFromBuilding bool               `json:"inheritedFromBuilding"`
	HasQrToken            bool               `json:"hasQrToken"`
	QrTokenUpdatedAt      *jsonx.Time        `json:"qrTokenUpdatedAt"`
}

type qrOverviewBuildig struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

// qrOverview è GET /api/structure/rooms/qr-overview (admin): per ogni aula
// lo stato del token QR (mai il token) e del check-in risolto dalla
// cascata aula → edificio (lib/checkInPolicy.js). Query: 1.
func qrOverview(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ExtraQrOverview(r.Context())
	if err != nil {
		return err
	}
	out := make([]qrOverviewJSON, 0, len(rows))
	for _, row := range rows {
		item := qrOverviewJSON{
			ID: row.ID, Name: row.Name, Code: row.Code,
			RequireCheckIn:        row.RequireCheckIn,
			InheritedFromBuilding: row.RequireCheckIn == nil,
			HasQrToken:            row.QrToken != nil && *row.QrToken != "",
		}
		if row.BuildingID != nil {
			item.Building = &qrOverviewBuildig{ID: *row.BuildingID, Name: deref(row.BuildingName)}
		}
		switch {
		case row.RequireCheckIn != nil:
			item.EffectiveCheckIn = *row.RequireCheckIn
		case row.BuildingCheckInDefault != nil:
			item.EffectiveCheckIn = *row.BuildingCheckInDefault
		}
		if item.HasQrToken {
			t := jsonx.NewTime(row.UpdatedAt)
			item.QrTokenUpdatedAt = &t
		}
		out = append(out, item)
	}
	return writeJSON(w, map[string]any{"rooms": out})
}

// ---------------------------------------------------------------------------
// Edifici e impostazioni
// ---------------------------------------------------------------------------

// buildingsCheckInDefaults è GET /api/structure/buildings/checkin-defaults
// (admin): il check-in generale di ogni edificio con il numero di aule e di
// aule che lo sovrascrivono. Query: 1.
func buildingsCheckInDefaults(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ExtraBuildingsCheckIn(r.Context())
	if err != nil {
		return err
	}
	items := make([]checkInDefaultJSON, 0, len(rows))
	for _, b := range rows {
		items = append(items, checkInDefaultJSON{
			ID: b.ID, Name: b.Name, Code: b.Code, CheckInDefault: b.CheckInDefault,
			RoomsTotal: b.RoomsTotal, RoomsWithOverride: b.RoomsWithOverride,
		})
	}
	return writeJSON(w, map[string]any{"items": items})
}

// checkInSettings è GET /api/structure/checkin-settings (admin): controllo
// di rete del check-in, CIDR ammessi e IP del chiamante (per "Aggiungi mio
// IP corrente").
func (x *extra) checkInSettings(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	inst, err := q.ExtraFirstInstitute(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		return errInstituteNotConfigured
	}
	if err != nil {
		return err
	}
	cidrs := rawJSON(inst.InstituteNetworkCidrs)
	if kindOf(cidrs) != kindArray {
		cidrs = []byte("[]")
	}
	var callerIP *string
	if ip := x.callerIP(r); ip != "" {
		callerIP = &ip
	}
	return writeJSON(w, struct {
		CheckInRequireInstituteNetwork bool    `json:"checkInRequireInstituteNetwork"`
		InstituteNetworkCidrs          any     `json:"instituteNetworkCidrs"`
		CallerIP                       *string `json:"callerIp"`
	}{inst.CheckInRequireInstituteNetwork, cidrs, callerIP})
}

// callerIP è normalizeIp(extractClientIp(req)) della 1.x.
func (x *extra) callerIP(r *http.Request) string {
	ip := ""
	if x.clientIP != nil {
		ip = x.clientIP(r)
	} else if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		ip = h
	} else {
		ip = r.RemoteAddr
	}
	return normalizeIP(ip)
}

// normalizeIP è normalizeIp di lib/network.js: un IPv4 mappato in IPv6
// torna IPv4, un IPv6 in forma compatta; un valore non IP resta com'è.
func normalizeIP(ip string) string {
	if ip == "" {
		return ""
	}
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	if a.Is4In6() {
		return a.Unmap().String()
	}
	return a.String()
}

// moduleSettings è GET /api/structure/module-settings (admin): un booleano
// per modulo del registry. Il valore è quello effettivo: flag dell'admin AND
// entitlement dell'istituto nel registro (tenancy.ModuleEnabledInContext).
func moduleSettings(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	inst, err := q.ExtraFirstInstitute(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		return errInstituteNotConfigured
	}
	if err != nil {
		return err
	}
	return writeJSON(w, effectiveModuleSettings(r, inst.ModuleMonteOreEnabled, inst.ModuleInstrumentLoansEnabled))
}

// effectiveModuleSettings applica l'entitlement del registro ai flag
// dell'admin: un modulo non acquistato risulta sempre spento.
func effectiveModuleSettings(r *http.Request, monteOre, instrumentLoans bool) moduleSettingsJSON {
	ctx := r.Context()
	return moduleSettingsJSON{
		ModuleMonteOreEnabled:        tenancy.ModuleEnabledInContext(ctx, tenancy.ModuleMonteOre, monteOre),
		ModuleInstrumentLoansEnabled: tenancy.ModuleEnabledInContext(ctx, tenancy.ModuleInstrumentLoans, instrumentLoans),
	}
}

// moduleInfoJSON è una voce del registry pubblico dei moduli
// (publicRegistry di services/moduleFlags.js). Available è della 2.0: dice
// se l'istituto ha acquistato il modulo (entitlement del registro); se è
// false l'admin non può attivarlo.
type moduleInfoJSON struct {
	Key            string `json:"key"`
	Column         string `json:"column"`
	Label          string `json:"label"`
	Description    string `json:"description"`
	DefaultEnabled bool   `json:"defaultEnabled"`
	Available      bool   `json:"available"`
}

// moduleRegistry sono i moduli attivabili, con i testi della 1.x.
var moduleRegistry = func() apierror.HandlerFunc {
	modules := []moduleInfoJSON{
		{
			Key: "monteOre", Column: "moduleMonteOreEnabled", Label: "Monte Ore docenti",
			Description:    "Voci di sidebar \"Monte ore\" (utente) e \"Gestione Monte Ore\" (admin). Quando il modulo è disattivato le rotte `/api/monte-ore/*` e `/api/admin/monte-ore/*` ritornano 404 con codice `MODULE_DISABLED`.",
			DefaultEnabled: true,
		},
		{
			Key: "instrumentLoans", Column: "moduleInstrumentLoansEnabled", Label: "Prestito strumenti",
			Description:    "Voci di sidebar \"Strumenti\", \"I miei prestiti\" e \"Gestione strumenti\". Quando il modulo è disattivato le rotte di inventario e prestiti ritornano 404 con codice `MODULE_DISABLED`.",
			DefaultEnabled: true,
		},
	}
	return func(w http.ResponseWriter, r *http.Request) error {
		t, _ := tenancy.FromContext(r.Context())
		out := make([]moduleInfoJSON, len(modules))
		for i, m := range modules {
			m.Available = t.Entitled(m.Key)
			out[i] = m
		}
		return writeJSON(w, map[string]any{"modules": out})
	}
}()

// ---------------------------------------------------------------------------
// Attrezzature e dotazioni
// ---------------------------------------------------------------------------

// listEquipment è GET /api/structure/equipment: filtro roomId, ordine per
// nome, ogni attrezzatura con la sua aula (senza include). Query: 2.
func listEquipment(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := q.ExtraListEquipment(ctx, idFilter(r.URL.Query(), "roomId"))
	if err != nil {
		return err
	}
	out := make([]equipmentWithRoomJSON, 0, len(rows))
	if len(rows) == 0 {
		return writeJSON(w, map[string]any{"equipment": out})
	}
	ids := make([]int32, 0, len(rows))
	for _, e := range rows {
		ids = append(ids, e.RoomId)
	}
	roomRows, err := q.ExtraRoomsByIDs(ctx, uniqueIDs(ids))
	if err != nil {
		return err
	}
	rooms := make(map[int32]*roomJSON, len(roomRows))
	for _, room := range roomRows {
		v := newRoom(room)
		rooms[room.ID] = &v
	}
	for _, e := range rows {
		out = append(out, equipmentWithRoomJSON{equipmentJSON: newEquipment(e), Room: rooms[e.RoomId]})
	}
	return writeJSON(w, map[string]any{"equipment": out})
}

// listTemplates è GET /api/structure/equipment-templates: il catalogo
// delle dotazioni per nome.
func listTemplates(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ExtraListEquipmentTemplates(r.Context())
	if err != nil {
		return err
	}
	out := make([]templateJSON, 0, len(rows))
	for _, t := range rows {
		out = append(out, newTemplate(t))
	}
	return writeJSON(w, map[string]any{"templates": out})
}

// ---------------------------------------------------------------------------
// Istituti
// ---------------------------------------------------------------------------

// listInstitutes è GET /api/structure/institutes: gli istituti per nome;
// con ?full=true ognuno porta buildings → rooms → equipment. Query: 1 o 4.
func listInstitutes(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ExtraListInstitutes(r.Context())
	if err != nil {
		return err
	}
	full := singleValue(r.URL.Query(), "full") == "true"
	out, err := instituteTrees(r, q, rows, full)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institutes": out})
}

// getInstitute è GET /api/structure/institutes/{id}: l'istituto con
// buildings → rooms → equipment. Query: 4.
func getInstitute(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		return errNotFound
	}
	inst, err := q.ExtraGetInstitute(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	out, err := instituteTrees(r, q, []tenantdb.Institute{inst}, true)
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institute": out[0]})
}

// instituteTrees serializza gli istituti, con la struttura se full.
func instituteTrees(r *http.Request, q *tenantdb.Queries, rows []tenantdb.Institute, full bool) ([]instituteTreeJSON, error) {
	out := make([]instituteTreeJSON, 0, len(rows))
	if !full || len(rows) == 0 {
		for _, i := range rows {
			out = append(out, instituteTreeJSON{instituteJSON: newInstitute(i)})
		}
		return out, nil
	}
	ctx := r.Context()
	ids := make([]int32, 0, len(rows))
	for _, i := range rows {
		ids = append(ids, i.ID)
	}
	buildingRows, err := q.ExtraBuildingsByInstituteIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	buildingIDs := make([]int32, 0, len(buildingRows))
	for _, b := range buildingRows {
		buildingIDs = append(buildingIDs, b.ID)
	}
	rooms := map[int32][]roomJSON{}
	if len(buildingIDs) > 0 {
		roomRows, err := q.ListRoomsByBuildingIDs(ctx, buildingIDs)
		if err != nil {
			return nil, err
		}
		roomIDs := make([]int32, 0, len(roomRows))
		for _, room := range roomRows {
			roomIDs = append(roomIDs, room.ID)
		}
		equipment, err := loadEquipment(r, q, roomIDs)
		if err != nil {
			return nil, err
		}
		for _, room := range roomRows {
			v := newRoom(room)
			eq := equipment[room.ID]
			v.Equipment = &eq
			rooms[room.BuildingId] = append(rooms[room.BuildingId], v)
		}
	}
	buildings := map[int32][]nestedBuildingJSON{}
	for _, b := range buildingRows {
		buildings[b.InstituteId] = append(buildings[b.InstituteId], nestedBuildingJSON{
			buildingJSON: newBuilding(b, nil),
			Rooms:        nonNil(rooms[b.ID]),
		})
	}
	for _, i := range rows {
		list := nonNil(buildings[i.ID])
		out = append(out, instituteTreeJSON{instituteJSON: newInstitute(i), Buildings: &list})
	}
	return out, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
