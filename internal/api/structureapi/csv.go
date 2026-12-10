package structureapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Import ed export CSV della struttura e del catalogo delle dotazioni:
// backend/routes/structure/importExport.js, equipmentTemplates.js e
// backend/services/structureImporter.js. Stessi formati (csv-stringify con
// ";" e stringhe sempre tra virgolette, BOM UTF-8), stesse regole di
// riconoscimento delle colonne e stesso esito riga per riga.

// ---------------------------------------------------------------------------
// Scrittura CSV (csv-stringify/sync con delimiter ';' e quoted_string)
// ---------------------------------------------------------------------------

// bom è il byte order mark UTF-8 (U+FEFF).
var bom = string(rune(0xFEFF))

// csvNull è una cella vuota senza virgolette (null/undefined in
// csv-stringify); le stringhe, anche vuote, sono sempre tra virgolette; i
// numeri no.
type csvNull struct{}

func csvEncode(rows [][]any) string {
	var b strings.Builder
	b.WriteString(bom) // BOM: Excel apre bene gli accenti
	for _, row := range rows {
		for i, cell := range row {
			if i > 0 {
				b.WriteByte(';')
			}
			switch v := cell.(type) {
			case string:
				b.WriteByte('"')
				b.WriteString(strings.ReplaceAll(v, `"`, `""`))
				b.WriteByte('"')
			case int32:
				b.WriteString(strconv.FormatInt(int64(v), 10))
			case csvNull:
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// writeCSV risponde come res.send della 1.x con un CSV in allegato.
func writeCSV(w http.ResponseWriter, filename, body string) error {
	h := w.Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+headerSafe(filename)+`"`)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
	return nil
}

// headerSafe toglie da un nome di file i caratteri che non possono stare in
// un header HTTP (controllo) o che chiudono il filename (virgolette). La
// 1.x risponde 500 se il codice dell'istituto ha caratteri non Latin-1.
func headerSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, s)
}

// today è la data UTC di new Date().toISOString().slice(0, 10).
func today() string { return time.Now().UTC().Format("2006-01-02") }

// csvCollator ordina come a.localeCompare(b) di Node (ICU, collazione di
// base CLDR).
var csvCollator = collate.New(language.Und)

func localeSort[T any](items []T, name func(T) string) {
	slices.SortStableFunc(items, func(a, b T) int {
		return csvCollator.CompareString(name(a), name(b))
	})
}

// ---------------------------------------------------------------------------
// Dotazioni
// ---------------------------------------------------------------------------

// exportTemplatesCSV è GET /api/structure/equipment-templates/export.csv
// (admin): una colonna "Dotazione", rileggibile dall'import.
func exportTemplatesCSV(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	rows, err := q.ExtraListEquipmentTemplates(r.Context())
	if err != nil {
		return err
	}
	out := [][]any{{"Dotazione"}}
	for _, t := range rows {
		out = append(out, []any{t.Name})
	}
	return writeCSV(w, "dotazioni-"+today()+".csv", csvEncode(out))
}

// templateHeaders sono le intestazioni riconosciute nella prima riga.
var templateHeaders = []string{"dotazione", "dotazioni", "nome", "name", "attrezzatura"}

// stripQuotes è s.replace(/^"|"$/g, "") della 1.x: toglie una virgoletta
// in testa e una in coda.
func stripQuotes(s string) string {
	s = strings.TrimPrefix(s, `"`)
	return strings.TrimSuffix(s, `"`)
}

// rowError è un errore di riga dell'import: { row, message }.
type rowError struct {
	Row     any    `json:"row"`
	Message string `json:"message"`
}

// importTemplatesCSV è POST /api/structure/equipment-templates/import
// (admin): una dotazione per riga (prima riga d'intestazione facoltativa);
// i nomi già presenti si saltano. Come la 1.x, una riga alla volta e fuori
// da una transazione: un errore resta nella sua riga.
func importTemplatesCSV(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	csv, _ := stringOf(b["csv"])
	if jsTrim(csv) == "" {
		return apierror.HTTP(http.StatusBadRequest, `Body "csv" mancante`)
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	var lines []string
	for _, l := range splitLines(csv) {
		if l = jsTrim(l); l != "" {
			lines = append(lines, l)
		}
	}
	start := 0
	if len(lines) > 0 && slices.Contains(templateHeaders, stripQuotes(strings.ToLower(lines[0]))) {
		start = 1
	}
	created, skipped := 0, 0
	errs := []rowError{}
	ctx := r.Context()
	for i := start; i < len(lines); i++ {
		name := jsTrim(stripQuotes(lines[i]))
		if name == "" {
			errs = append(errs, rowError{i + 1, "Riga vuota"})
			continue
		}
		_, err := q.ExtraTemplateByName(ctx, name)
		switch {
		case err == nil:
			skipped++
			continue
		case !errors.Is(err, pgx.ErrNoRows):
			if msg, ok := rowDBError(err); ok {
				errs = append(errs, rowError{i + 1, msg})
				continue
			}
			return err
		}
		_, err = q.InsertEquipmentTemplate(ctx, tenantdb.InsertEquipmentTemplateParams{
			Name: name, Type: tenantdb.EnumEquipmentTemplatesTypeAltro, Now: now(),
		})
		if err != nil {
			if msg, ok := rowDBError(err); ok {
				errs = append(errs, rowError{i + 1, msg})
				continue
			}
			return err
		}
		created++
	}
	return writeJSON(w, map[string]any{"result": struct {
		RowsTotal int        `json:"rowsTotal"`
		Created   int        `json:"created"`
		Skipped   int        `json:"skipped"`
		Errors    []rowError `json:"errors"`
	}{len(lines) - start, created, skipped, errs}})
}

// rowDBError è err.message di un errore di Sequelize su una riga: "Validation
// error" per un vincolo UNIQUE, altrimenti il messaggio di PostgreSQL. ok è
// false per gli errori che non vengono dal database (connessione, contesto).
func rowDBError(err error) (string, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return "", false
	}
	if pgErr.Code == sqlstateUnique {
		return "Validation error", true
	}
	return pgErr.Message, true
}

// lineSplitRe è /\r?\n/.
var lineSplitRe = regexp.MustCompile(`\r?\n`)

func splitLines(s string) []string { return lineSplitRe.Split(s, -1) }

// ---------------------------------------------------------------------------
// Export della struttura
// ---------------------------------------------------------------------------

// structureHeaders sono le colonne dell'export, rileggibili dall'import.
var structureHeaders = []any{
	"Edificio", "Codice edificio", "Indirizzo edificio", "Piano", "Aula", "Codice aula",
	"Capienza", "Tipo aula", "Prenotabile", "Attrezzatura", "Tipo attrezzatura", "Marca",
	"Modello", "Quantità",
}

// jsParseIntPrefix è parseInt(s, 10): spazi iniziali, segno, cifre fino al
// primo carattere non cifra. ok=false per NaN.
var intPrefixRe = regexp.MustCompile(`^[+-]?[0-9]+`)

func jsParseIntPrefix(s string) (float64, bool) {
	m := intPrefixRe.FindString(strings.TrimLeftFunc(s, func(r rune) bool { return jsTrim(string(r)) == "" }))
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil && !isRangeErr(err) {
		return 0, false
	}
	return f, true
}

func isRangeErr(err error) bool {
	var ne *strconv.NumError
	return errors.As(err, &ne) && ne.Err == strconv.ErrRange
}

// int32ID dice se un numero è un id che può stare in INTEGER.
func int32ID(f float64) (int32, bool) {
	if f != math.Trunc(f) || f < math.MinInt32 || f > math.MaxInt32 {
		return 0, false
	}
	return int32(f), true
}

func orEmpty(p *string) any {
	if p == nil || *p == "" {
		return ""
	}
	return *p
}

func intOrEmpty(p *int32) any {
	if p == nil {
		return ""
	}
	return *p
}

// exportStructureCSV è GET /api/structure/export.csv?instituteId=… (admin):
// una riga per edificio × aula × attrezzatura; aule senza attrezzature ed
// edifici senza aule con le colonne vuote.
func exportStructureCSV(w http.ResponseWriter, r *http.Request) error {
	q, err := queries(r)
	if err != nil {
		return err
	}
	raw, ok := jsParseIntPrefix(strings.Join(r.URL.Query()["instituteId"], ","))
	if !ok || raw == 0 {
		return apierror.HTTP(http.StatusBadRequest, "instituteId obbligatorio")
	}
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, ok := int32ID(raw)
	if !ok {
		return errNotFound
	}
	ctx := r.Context()
	inst, err := q.ExtraGetInstitute(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	}
	if err != nil {
		return err
	}
	buildings, err := q.ExtraBuildingsByInstituteIDs(ctx, []int32{id})
	if err != nil {
		return err
	}
	rooms := map[int32][]tenantdb.Room{}
	equipment := map[int32][]tenantdb.Equipment{}
	if len(buildings) > 0 {
		ids := make([]int32, 0, len(buildings))
		for _, b := range buildings {
			ids = append(ids, b.ID)
		}
		roomRows, err := q.ListRoomsByBuildingIDs(ctx, ids)
		if err != nil {
			return err
		}
		roomIDs := make([]int32, 0, len(roomRows))
		for _, room := range roomRows {
			rooms[room.BuildingId] = append(rooms[room.BuildingId], room)
			roomIDs = append(roomIDs, room.ID)
		}
		if len(roomIDs) > 0 {
			eqRows, err := q.ListEquipmentByRoomIDs(ctx, roomIDs)
			if err != nil {
				return err
			}
			for _, e := range eqRows {
				equipment[e.RoomId] = append(equipment[e.RoomId], e)
			}
		}
	}

	out := [][]any{structureHeaders}
	for _, b := range buildings {
		bRooms := rooms[b.ID]
		localeSort(bRooms, func(x tenantdb.Room) string { return x.Name })
		if len(bRooms) == 0 {
			out = append(out, []any{b.Name, orEmpty(b.Code), orEmpty(b.Address), "", "", "", "", "", "", "", "", "", "", ""})
			continue
		}
		for _, room := range bRooms {
			typ := any("")
			if room.Type != nil && *room.Type != "" {
				typ = string(*room.Type)
			}
			bookable := "no"
			if room.IsBookable != nil && *room.IsBookable {
				bookable = "si"
			}
			head := []any{b.Name, orEmpty(b.Code), orEmpty(b.Address), room.Floor, room.Name, orEmpty(room.Code),
				intOrEmpty(room.Capacity), typ, bookable}
			if room.Floor == "" {
				head[3] = ""
			}
			eq := equipment[room.ID]
			localeSort(eq, func(x tenantdb.Equipment) string { return x.Name })
			if len(eq) == 0 {
				out = append(out, append(slices.Clone(head), "", "", "", "", ""))
				continue
			}
			for _, e := range eq {
				etyp := any("")
				if e.Type != nil && *e.Type != "" {
					etyp = string(*e.Type)
				}
				out = append(out, append(slices.Clone(head), e.Name, etyp, orEmpty(e.Brand), orEmpty(e.Model), intOrEmpty(e.Quantity)))
			}
		}
	}
	code := strconv.Itoa(int(inst.ID))
	if inst.Code != nil && *inst.Code != "" {
		code = *inst.Code
	}
	return writeCSV(w, "struttura-"+code+"-"+today()+".csv", csvEncode(out))
}

// ---------------------------------------------------------------------------
// Import della struttura (services/structureImporter.js)
// ---------------------------------------------------------------------------

var (
	importRoomTypes      = []string{"studio", "sala_prove", "aula_concerti", "classe", "aula_didattica", "altro"}
	importEquipmentTypes = []string{
		"pianoforte", "pianoforte_a_coda", "organo", "clavicembalo", "leggio", "amplificatore",
		"mixer", "microfono", "computer", "proiettore", "lavagna", "sedia", "altro",
	}
)

// importHeaderMap porta le intestazioni (trim, minuscole) al campo canonico.
var importHeaderMap = map[string]string{
	"edificio": "building", "nome edificio": "building", "nome_edificio": "building", "building": "building",
	"codice edificio": "buildingCode", "codice_edificio": "buildingCode", "building code": "buildingCode",
	"indirizzo": "buildingAddress", "indirizzo edificio": "buildingAddress", "indirizzo_edificio": "buildingAddress", "address": "buildingAddress",
	"piano": "floor", "floor": "floor",
	"aula": "room", "nome aula": "room", "nome_aula": "room", "room": "room",
	"codice aula": "roomCode", "codice_aula": "roomCode", "room code": "roomCode",
	"capienza": "capacity", "capacita": "capacity", "capacità": "capacity", "capacity": "capacity",
	"tipo aula": "roomType", "tipo_aula": "roomType", "tipo": "roomType", "room type": "roomType",
	"prenotabile": "bookable", "bookable": "bookable",
	"attrezzatura": "equipment", "nome attrezzatura": "equipment", "nome_attrezzatura": "equipment", "equipment": "equipment",
	"tipo attrezzatura": "equipmentType", "tipo_attrezzatura": "equipmentType", "equipment type": "equipmentType",
	"marca": "equipmentBrand", "brand": "equipmentBrand", "modello": "equipmentModel", "model": "equipmentModel",
	"quantita": "equipmentQuantity", "quantità": "equipmentQuantity", "qty": "equipmentQuantity", "quantity": "equipmentQuantity",
}

// parseImportCSV è parseCSV della 1.x: delimitatore scelto sulla prima riga
// (";" se è il più frequente o pari, poi tab, poi ","), virgolette con ""
// come escape, campi su più righe, righe tutte vuote scartate.
func parseImportCSV(text string) [][]string {
	if text == "" {
		return nil
	}
	text = strings.TrimPrefix(text, bom)
	head := splitLines(text)[0]
	semi, comma, tab := strings.Count(head, ";"), strings.Count(head, ","), strings.Count(head, "\t")
	delim := ','
	if semi >= comma && semi >= tab {
		delim = ';'
	} else if tab > comma {
		delim = '\t'
	}
	var rows [][]string
	var row []string
	var field strings.Builder
	inQuotes := false
	keep := func(row []string) bool {
		for _, f := range row {
			if jsTrim(f) != "" {
				return true
			}
		}
		return false
	}
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		if inQuotes {
			switch {
			case c == '"' && i+1 < len(runes) && runes[i+1] == '"':
				field.WriteRune('"')
				i++
			case c == '"':
				inQuotes = false
			default:
				field.WriteRune(c)
			}
			continue
		}
		switch c {
		case '"':
			inQuotes = true
		case delim:
			row = append(row, field.String())
			field.Reset()
		case '\n':
			row = append(row, field.String())
			field.Reset()
			if keep(row) {
				rows = append(rows, row)
			}
			row = nil
		case '\r':
		default:
			field.WriteRune(c)
		}
	}
	if field.Len() > 0 || len(row) > 0 {
		row = append(row, field.String())
		if keep(row) {
			rows = append(rows, row)
		}
	}
	return rows
}

