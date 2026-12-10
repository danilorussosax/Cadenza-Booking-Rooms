package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Export Excel di continuità operativa: services/excelExporter.js della
// 1.x. Il file .xlsx (prenotazioni dei prossimi giorni, griglia del giorno
// per edificio, info) si scrive su disco, dove il sistema lo sincronizza
// verso un cloud; la portineria lo apre se il server non risponde.
//
// Differenze volute rispetto alla 1.x:
//
//   - un file per istituto: <Dir>/<id istituto>/cadenza-prenotazioni.xlsx;
//   - lo stato dell'ultimo export (data, errore, righe, durata, dimensione)
//     sta accanto al file (cadenza-prenotazioni.xlsx.status.json) invece che
//     nella memoria del processo: lo vedono sia il processor, che fa l'export
//     periodico, sia il core, che serve le rotte;
//   - le date del foglio "Prenotazioni" e del foglio "Info sync" sono nel
//     fuso dell'istituto (la 1.x usa quello del processo);
//   - due prenotazioni nella stessa mezz'ora della griglia non fanno fallire
//     l'export (ExcelJS rifiuta di unire celle già unite): la seconda scrive
//     solo la sua prima cella.

// ExportFileName è il nome del file di ogni istituto.
const ExportFileName = "cadenza-prenotazioni.xlsx"

// Exporter genera e scrive gli export.
type Exporter struct {
	Config config.ExcelExport
	// Now è l'orologio (nil → time.Now).
	Now    func() time.Time
	Logger *slog.Logger

	mu      sync.Mutex
	running map[string]bool
}

func (e *Exporter) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Exporter) log() *slog.Logger {
	if e.Logger != nil {
		return e.Logger
	}
	return slog.Default()
}

// Path è il percorso del file dell'istituto.
func (e *Exporter) Path(tenant string) string {
	if tenant == "" {
		tenant = "default"
	}
	return filepath.Join(e.Config.Dir, filepath.Base(tenant), ExportFileName)
}

