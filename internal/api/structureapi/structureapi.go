// Package structureapi espone la struttura dell'istituto (istituti, edifici,
// aule con attrezzature), i corsi e i livelli di studio, con le stesse
// risposte della 1.x. Letture (questo file):
//
//   - backend/routes/structure/{rooms,buildings,institutes}.js
//   - backend/routes/public.js (GET /institute)
//   - backend/routes/courses.js, backend/routes/courseLevels.js
//
// Stessi stati HTTP, stessi messaggi d'errore, stessi campi JSON e stesso
// annidamento degli include di Sequelize (vedi dto.go). Le query sono in
// queries/tenant/structure.sql e girano sul database dell'istituto della
// richiesta (reqctx.Queries): il pacchetto non apre connessioni da sé.
//
// Differenze volute rispetto alla 1.x:
//
//   - qrToken delle aule (il segreto stampato nel QR di check-in) non esce
//     mai, per nessun ruolo, come nella 1.x dopo la correzione 19e883b: prima
//     GET /rooms e GET /buildings lo mandavano a ogni utente autenticato, che
//     poteva fare il check-in senza essere in aula.
//   - Un id non numerico o fuori dall'intervallo di INTEGER risponde 404 come
//     un id inesistente (la 1.x su PostgreSQL risponde 500 per l'errore di
//     cast; su SQLite 404). Lo stesso vale per i filtri buildingId e
//     instituteId: un valore non numerico non trova nulla.
package structureapi

import (
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/checkin"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/storage"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Messaggi d'errore identici alla 1.x (httpError senza codice).
const (
	msgBuildingNotFound = "Edificio non trovato"
	msgCourseNotFound   = "Corso non trovato"
	msgNotAuthenticated = "Non autenticato"
)

// Deps sono le dipendenze delle rotte.
type Deps struct {
	// Authenticate avvolge le rotte che richiedono il login: verifica il
	// token e mette l'identità nel contesto (auth.ContextWithIdentity), come
	// authenticate della 1.x. Nella composizione del core è
	// auth.Service.Authenticate(store). Obbligatorio: senza, Register va in
	// panic invece di esporre le rotte riservate senza controllo.
	Authenticate func(http.Handler) http.Handler

	// UploadsDir è la cartella dei file caricati, servita come /storage/<file>
	// (backend/uploads della 1.x): logo dell'istituto e foto delle aule. Vuota:
	// l'upload del logo risponde 500 e le cancellazioni non toccano il disco.
	// Ignorata se c'è Files.
	UploadsDir string

	// Files è l'archivio dei file dell'istituto della richiesta
	// (internal/storage): logo, foto delle aule e logo nei cartelli QR. Se
	// impostato sostituisce UploadsDir e monta le rotte di images.go (foto
	// delle aule, cartelli QR); nil → quelle rotte non esistono.
	Files *storage.Files

	// CheckIn sono le soglie di check-in stampate nel cartello QR (minuti di
	// tolleranza); nil → checkin.Default.
	CheckIn *checkin.Thresholds

	// PublicBaseURL dà la base degli URL stampati nei QR di check-in
	// (FRONTEND_URL della 1.x). Nil o vuota: protocollo e host della richiesta.
	PublicBaseURL func(r *http.Request) string

	// Logger riceve gli avvisi delle pulizie dei file (best effort).
	// Nil: slog.Default().
	Logger *slog.Logger

	// ClientIP dà l'IP del client (req.ip della 1.x) per il callerIp di GET
	// /checkin-settings: nel core lo stesso risolutore del rate limit e
	// dell'audit (httpx.Security.ClientIP). Nil: l'host di RemoteAddr.
	ClientIP func(*http.Request) string
}

// Mux è ciò su cui Register monta le rotte: *http.ServeMux (test) oppure il
// Registrar di httpx.Router.Tenant, che le avvolge con tenant e DB.
type Mux interface {
	Handle(pattern string, handler http.Handler)
}

// Register monta le rotte su mux. Il database dell'istituto (reqctx) deve
// essere già nel contesto della richiesta, messo dal middleware del core.
//
// Pubbliche (nessun login, come nella 1.x):
//
//	GET /api/structure/institutes/public
//	GET /api/public/institute
//	GET /api/courses
//	GET /api/courses/{id}
//	GET /api/course-levels
//
// Con login (deps.Authenticate):
//
//	GET /api/structure/rooms
//	GET /api/structure/buildings
//	GET /api/structure/buildings/{id}
//
// Solo admin: le scritture di strutture e corsi, elencate in write.go.
func Register(mux Mux, deps Deps) {
	if deps.Authenticate == nil {
		panic("structureapi: Deps.Authenticate obbligatorio")
	}
	public := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, fn)
	}
	private := func(pattern string, fn apierror.HandlerFunc) {
		mux.Handle(pattern, deps.Authenticate(requireIdentity(fn)))
	}

	public("GET /api/structure/institutes/public", getPublicInstituteInfo)
	public("GET /api/public/institute", getPublicInstituteSummary)
	public("GET /api/courses", listCourses)
	public("GET /api/courses/{id}", getCourse)
	public("GET /api/course-levels", listCourseLevels)

	private("GET /api/structure/rooms", listRooms)
	private("GET /api/structure/buildings", listBuildings)
	private("GET /api/structure/buildings/{id}", getBuilding)

	registerWrites(mux, deps)
	registerExtra(mux, deps)  // reads_extra.go: le altre rotte di /api/structure
	registerImages(mux, deps) // images.go: foto delle aule e cartelli QR (con Deps.Files)
}