// importRow è una riga di dati: i campi canonici non vuoti e il numero di
// riga (fra le righe non vuote, intestazione = 1). Una colonna "_line"
// sovrascrive il numero, come nella 1.x.
type importRow struct {
	fields map[string]string
	line   any
}

func (r importRow) get(k string) string { return r.fields[k] }

func rowsToObjects(matrix [][]string) []importRow {
	if len(matrix) == 0 {
		return nil
	}
	headers := make([]string, len(matrix[0]))
	for i, h := range matrix[0] {
		headers[i] = strings.ToLower(jsTrim(h))
	}
	out := make([]importRow, 0, len(matrix)-1)
	for idx, cells := range matrix[1:] {
		row := importRow{fields: map[string]string{}, line: idx + 2}
		for i, h := range headers {
			key := h
			if k, ok := importHeaderMap[h]; ok {
				key = k
			}
			val := ""
			if i < len(cells) {
				val = jsTrim(cells[i])
			}
			if val == "" {
				continue
			}
			if key == "_line" {
				row.line = val
				continue
			}
			row.fields[key] = val
		}
		out = append(out, row)
	}
	return out
}

// importParseBool è parseBool(v, true).
func importParseBool(v string) bool {
	if v == "" {
		return true
	}
	switch strings.ToLower(jsTrim(v)) {
	case "no", "false", "0", "n", "off":
		return false
	}
	return true
}