// ExportResult è la risposta di export-now: { ok, rowCount, lookaheadDays,
// durationMs, sizeBytes, path } oppure { ok: false, reason }.
type ExportResult struct {
	OK            bool   `json:"ok"`
	RowCount      int    `json:"rowCount,omitempty"`
	LookaheadDays int    `json:"lookaheadDays,omitempty"`
	DurationMs    int64  `json:"durationMs"`
	SizeBytes     int64  `json:"sizeBytes,omitempty"`
	Path          string `json:"path,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// MsgExportDisabled è il motivo di un export con il modulo spento.
const MsgExportDisabled = "Export Excel disabilitato (EXCEL_EXPORT_ENABLED=false)"

// exportState è lo stato persistito accanto al file.
type exportState struct {
	LastExportAt         *time.Time `json:"lastExportAt"`
	LastExportError      *string    `json:"lastExportError"`
	LastExportRowCount   int        `json:"lastExportRowCount"`
	LastExportDurationMs int64      `json:"lastExportDurationMs"`
	LastExportSizeBytes  int64      `json:"lastExportSizeBytes"`
}

func (e *Exporter) statePath(tenant string) string { return e.Path(tenant) + ".status.json" }

func (e *Exporter) readState(tenant string) exportState {
	var s exportState
	if data, err := os.ReadFile(e.statePath(tenant)); err == nil {
		_ = json.Unmarshal(data, &s)
	}
	return s
}

func (e *Exporter) writeState(tenant string, s exportState) {
	data, err := json.Marshal(s)
	if err != nil {
		return
	}
	p := e.statePath(tenant)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return
	}
	tmp := p + ".tmp"
	if os.WriteFile(tmp, data, 0o640) == nil {
		_ = os.Rename(tmp, p)
	}
}

// ExportStatus è GET /status.
type ExportStatus struct {
	Enabled              bool        `json:"enabled"`
	Path                 string      `json:"path"`
	LookaheadDays        int         `json:"lookaheadDays"`
	LastExportAt         *jsonx.Time `json:"lastExportAt"`
	LastExportError      *string     `json:"lastExportError"`
	LastExportRowCount   int         `json:"lastExportRowCount"`
	LastExportDurationMs int64       `json:"lastExportDurationMs"`
	LastExportSizeBytes  int64       `json:"lastExportSizeBytes"`
	FileExists           bool        `json:"fileExists"`
	FileMtime            *jsonx.Time `json:"fileMtime"`
}

// Status è lo stato dell'export dell'istituto.
func (e *Exporter) Status(tenant string) ExportStatus {
	s := e.readState(tenant)
	out := ExportStatus{
		Enabled: e.Config.Enabled, Path: e.Path(tenant), LookaheadDays: e.Config.LookaheadDays,
		LastExportAt: jsonx.TimePtr(s.LastExportAt), LastExportError: s.LastExportError,
		LastExportRowCount: s.LastExportRowCount, LastExportDurationMs: s.LastExportDurationMs,
		LastExportSizeBytes: s.LastExportSizeBytes,
	}
	if st, err := os.Stat(out.Path); err == nil {
		out.FileExists = true
		m := st.ModTime()
		out.FileMtime = jsonx.TimePtr(&m)
	}
	return out
}

// ExportNow genera il file dell'istituto e lo scrive in modo atomico. Non
// restituisce errori: un fallimento è { ok: false, reason } e resta nello
// stato. Due export dello stesso istituto non si sovrappongono.
func (e *Exporter) ExportNow(ctx context.Context, db tenantdb.DBTX, tenant string, loc *time.Location) ExportResult {
	if !e.Config.Enabled {
		s := e.readState(tenant)
		msg := MsgExportDisabled
		s.LastExportError = &msg
		e.writeState(tenant, s)
		return ExportResult{Reason: msg}
	}
	e.mu.Lock()
	if e.running == nil {
		e.running = map[string]bool{}
	}
	if e.running[tenant] {
		e.mu.Unlock()
		return ExportResult{Reason: "Export già in corso"}
	}
	e.running[tenant] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.running, tenant)
		e.mu.Unlock()
	}()

	t0 := e.now()
	fail := func(err error) ExportResult {
		s := e.readState(tenant)
		msg := err.Error()
		s.LastExportError = &msg
		e.writeState(tenant, s)
		e.log().ErrorContext(ctx, "export Excel fallito", "tenant", tenant, "err", err)
		return ExportResult{Reason: msg}
	}
	path := e.Path(tenant)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fail(err)
	}
	data, rows, err := BuildBookingsExport(ctx, db, loc, e.now(), e.Config.LookaheadDays)
	if err != nil {
		return fail(err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return fail(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fail(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		return fail(err)
	}
	elapsed := e.now().Sub(t0).Milliseconds()
	at := e.now().UTC().Truncate(time.Millisecond)
	e.writeState(tenant, exportState{LastExportAt: &at, LastExportRowCount: rows, LastExportDurationMs: elapsed,
		LastExportSizeBytes: st.Size()})
	e.log().InfoContext(ctx, "export Excel OK", "tenant", tenant, "rowCount", rows, "elapsed", elapsed, "sizeBytes", st.Size())
	return ExportResult{OK: true, RowCount: rows, LookaheadDays: e.Config.LookaheadDays, DurationMs: elapsed,
		SizeBytes: st.Size(), Path: path}
}

// ---------------------------------------------------------------------------
// Cartella di lavoro
// ---------------------------------------------------------------------------

// Fasce della griglia: 08:00 → 21:00 ogni 30 minuti.
const (
	gridHourStart = 8
	gridHourEnd   = 21
)

func daySlots() []string {
	var out []string
	for h := gridHourStart; h < gridHourEnd; h++ {
		out = append(out, fmt.Sprintf("%02d:00", h), fmt.Sprintf("%02d:30", h))
	}
	return out
}

// Colori per tipo (BOOKING_TYPE_STYLES.soft del frontend).
type palette struct{ bg, border, text string }

var typePalette = map[string]palette{
	"studio_individuale": {"#D1FAE5", "#A7F3D0", "#064E3B"},
	"lezione":            {"#E0F2FE", "#BAE6FD", "#0C4A6E"},
	"prova":              {"#FEF3C7", "#FDE68A", "#78350F"},
	"concerto":           {"#FFE4E6", "#FECDD3", "#881337"},
	"altro":              {"#EDE9FE", "#DDD6FE", "#4C1D95"},
}

const (
	headerBg      = "#F1F5F9"
	headerText    = "#0F172A"
	floorBand     = "#F8FAFC"
	roomLabelText = "#334155"
	cellBorder    = "#E2E8F0"
)

func softBorder(c string) []excelize.Border {
	return []excelize.Border{{Type: "top", Color: c, Style: 1}, {Type: "bottom", Color: c, Style: 1},
		{Type: "left", Color: c, Style: 1}, {Type: "right", Color: c, Style: 1}}
}

// BuildBookingsExport genera il file: fogli "Prenotazioni", "Griglia · <sede>"
// (uno per edificio con aule prenotabili) e "Info sync". rows è il numero
// di prenotazioni del primo foglio.
func BuildBookingsExport(ctx context.Context, db tenantdb.DBTX, loc *time.Location, now time.Time, lookaheadDays int) ([]byte, int, error) {
	q := tenantdb.New(db)
	local := now.In(loc)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	dayEnd := dayStart.AddDate(0, 0, 1).Add(-time.Millisecond)
	toAll := dayStart.AddDate(0, 0, lookaheadDays+1).Add(-time.Millisecond)

	bookings, err := q.ExpBookingsWindow(ctx, tenantdb.ExpBookingsWindowParams{FromTime: dayStart, ToTime: toAll})
	if err != nil {
		return nil, 0, err
	}
	buildings, err := q.ExpBuildings(ctx)
	if err != nil {
		return nil, 0, err
	}
	rooms, err := q.ExpBookableRooms(ctx)
	if err != nil {
		return nil, 0, err
	}
	dayBookings, err := q.ExpDayBookings(ctx, tenantdb.ExpDayBookingsParams{DayStart: dayStart, DayEnd: dayEnd})
	if err != nil {
		return nil, 0, err
	}

	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetDocProps(docProps()); err != nil {
		return nil, 0, err
	}
	w := &sheetWriter{f: f}
	if err := writeBookingsSheet(w, bookings, loc); err != nil {
		return nil, 0, err
	}
	if err := writeGrids(w, buildings, rooms, dayBookings, dayStart, loc); err != nil {
		return nil, 0, err
	}
	writeInfoSheet(w, now.In(loc), len(bookings), lookaheadDays)
	if w.err != nil {
		return nil, 0, w.err
	}
	f.SetActiveSheet(0)
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		return nil, 0, err
	}
	return buf.Bytes(), len(bookings), nil
}

func writeBookingsSheet(w *sheetWriter, bookings []tenantdb.ExpBookingsWindowRow, loc *time.Location) error {
	if err := w.f.SetSheetName("Sheet1", "Prenotazioni"); err != nil {
		return err
	}
	w.sheet = "Prenotazioni"
	bold, err := w.f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return err
	}
	headers := []string{"ID", "Aula", "Edificio", "Utente", "Ruolo", "Inizio", "Fine", "Tipo", "Stato"}
	for i, wd := range []float64{8, 22, 18, 28, 10, 18, 18, 14, 12} {
		w.width(i+1, i+1, wd)
	}
	w.rowStyle(1, bold)
	w.headerRow(headers, bold)
	if w.err == nil {
		w.err = w.f.SetPanes(w.sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	}
	for i, b := range bookings {
		row := i + 2
		user, role := "", ""
		if b.UserID != nil {
			user = deref(b.UserLastName) + " " + deref(b.UserFirstName)
			if b.UserRole != nil {
				role = string(*b.UserRole)
			}
		}
		typ, status := "", ""
		if b.Type != nil {
			typ = string(*b.Type)
		}
		if b.Status != nil {
			status = string(*b.Status)
		}
		values := []any{b.ID, deref(b.RoomName), deref(b.BuildingName), user, role,
			b.StartTime.In(loc).Format("02/01/2006 15:04"), b.EndTime.In(loc).Format("02/01/2006 15:04"), typ, status}
		for c, v := range values {
			w.value(c+1, row, v)
		}
	}
	return w.err
}

var (
	sheetBadCharsRE = regexp.MustCompile(`[\\/?*\[\]:]`)
	spacesRE        = regexp.MustCompile(`\s+`)
)

// safeSheetName è safeSheetName: niente \ / ? * [ ] :, al più 28 caratteri,
// " (N)" in caso di omonimia (senza maiuscole).
func safeSheetName(name string, used map[string]bool) string {
	s := sheetBadCharsRE.ReplaceAllString(name, " ")
	s = configkit.SliceUTF16(configkit.JSTrim(spacesRE.ReplaceAllString(s, " ")), 28)
	if s == "" {
		s = "Sede"
	}
	candidate := s
	for i := 2; used[strings.ToLower(candidate)]; i++ {
		candidate = fmt.Sprintf("%s (%d)", s, i)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// roomCollator è Intl.Collator(undefined, { numeric: true, sensitivity: 'base' }).
func newRoomCollator() *collate.Collator {
	return collate.New(language.Und, collate.Numeric, collate.Loose)
}

func writeGrids(w *sheetWriter, buildings []tenantdb.ExpBuildingsRow, rooms []tenantdb.ExpBookableRoomsRow,
	dayBookings []tenantdb.ExpDayBookingsRow, today time.Time, loc *time.Location) error {
	slots := daySlots()
	const firstSlotCol = 3
	used := map[string]bool{}
	coll := newRoomCollator()
	byRoom := map[int32][]tenantdb.ExpDayBookingsRow{}
	for _, b := range dayBookings {
		s := b.StartTime.In(loc)
		if s.Year() == today.Year() && s.Month() == today.Month() && s.Day() == today.Day() {
			byRoom[b.RoomId] = append(byRoom[b.RoomId], b)
		}
	}

	header, err := w.f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: headerText}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{headerBg}},
		Border: softBorder(cellBorder), Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return err
	}
	// headerRow.font / headerRow.alignment di ExcelJS: stile della riga.
	headerRowStyle, err := w.f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: headerText}, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return err
	}
	baseStyles := map[[2]bool]int{} // [zebra, etichetta]
	labelStyles := map[[2]bool]int{}
	styleFor := func(zebra bool, col int) (int, error) {
		fill := excelize.Fill{}
		if zebra {
			fill = excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{floorBand}}
		}
		if col <= 2 {
			key := [2]bool{zebra, col == 2}
			if id, ok := labelStyles[key]; ok {
				return id, nil
			}
			id, err := w.f.NewStyle(&excelize.Style{Border: softBorder(cellBorder), Fill: fill,
				Font:      &excelize.Font{Bold: col == 2, Color: roomLabelText},
				Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center", Indent: 1}})
			labelStyles[key] = id
			return id, err
		}
		key := [2]bool{zebra, false}
		if id, ok := baseStyles[key]; ok {
			return id, nil
		}
		id, err := w.f.NewStyle(&excelize.Style{Border: softBorder(cellBorder), Fill: fill,
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}})
		baseStyles[key] = id
		return id, err
	}
	bookingStyles := map[string]int{}

	for _, bld := range buildings {
		var floors []any
		_ = json.Unmarshal(bld.Floors, &floors)
		var bRooms []tenantdb.ExpBookableRoomsRow
		for _, r := range rooms {
			if r.BuildingId == bld.ID {
				bRooms = append(bRooms, r)
			}
		}
		if len(bRooms) == 0 {
			continue
		}
		floorIndex := func(f string) int {
			for i, v := range floors {
				if s, ok := v.(string); ok && s == f {
					return i
				}
			}
			return int(^uint(0) >> 1)
		}
		unknown := int(^uint(0) >> 1)
		slices.SortStableFunc(bRooms, func(a, b tenantdb.ExpBookableRoomsRow) int {
			ai, bi := floorIndex(a.Floor), floorIndex(b.Floor)
			if ai != bi {
				if ai < bi {
					return -1
				}
				return 1
			}
			if ai == unknown {
				if c := coll.CompareString(a.Floor, b.Floor); c != 0 {
					return c
				}
			}
			return coll.CompareString(a.Name, b.Name)
		})

		w.newSheet(safeSheetName("Griglia · "+bld.Name, used))
		w.width(1, 1, 14)
		w.width(2, 2, 22)
		w.width(3, 2+len(slots), 6)
		w.rowStyle(1, headerRowStyle)
		w.headerRow(append([]string{"Piano", "Aula"}, slots...), header)
		if w.err == nil {
			w.err = w.f.SetRowHeight(w.sheet, 1, 22)
		}
		if w.err == nil {
			w.err = w.f.SetPanes(w.sheet, &excelize.Panes{Freeze: true, XSplit: 2, YSplit: 1, TopLeftCell: "C2", ActivePane: "bottomRight"})
		}

		prevFloor, zebra := "\x00", false
		rowOf := map[int32]int{}
		for i, room := range bRooms {
			row := i + 2
			if room.Floor != prevFloor {
				zebra = !zebra
				prevFloor = room.Floor
			}
			floor := room.Floor
			if floor == "" {
				floor = "—"
			}
			w.value(1, row, floor)
			w.value(2, row, room.Name)
			for c := 1; c <= 2+len(slots); c++ {
				if c > 2 {
					w.value(c, row, "")
				}
				id, err := styleFor(zebra, c)
				if err != nil {
					return err
				}
				w.style(c, row, id)
			}
			if w.err == nil {
				w.err = w.f.SetRowHeight(w.sheet, row, 22)
			}
			rowOf[room.ID] = row
		}

		for _, room := range bRooms {
			row := rowOf[room.ID]
			var painted [][2]int
			for _, b := range byRoom[room.ID] {
				start, end := b.StartTime.In(loc), b.EndTime.In(loc)
				startSlot := (start.Hour()-gridHourStart)*2 + boolInt(start.Minute() >= 30)
				endSlot := (end.Hour()-gridHourStart)*2 + boolInt(end.Minute() > 0)
				startSlot = max(0, startSlot)
				endSlot = min(len(slots), endSlot)
				if endSlot <= startSlot {
					continue
				}
				typ := ""
				if b.Type != nil {
					typ = string(*b.Type)
				}
				pal, ok := typePalette[typ]
				if !ok {
					pal = typePalette["altro"]
				}
				startCol, endCol := firstSlotCol+startSlot, firstSlotCol+endSlot-1
				overlap := false
				for _, p := range painted {
					if startCol <= p[1] && endCol >= p[0] {
						overlap = true
						break
					}
				}
				if endCol > startCol && !overlap {
					w.merge(startCol, row, endCol, row)
					painted = append(painted, [2]int{startCol, endCol})
				}
				w.value(startCol, row, gridLabel(typ, b))
				id, ok := bookingStyles[typ]
				if !ok {
					id, err = w.f.NewStyle(&excelize.Style{
						Font: &excelize.Font{Bold: true, Size: 10, Color: pal.text},
						Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{pal.bg}}, Border: softBorder(pal.border),
						Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true, ShrinkToFit: true},
					})
					if err != nil {
						return err
					}
					bookingStyles[typ] = id
				}
				if endCol > startCol && !overlap {
					w.styleRange(startCol, row, endCol, row, id)
				} else {
					w.style(startCol, row, id)
				}
			}
		}
		if w.err == nil {
			w.err = w.f.AutoFilter(w.sheet, "A1:B1", nil)
		}
	}
	return w.err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// gridLabel è cellLabel: titolo del concerto, "Prof. <cognome>" per i
// docenti, il cognome per gli altri, altrimenti il tipo.
func gridLabel(typ string, b tenantdb.ExpDayBookingsRow) string {
	if typ == "concerto" {
		if b.ConcertTitle != nil && *b.ConcertTitle != "" {
			return "🎵 " + *b.ConcertTitle
		}
		return "🎵 Concerto"
	}
	if b.UserID != nil {
		if b.UserRole != nil && *b.UserRole == tenantdb.EnumUsersRoleDocente {
			return "Prof. " + deref(b.UserLastName)
		}
		return deref(b.UserLastName)
	}
	if typ == "" {
		return "Prenotato"
	}
	return typ
}

func writeInfoSheet(w *sheetWriter, now time.Time, rowCount, lookaheadDays int) {
	w.newSheet("Info sync")
	w.width(1, 1, 32)
	w.width(2, 2, 60)
	bold, err := w.f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil && w.err == nil {
		w.err = err
	}
	w.rowStyle(1, bold)
	w.headerRow([]string{"Campo", "Valore"}, bold)
	rows := [][2]string{
		{"Cadenza · Export prenotazioni", ""},
		{"", ""},
		{"Ultimo export OK", now.Format("02/01/2006 15:04:05")},
		{"Prossimo export", "—"},
		{"Durata ultimo export", "0 ms"},
		{"Record sincronizzati", fmt.Sprint(rowCount)},
		{"Finestra prenotazioni", fmt.Sprintf("+%d giorni", lookaheadDays)},
		{"Versione export", "1.0.0"},
		{"", ""},
		{"NOTA OPERATIVA", ""},
		{"Direzione", "Cadenza → file (mai il contrario)"},
		{"Modifiche al file", "NON tornano in Cadenza"},
		{"Procedura crash", `usa un file separato "Prenotazioni manuali (offline)" e trascrivi al ripristino`},
	}
	for i, r := range rows {
		w.value(1, i+2, r[0])
		w.value(2, i+2, r[1])
	}
}