// requireIdentity è una seconda difesa dietro Authenticate: una rotta
// riservata non risponde mai senza identità nel contesto.
func requireIdentity(next apierror.HandlerFunc) apierror.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); !ok {
			return apierror.HTTP(http.StatusUnauthorized, msgNotAuthenticated)
		}
		return next(w, r)
	}
}

// errNoTenantDB: manca il database dell'istituto nel contesto. È un errore di
// composizione, quindi un 500 generico.
var errNoTenantDB = errors.New("structureapi: nessun database dell'istituto nel contesto")

func queries(r *http.Request) (*tenantdb.Queries, error) {
	q, ok := reqctx.Queries(r.Context())
	if !ok {
		return nil, errNoTenantDB
	}
	return q, nil
}

// ---------------------------------------------------------------------------
// Aule
// ---------------------------------------------------------------------------

// listRooms è GET /api/structure/rooms (rooms.js). Filtri: buildingId,
// bookable=true. Ordine per nome. Ogni aula porta building (con institute) ed
// equipment. Nessun filtro per ruolo: la 1.x mostra a tutti gli utenti
// autenticati anche le aule non prenotabili o riservate ad altri ruoli e
// corsi (allowedRoles/allowedCourseIds valgono solo alla prenotazione).
//
// Query: 3 in tutto, qualunque sia il numero di aule.
func listRooms(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	query := r.URL.Query()
	rows, err := q.ListRoomsWithBuilding(ctx, tenantdb.ListRoomsWithBuildingParams{
		BuildingIds:  idFilter(query, "buildingId"),
		OnlyBookable: singleValue(query, "bookable") == "true",
	})
	if err != nil {
		return err
	}
	rooms := make([]roomJSON, 0, len(rows))
	if len(rows) == 0 {
		return writeJSON(w, map[string]any{"rooms": rooms})
	}

	instituteIDs := make([]int32, 0, 1)
	roomIDs := make([]int32, 0, len(rows))
	for _, row := range rows {
		instituteIDs = append(instituteIDs, row.Building.InstituteId)
		roomIDs = append(roomIDs, row.Room.ID)
	}
	institutes, err := loadInstitutes(r, q, instituteIDs)
	if err != nil {
		return err
	}
	equipment, err := loadEquipment(r, q, roomIDs)
	if err != nil {
		return err
	}

	// Un edificio condiviso da più aule si serializza una volta sola.
	buildings := make(map[int32]*buildingJSON)
	for _, row := range rows {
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
	return writeJSON(w, map[string]any{"rooms": rooms})
}

// ---------------------------------------------------------------------------
// Edifici
// ---------------------------------------------------------------------------

// listBuildings è GET /api/structure/buildings (buildings.js). Filtro:
// instituteId. Ordine per nome. Ogni edificio porta institute e rooms (senza
// equipment). Query: 3 in tutto.
func listBuildings(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	rows, err := q.ListBuildings(ctx, idFilter(r.URL.Query(), "instituteId"))
	if err != nil {
		return err
	}
	buildings := make([]*buildingJSON, 0, len(rows))
	if len(rows) == 0 {
		return writeJSON(w, map[string]any{"buildings": buildings})
	}

	instituteIDs := make([]int32, 0, 1)
	buildingIDs := make([]int32, 0, len(rows))
	for _, b := range rows {
		instituteIDs = append(instituteIDs, b.InstituteId)
		buildingIDs = append(buildingIDs, b.ID)
	}
	institutes, err := loadInstitutes(r, q, instituteIDs)
	if err != nil {
		return err
	}
	roomRows, err := q.ListRoomsByBuildingIDs(ctx, buildingIDs)
	if err != nil {
		return err
	}
	rooms := make(map[int32][]roomJSON, len(rows))
	for _, room := range roomRows {
		rooms[room.BuildingId] = append(rooms[room.BuildingId], newRoom(room))
	}
	for _, b := range rows {
		out := newBuilding(b, institutes[b.InstituteId])
		list := nonNil(rooms[b.ID])
		out.Rooms = &list
		buildings = append(buildings, out)
	}
	return writeJSON(w, map[string]any{"buildings": buildings})
}

// getBuilding è GET /api/structure/buildings/{id}: l'edificio con institute
// e rooms, e per ogni aula le sue equipment. Query: 4 in tutto.
func getBuilding(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		return apierror.HTTP(http.StatusNotFound, msgBuildingNotFound)
	}
	ctx := r.Context()
	b, err := q.GetBuilding(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return apierror.HTTP(http.StatusNotFound, msgBuildingNotFound)
	}
	if err != nil {
		return err
	}
	institutes, err := loadInstitutes(r, q, []int32{b.InstituteId})
	if err != nil {
		return err
	}
	roomRows, err := q.ListRoomsByBuildingIDs(ctx, []int32{b.ID})
	if err != nil {
		return err
	}
	roomIDs := make([]int32, 0, len(roomRows))
	for _, room := range roomRows {
		roomIDs = append(roomIDs, room.ID)
	}
	equipment, err := loadEquipment(r, q, roomIDs)
	if err != nil {
		return err
	}
	rooms := make([]roomJSON, 0, len(roomRows))
	for _, room := range roomRows {
		out := newRoom(room)
		eq := equipment[room.ID]
		out.Equipment = &eq
		rooms = append(rooms, out)
	}
	out := newBuilding(b, institutes[b.InstituteId])
	out.Rooms = &rooms
	return writeJSON(w, map[string]any{"building": out})
}