// errIntRange è l'errore di PostgreSQL per un intero fuori da INTEGER (la
// 1.x lo passa al database e risponde 500).
var errIntRange = errors.New("structureapi: valore fuori dall'intervallo di integer")

// clampInt è clampInt(v, def, 1): parseInt e minimo 1, altrimenti def.
func clampInt(v string, def *int32) (*int32, error) {
	n, ok := jsParseIntPrefix(v)
	if !ok || n < 1 || math.IsInf(n, 0) {
		return def, nil
	}
	if n > math.MaxInt32 {
		return nil, errIntRange
	}
	x := int32(n)
	return &x, nil
}

func pickEnum(v string, allowed []string, def string) string {
	if v == "" {
		return def
	}
	s := strings.ToLower(jsTrim(v))
	if slices.Contains(allowed, s) {
		return s
	}
	return def
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// importSummary è il risultato dell'import, nella forma piatta della rotta.
type importSummary struct {
	Parsed            int        `json:"parsed"`
	BuildingsCreated  int        `json:"buildingsCreated"`
	BuildingsUpdated  int        `json:"buildingsUpdated"`
	RoomsCreated      int        `json:"roomsCreated"`
	RoomsUpdated      int        `json:"roomsUpdated"`
	EquipmentCreated  int        `json:"equipmentCreated"`
	EquipmentUpdated  int        `json:"equipmentUpdated"`
	Skipped           int        `json:"skipped"`
	Errors            []rowError `json:"errors"`
	instituteID       int32
	importedBuildings []importGroup
}

type importGroup struct {
	name string
	rows []importRow
}

// importStructureCSV è POST /api/structure/import (admin): { instituteId,
// csv }. Upsert idempotente per (istituto, nome edificio), (edificio, nome
// aula), (aula, nome attrezzatura), tutto in una transazione.
func importStructureCSV(w http.ResponseWriter, r *http.Request) error {
	b, err := readBody(w, r)
	if err != nil {
		return err
	}
	rawID, ok := jsParseIntPrefix(jsToString(b["instituteId"]))
	if !ok || rawID == 0 {
		return apierror.HTTP(http.StatusBadRequest, "instituteId obbligatorio")
	}
	csv, _ := stringOf(b["csv"])
	if jsTrim(csv) == "" {
		return apierror.HTTP(http.StatusBadRequest, "CSV vuoto")
	}
	errNotFound := apierror.HTTP(http.StatusNotFound, msgInstituteNotFound)
	id, ok := int32ID(rawID)
	if !ok {
		return errNotFound
	}
	q, err := queries(r)
	if err != nil {
		return err
	}
	if _, err := q.ExtraGetInstitute(r.Context(), id); errors.Is(err, pgx.ErrNoRows) {
		return errNotFound
	} else if err != nil {
		return err
	}
	matrix := parseImportCSV(csv)
	if len(matrix) < 2 {
		return apierror.HTTP(http.StatusBadRequest, "CSV deve contenere almeno una riga oltre all'intestazione")
	}
	rows := rowsToObjects(matrix)
	s := importSummary{Parsed: len(rows), Errors: []rowError{}, instituteID: id}

	// Edifici raggruppati per nome senza distinzione di maiuscole, con la
	// grafia della prima riga.
	index := map[string]int{}
	for _, row := range rows {
		name := row.get("building")
		if name == "" {
			s.Errors = append(s.Errors, rowError{row.line, `colonna "edificio" mancante`})
			s.Skipped++
			continue
		}
		key := strings.ToLower(name)
		i, ok := index[key]
		if !ok {
			i = len(s.importedBuildings)
			index[key] = i
			s.importedBuildings = append(s.importedBuildings, importGroup{name: name})
		}
		s.importedBuildings[i].rows = append(s.importedBuildings[i].rows, row)
	}

	if err := inTx(r.Context(), func(q *tenantdb.Queries) error {
		return s.run(r.Context(), q)
	}); err != nil {
		if errors.Is(err, errIntRange) {
			return errors.New("structureapi: import: valore fuori dall'intervallo di integer")
		}
		return err
	}
	return writeJSON(w, map[string]any{"result": s})
}

// run scrive edifici, aule e attrezzature nella transazione.
func (s *importSummary) run(ctx context.Context, q *tenantdb.Queries) error {
	for _, g := range s.importedBuildings {
		first := g.rows[0]
		building, err := q.ExtraFindBuildingByName(ctx, tenantdb.ExtraFindBuildingByNameParams{InstituteID: s.instituteID, Name: g.name})
		created := false
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			d := buildingDefaults()
			building, err = q.InsertBuilding(ctx, tenantdb.InsertBuildingParams{
				InstituteID: s.instituteID, Name: g.name, Code: nilIfEmpty(first.get("buildingCode")),
				Address: nilIfEmpty(first.get("buildingAddress")), Floors: []byte("[]"),
				DisplayEnabled: d.DisplayEnabled, DisplayIntervalSec: d.DisplayIntervalSec,
				DisplayConcertsDays: d.DisplayConcertsDays, DisplayConcertsEnabled: d.DisplayConcertsEnabled,
				DisplayConcertsCount: d.DisplayConcertsCount, DisplayConcertsIntervalSec: d.DisplayConcertsIntervalSec,
				DisplayBookingsEnabled: d.DisplayBookingsEnabled, DisplayAnnouncementsEnabled: d.DisplayAnnouncementsEnabled,
				DisplayAnnouncementsCount: d.DisplayAnnouncementsCount, DisplayAnnouncementsIntervalSec: d.DisplayAnnouncementsIntervalSec,
				DisplayAnnouncementsPinnedOnly: d.DisplayAnnouncementsPinnedOnly, DisplayViewMode: d.DisplayViewMode,
				CheckInDefault: d.CheckInDefault, Now: now(),
			})
			if err != nil {
				return err
			}
			created = true
			s.BuildingsCreated++
		case err != nil:
			return err
		}

		row := building
		changed := false
		if deref(building.Code) == "" && first.get("buildingCode") != "" {
			row.Code, changed = nilIfEmpty(first.get("buildingCode")), true
		}
		if deref(building.Address) == "" && first.get("buildingAddress") != "" {
			row.Address, changed = nilIfEmpty(first.get("buildingAddress")), true
		}
		var csvFloors []string
		for _, r := range g.rows {
			if f := r.get("floor"); f != "" {
				csvFloors = append(csvFloors, f)
			}
		}
		merged, count, err := mergeFloors(building.Floors, csvFloors)
		if err != nil {
			return err
		}
		if count != 0 {
			row.Floors, changed = merged, true
		}
		if changed {
			if building, err = saveBuilding(ctx, q, building, row); err != nil {
				return err
			}
			if !created {
				s.BuildingsUpdated++
			}
		}
		if err := s.importRooms(ctx, q, building, g.rows); err != nil {
			return err
		}
	}
	return nil
}

// mergeFloors è Array.from(new Set([...(floors || []), ...csvFloors])): i
// piani esistenti (valori JSON qualsiasi) seguiti da quelli del CSV, senza
// doppioni fra i valori primitivi. count ≠ 0 se la lunghezza cambia (anche
// solo perché i piani esistenti avevano doppioni); merged è il JSON come lo
// scrive JSON.stringify.
func mergeFloors(raw []byte, csvFloors []string) (merged []byte, count int, err error) {
	v, err := audit.ParseJSON(raw)
	if err != nil {
		return nil, 0, err
	}
	var existing []audit.Value
	origLen := 0 // (floors || []).length
	switch v.Kind {
	case audit.Null:
	case audit.Bool:
		if v.Bool {
			return nil, 0, errors.New("structureapi: floors non iterabile")
		}
	case audit.Array:
		existing = v.Arr
		origLen = len(v.Arr)
	case audit.String:
		for _, c := range v.Str { // lo spread di una stringa: i code point
			existing = append(existing, audit.StringValue(string(c)))
		}
		origLen = audit.UTF16Len(v.Str) // length di una stringa: unità UTF-16
	default:
		return nil, 0, errors.New("structureapi: floors non iterabile")
	}
	seen := map[string]bool{}
	var out []audit.Value
	add := func(x audit.Value) {
		var key string
		switch x.Kind {
		case audit.String:
			key = "s" + x.Str
		case audit.Number:
			n := x.Num
			if n == 0 {
				n = 0 // -0 e 0 sono lo stesso valore per Set
			}
			key = "n" + strconv.FormatFloat(n, 'g', -1, 64)
		case audit.Bool:
			key = "b" + strconv.FormatBool(x.Bool)
		case audit.Null:
			key = "null"
		default:
			out = append(out, x) // oggetti e array: mai uguali fra loro
			return
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, x)
		}
	}
	for _, x := range existing {
		add(x)
	}
	for _, f := range csvFloors {
		add(audit.StringValue(f))
	}
	if len(out) == origLen {
		return nil, 0, nil
	}
	return []byte(audit.Stringify(audit.ArrayValue(out...))), len(out) - origLen, nil
}