// ---------------------------------------------------------------------------
// Istituto (pubblico)
// ---------------------------------------------------------------------------

// getPublicInstituteInfo è GET /api/structure/institutes/public: anagrafica e
// dati legali del primo istituto, pubblici per la privacy policy (art. 13
// GDPR). {"institute": null} se non c'è alcun istituto.
func getPublicInstituteInfo(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	row, err := q.GetPublicInstituteInfo(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		return writeJSON(w, map[string]any{"institute": nil})
	}
	if err != nil {
		return err
	}
	// I flag dei moduli che il frontend usa per il menu sono quelli
	// effettivi: flag dell'admin AND entitlement del registro.
	info := newPublicInstituteInfo(row)
	eff := effectiveModuleSettings(r, info.ModuleMonteOreEnabled, info.ModuleInstrumentLoansEnabled)
	info.ModuleMonteOreEnabled, info.ModuleInstrumentLoansEnabled = eff.ModuleMonteOreEnabled, eff.ModuleInstrumentLoansEnabled
	return writeJSON(w, map[string]any{"institute": info})
}

// getPublicInstituteSummary è GET /api/public/institute: solo id, nome,
// codice, città, logo e copyright del primo istituto.
func getPublicInstituteSummary(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	row, err := q.GetPublicInstituteSummary(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		return writeJSON(w, map[string]any{"institute": nil})
	}
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"institute": newPublicInstituteSummary(row)})
}

// ---------------------------------------------------------------------------
// Corsi e livelli (pubblici)
// ---------------------------------------------------------------------------

// listCourses è GET /api/courses: pubblico perché serve alla registrazione.
// Solo i corsi attivi, tutti con active=false. Ordine per codice. Stessi
// campi con o senza login, come nella 1.x.
func listCourses(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	onlyActive := singleValue(r.URL.Query(), "active") != "false"
	rows, err := q.ListCourses(r.Context(), onlyActive)
	if err != nil {
		return err
	}
	courses := make([]courseJSON, 0, len(rows))
	for _, c := range rows {
		courses = append(courses, newCourse(c))
	}
	return writeJSON(w, map[string]any{"courses": courses})
}

// getCourse è GET /api/courses/{id}, pubblico.
func getCourse(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	id, ok := parseID(r.PathValue("id"))
	if !ok {
		return apierror.HTTP(http.StatusNotFound, msgCourseNotFound)
	}
	c, err := q.GetCourse(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return apierror.HTTP(http.StatusNotFound, msgCourseNotFound)
	}
	if err != nil {
		return err
	}
	return writeJSON(w, map[string]any{"course": newCourse(c)})
}

// listCourseLevels è GET /api/course-levels, pubblico: ordine per sortOrder
// e poi per nome. La chiave della risposta è "levels".
func listCourseLevels(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ListCourseLevels(r.Context())
	if err != nil {
		return err
	}
	levels := make([]courseLevelJSON, 0, len(rows))
	for _, l := range rows {
		levels = append(levels, newCourseLevel(l))
	}
	return writeJSON(w, map[string]any{"levels": levels})
}

// ---------------------------------------------------------------------------
// Caricamento per lotti degli include
// ---------------------------------------------------------------------------

// loadInstitutes carica in una query gli istituti indicati (gli id ripetuti
// contano una volta). Un istituto cancellato manca dalla mappa e
// l'include vale null, come la LEFT JOIN paranoid della 1.x.
func loadInstitutes(r *http.Request, q *tenantdb.Queries, ids []int32) (map[int32]*instituteJSON, error) {
	rows, err := q.ListInstitutesByIDs(r.Context(), uniqueIDs(ids))
	if err != nil {
		return nil, err
	}
	out := make(map[int32]*instituteJSON, len(rows))
	for _, i := range rows {
		out[i.ID] = newInstitute(i)
	}
	return out, nil
}

// loadEquipment carica in una query le attrezzature delle aule indicate,
// raggruppate per aula. Ogni aula indicata ha una slice non nil ([] se non
// ha attrezzature).
func loadEquipment(r *http.Request, q *tenantdb.Queries, roomIDs []int32) (map[int32][]equipmentJSON, error) {
	out := make(map[int32][]equipmentJSON, len(roomIDs))
	for _, id := range roomIDs {
		out[id] = []equipmentJSON{}
	}
	if len(roomIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListEquipmentByRoomIDs(r.Context(), roomIDs)
	if err != nil {
		return nil, err
	}
	for _, e := range rows {
		out[e.RoomId] = append(out[e.RoomId], newEquipment(e))
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Parametri
// ---------------------------------------------------------------------------

// parseID interpreta un id di percorso come lo cast di PostgreSQL a integer
// (spazi ai lati, segno, zeri iniziali). false se non è un INTEGER valido:
// l'handler risponde 404 come per un id inesistente.
func parseID(s string) (int32, bool) {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil {
		return 0, false
	}
	return int32(n), true
}

// idFilter legge un filtro per id dalla query string come la 1.x
// (where[name] = req.query[name] se valorizzato):
//
//   - assente o vuoto → nil, nessun filtro;
//   - uno o più valori (?x=1&x=2 diventa IN) → gli id validi; i valori non
//     numerici non trovano nulla, quindi con soli valori non validi il
//     filtro è un insieme vuoto e la lista è vuota.
func idFilter(query map[string][]string, name string) []int32 {
	values := query[name]
	if len(values) == 0 || (len(values) == 1 && values[0] == "") {
		return nil
	}
	ids := make([]int32, 0, len(values))
	for _, v := range values {
		if id, ok := parseID(v); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// singleValue restituisce il valore di un parametro solo se compare una volta:
// in Express un parametro ripetuto diventa un array e i confronti della 1.x
// con una stringa (bookable === 'true', active !== 'false') falliscono.
func singleValue(query map[string][]string, name string) string {
	if values := query[name]; len(values) == 1 {
		return values[0]
	}
	return ""
}

func uniqueIDs(ids []int32) []int32 {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// writeJSON risponde 200 come res.json di Express: JSON.stringify (niente
// escape HTML, nessun a capo finale) e Content-Type con charset.
func writeJSON(w http.ResponseWriter, v any) error {
	body, err := marshalJSON(v)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	// Un errore di scrittura qui è il client che ha chiuso: niente da fare.
	_, _ = w.Write(body)
	return nil
}