// importRooms crea o completa le aule di un edificio e le loro attrezzature.
func (s *importSummary) importRooms(ctx context.Context, q *tenantdb.Queries, building tenantdb.Building, rows []importRow) error {
	type roomGroup struct {
		name      string
		first     importRow
		equipment []importRow
	}
	var groups []*roomGroup
	index := map[string]*roomGroup{}
	for _, r := range rows {
		name := r.get("room")
		if name == "" {
			continue // riga che definisce solo l'edificio
		}
		if r.get("floor") == "" {
			s.Errors = append(s.Errors, rowError{r.line, `aula "` + name + `" senza piano: salto la riga`})
			s.Skipped++
			continue
		}
		key := strings.ToLower(name)
		g, ok := index[key]
		if !ok {
			g = &roomGroup{name: name, first: r}
			index[key] = g
			groups = append(groups, g)
		}
		if r.get("equipment") != "" {
			g.equipment = append(g.equipment, r)
		}
	}

	for _, g := range groups {
		r := g.first
		room, err := q.ExtraFindRoomByName(ctx, tenantdb.ExtraFindRoomByNameParams{BuildingID: building.ID, Name: g.name})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			d := roomDefaults()
			capacity, err := clampInt(r.get("capacity"), ptr(int32(1)))
			if err != nil {
				return err
			}
			typ := tenantdb.EnumRoomsType(pickEnum(r.get("roomType"), importRoomTypes, "studio"))
			room, err = q.InsertRoom(ctx, tenantdb.InsertRoomParams{
				BuildingID: building.ID, Name: g.name, Code: nilIfEmpty(r.get("roomCode")), Floor: r.get("floor"),
				Capacity: capacity, Type: &typ, AllowedRoles: d.AllowedRoles, AllowedCourseIds: d.AllowedCourseIds,
				IsBookable: ptr(importParseBool(r.get("bookable"))), RequiresApproval: d.RequiresApproval, Now: now(),
			})
			if err != nil {
				return err
			}
			s.RoomsCreated++
		case err != nil:
			return err
		default:
			row := room
			changed := false
			if deref(room.Code) == "" && r.get("roomCode") != "" {
				row.Code, changed = nilIfEmpty(r.get("roomCode")), true
			}
			if f := r.get("floor"); f != "" && room.Floor != f {
				row.Floor, changed = f, true
			}
			if changed {
				room, err = q.UpdateRoom(ctx, tenantdb.UpdateRoomParams{
					ID: row.ID, BuildingID: row.BuildingId, Name: row.Name, Code: row.Code, Floor: row.Floor,
					Capacity: row.Capacity, Type: row.Type, AllowedRoles: row.AllowedRoles,
					AllowedCourseIds: row.AllowedCourseIds, IsBookable: row.IsBookable,
					RequireCheckIn: row.RequireCheckIn, RequiresApproval: row.RequiresApproval,
					Notes: row.Notes, Now: now(),
				})
				if err != nil {
					return err
				}
				s.RoomsUpdated++
			}
		}
		if err := s.importEquipment(ctx, q, room, g.equipment); err != nil {
			return err
		}
	}
	return nil
}

// importEquipment crea o completa le attrezzature di un'aula.
func (s *importSummary) importEquipment(ctx context.Context, q *tenantdb.Queries, room tenantdb.Room, rows []importRow) error {
	for _, er := range rows {
		name := er.get("equipment")
		equip, err := q.ExtraFindEquipmentByName(ctx, tenantdb.ExtraFindEquipmentByNameParams{RoomID: room.ID, Name: name})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			qty, err := clampInt(er.get("equipmentQuantity"), ptr(int32(1)))
			if err != nil {
				return err
			}
			typ := tenantdb.EnumEquipmentType(pickEnum(er.get("equipmentType"), importEquipmentTypes, "altro"))
			if _, err := q.InsertEquipment(ctx, tenantdb.InsertEquipmentParams{
				RoomID: room.ID, Name: name, Type: &typ, Brand: nilIfEmpty(er.get("equipmentBrand")),
				Model: nilIfEmpty(er.get("equipmentModel")), Quantity: qty, IsWorking: ptr(true), Now: now(),
			}); err != nil {
				return err
			}
			s.EquipmentCreated++
		case err != nil:
			return err
		default:
			row := equip
			changed := false
			if deref(equip.Brand) == "" && er.get("equipmentBrand") != "" {
				row.Brand, changed = nilIfEmpty(er.get("equipmentBrand")), true
			}
			if deref(equip.Model) == "" && er.get("equipmentModel") != "" {
				row.Model, changed = nilIfEmpty(er.get("equipmentModel")), true
			}
			qty, err := clampInt(er.get("equipmentQuantity"), equip.Quantity)
			if err != nil {
				return err
			}
			if !sameInt(qty, equip.Quantity) {
				row.Quantity, changed = qty, true
			}
			if !changed {
				continue
			}
			if _, err := q.UpdateEquipment(ctx, tenantdb.UpdateEquipmentParams{
				ID: row.ID, RoomID: row.RoomId, Name: row.Name, Type: row.Type, Brand: row.Brand, Model: row.Model,
				Quantity: row.Quantity, SerialNumber: row.SerialNumber, Notes: row.Notes,
				IsWorking: row.IsWorking, Now: now(),
			}); err != nil {
				return err
			}
			s.EquipmentUpdated++
		}
	}
	return nil
}

func sameInt(a, b *int32) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
