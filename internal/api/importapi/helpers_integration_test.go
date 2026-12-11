package importapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/importapi"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/authstore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/validate"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/mail"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/monteore/bookingadapter"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/reqctx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// jwtSecret è condiviso con la 1.x del confronto.
const jwtSecret = "confronto-importapi-segreto-lungo-almeno-32-caratteri"

const userAgent = "confronto-importapi/1"

var rome = func() *time.Location {
	l, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		panic(err)
	}
	return l
}()

// Anni del seed: date fisse, l'import non dipende dall'ora.
const (
	yearA    = "2030/2031" // pubblicato: lezioni 4 nov – 20 dic 2030, con sospensioni
	yearArch = "2031/2032" // archiviato
	yearNone = "2032/2033" // senza impostazioni
)

// seedSQL sono i dati di partenza, uguali per la 1.x e per il Go.
//
//	1 admin (2FA)        5 docente Ezio (proposta approvata)
//	2 studente           6 docente Tito (titolare: contratto "exact")
//	3 docente Doc        7 docente cancellato (subentro)
//	4 docente Dora       8 admin in attesa
//	(proposta generata)  10–14 utenti di Isidata, 15 utente con matricola M999
func seedSQL(hash string) string {
	ts := "'2026-01-15 10:00:00+00'"
	var b strings.Builder
	w := func(format string, args ...any) { fmt.Fprintf(&b, format+";\n", args...) }
	w(`INSERT INTO institutes (id, name, city, timezone, "moduleMonteOreEnabled", "createdAt", "updatedAt")
	   VALUES (1, 'Conservatorio E2E', 'Roma', 'Europe/Rome', true, %s, %s)`, ts, ts)
	w(`INSERT INTO courses (id, code, name, levels, "isActive", "createdAt", "updatedAt", "deletedAt") VALUES
	   (1, 'PIA', 'Pianoforte', '[]', true, %s, %s, NULL),
	   (2, 'VIO', 'Violino', '[]', false, %s, %s, NULL),
	   (3, 'OLD', 'Vecchio corso', '[]', true, %s, %s, %s),
	   (4, 'CHI', 'Chitarra', '[]', true, %s, %s, NULL)`, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	w(`SELECT setval('courses_id_seq', 20)`)
	type user struct {
		id                          int
		email, first, last          string
		role, status, extra, extra2 string
	}
	users := []user{
		{1, "admin@test.local", "Admin", "E2E", "admin", "approved", "", ""},
		{2, "studente@test.local", "Stud", "Ente", "studente", "approved", `"courseId", matricola`, "1, 'STU001'"},
		{3, "doc@test.local", "Doc", "Approved", "docente", "approved", "", ""},
		{4, "dora@test.local", "Dora", "Due", "docente", "approved", "", ""},
		{5, "ezio@test.local", "Ezio", "Tre", "docente", "approved", "", ""},
		{6, "tito@test.local", "Tito", "Titolare", "docente", "approved", `"contractType"`, "'titolare'"},
		{7, "old@test.local", "Olga", "Uscente", "docente", "approved", `"deletedAt"`, ts},
		{8, "adminattesa@test.local", "Ada", "Attesa", "admin", "pending", "", ""},
		{10, "anna.rossi@isi.it", "Anna", "Rossi", "studente", "approved", `matricola, "externalSource", "externalId"`, "'0001001', 'isidata', '0001001'"},
		{11, "bruno.verdi@isi.it", "Bruno", "Verdi", "studente", "approved", `matricola, "externalSource", "externalId"`, "'1002', 'isidata', '1002'"},
		{12, "carla.neri@isi.it", "Carla", "Neri", "docente", "approved", `matricola, "externalSource", "externalId", "contractType"`, "'1003', 'isidata', '1003', 'supplente'"},
		{13, "dario.blu@isi.it", "Dario", "Blu", "studente", "approved", `matricola, "externalSource", "externalId"`, "'1004', 'isidata', '1004'"},
		{14, "admin.isi@isi.it", "Ivo", "Admin", "admin", "approved", `matricola, "externalSource", "externalId"`, "'1005', 'isidata', '1005'"},
		{15, "mario.m999@test.local", "Mario", "Senzalegame", "studente", "approved", `matricola`, "'M999'"},
	}
	for _, u := range users {
		cols, vals := "", ""
		if u.extra != "" {
			cols, vals = ", "+u.extra, ", "+u.extra2
		}
		twofa := u.role == "admin"
		w(`INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive",
		   "twoFaEnabled", "createdAt", "updatedAt"%s)
		   VALUES (%d, '%s', '%s', '%s', '%s', '%s', '%s', true, %t, %s, %s%s)`,
			cols, u.id, u.email, hash, u.first, u.last, u.role, u.status, twofa, ts, ts, vals)
	}
	w(`SELECT setval('users_id_seq', 100)`)
	w(`INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt") VALUES
	   (1, 1, 'Sede Centrale', '["Piano Terra","Primo Piano"]', %s, %s),
	   (2, 1, 'Annesso', '["Piano Terra"]', %s, %s),
	   (3, 1, 'Vuoto', '["Piano Terra"]', %s, %s)`, ts, ts, ts, ts, ts, ts)
	room := func(id, building int, name, floor string, bookable bool) {
		w(`INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "allowedRoles", "allowedCourseIds", "isBookable",
		   "requiresApproval", "createdAt", "updatedAt")
		   VALUES (%d, %d, '%s', '%s', 10, 'classe', '["admin","docente","studente"]', '[]', %t, false, %s, %s)`,
			id, building, name, floor, bookable, ts, ts)
	}
	room(1, 1, "Aula 10", "Primo Piano", true)
	room(2, 1, "Aula 9", "Piano Terra", true)
	room(3, 1, "Aula 2", "Piano Terra", true)
	room(4, 1, "Sala Concerti", "Seminterrato", true)
	room(5, 1, "Magazzino", "Piano Terra", false)
	room(6, 2, "Aula A", "Piano Terra", true)
	w(`SELECT setval('rooms_id_seq', 20)`)
	w(`INSERT INTO monte_ore_settings (id, "instituteId", "academicYear", status, "academicYearStart", "academicYearEnd",
	   "lessonsStartDate", "lessonsEndDate", "submissionWindowStart", "submissionWindowEnd", "minRequiredHours",
	   "maxAmendmentsPerYear", "isActiveForTeachers", "createdAt", "updatedAt") VALUES
	   (1, 1, '%s', 'published', '2030-11-01', '2031-10-31', '2030-11-04', '2030-12-20', '2030-09-01', '2030-10-31', 10, 3, false, %s, %s),
	   (2, 1, '%s', 'archived', '2031-11-01', '2032-10-31', '2031-11-03', '2032-05-31', '2031-09-01', '2031-10-31', 324, 3, false, %s, %s)`,
		yearA, ts, ts, yearArch, ts, ts)
	w(`SELECT setval('monte_ore_settings_id_seq', 100)`)
	w(`INSERT INTO monte_ore_suspensions (id, "instituteId", "academicYear", name, "dateFrom", "dateTo", kind, category, notes,
	   "createdAt", "updatedAt") VALUES
	   (1, 1, '%s', 'Ponte', '2030-11-15', '2030-11-15', 'partial', 'holiday', NULL, %s, %s),
	   (2, 1, '%s', 'Sessione invernale', '2030-12-09', '2030-12-14', 'full_week', 'exam_session', 'Aule al piano terra', %s, %s),
	   (3, 1, '%s', 'Immacolata', '2030-12-07', '2030-12-08', 'partial', 'custom', '', %s, %s)`,
		yearA, ts, ts, yearA, ts, ts, yearA, ts, ts)
	w(`SELECT setval('monte_ore_suspensions_id_seq', 100)`)
	w(`INSERT INTO monte_ore_proposals (id, "userId", "academicYear", "validFrom", "validTo", status, "createdAt", "updatedAt") VALUES
	   (100, 4, '%s', '2030-11-04', '2031-10-31', 'generated', %s, %s),
	   (101, 5, '%s', '2030-11-04', '2031-10-31', 'approved', %s, %s)`, yearA, ts, ts, yearA, ts, ts)
	w(`SELECT setval('monte_ore_proposals_id_seq', 1000)`)
	w(`INSERT INTO monte_ore_schedules (id, "proposalId", "roomId", "dayOfWeek", "startTime", "endTime", "bookingType",
	   purpose, notes, "excludeDates", "generatedBookingIds", "createdAt", "updatedAt") VALUES
	   (1, 101, NULL, 2, '10:00', '12:00', 'lezione', 'Vecchia', NULL, '[]', '[]', %s, %s)`, ts, ts)
	w(`SELECT setval('monte_ore_schedules_id_seq', 1000)`)
	w(`INSERT INTO integration_configs (id, "instituteId", provider, "isEnabled", "createdAt", "updatedAt")
	   VALUES (1, 1, 'isidata', true, %s, %s)`, ts, ts)
	w(`SELECT setval('integration_configs_id_seq', 10)`)
	return b.String()
}

// seedUsers sono gli utenti con cui il test firma i token.
var seedUsers = map[string]auth.User{
	"admin":       {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin},
	"studente":    {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente},
	"docente":     {ID: 3, Email: "doc@test.local", Role: auth.RoleDocente},
	"adminattesa": {ID: 8, Email: "adminattesa@test.local", Role: auth.RoleAdmin},
}

// passwordHash è l'hash bcrypt (costo 4) della password del seed, uguale
// per tutti i database del test.
var passwordHash = sync.OnceValue(func() string {
	h, err := auth.HashPassword("Password1!", 4)
	if err != nil {
		panic(err)
	}
	return h
})

func newSeededDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := testpg.TenantDB(t) // salta il test senza CADENZA_TEST_DATABASE_URL
	if _, err := pool.Exec(context.Background(), seedSQL(passwordHash())); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return pool
}

// goServer è il server httptest con le rotte del pacchetto.
type goServer struct {
	srv       *httptest.Server
	auth      *auth.Service
	exportDir string
}

func newMonteOre(t *testing.T) *monteore.Service {
	t.Helper()
	v := validate.New(validate.WithLocation(rome))
	adapter, err := bookingadapter.New(bookingadapter.Config{Validator: v})
	if err != nil {
		t.Fatal(err)
	}
	return monteore.New(monteore.Config{Bookings: adapter, Notifier: &mail.Mailer{Location: rome}, Location: rome})
}

func newGoServer(t *testing.T, pool *pgxpool.Pool) *goServer {
	t.Helper()
	svc, err := auth.New(auth.Config{Secret: []byte(jwtSecret), TwoFAGraceDays: auth.DefaultTwoFAGraceDays})
	if err != nil {
		t.Fatal(err)
	}
	g := &goServer{auth: svc, exportDir: t.TempDir()}
	mux := http.NewServeMux()
	importapi.Register(mux, importapi.Deps{
		Authenticate: svc.Authenticate(authstore.Store{}),
		MonteOre:     newMonteOre(t),
		Exporter: &importer.Exporter{Config: config.ExcelExport{Enabled: true, Dir: g.exportDir,
			Tick: time.Minute, LookaheadDays: 30}},
		TempDir: filepath.Join(t.TempDir(), "imports"),
	})
	handler := apierror.JSONFallback(mux)
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := pool.Acquire(r.Context())
		if err != nil {
			apierror.Write(w, err)
			return
		}
		defer conn.Release()
		handler.ServeHTTP(w, r.WithContext(reqctx.WithTenantDB(testpg.WithEntitledTenant(r.Context()), conn)))
	}))
	t.Cleanup(g.srv.Close)
	return g
}

func (g *goServer) token(t *testing.T, who string) string {
	t.Helper()
	if who == "" {
		return ""
	}
	u, ok := seedUsers[who]
	if !ok {
		t.Fatalf("utente %q sconosciuto", who)
	}
	tok, err := g.auth.Sign(u)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// ---------------------------------------------------------------------------
// Richieste
// ---------------------------------------------------------------------------

type response struct {
	status int
	header http.Header
	body   []byte
}

func (r response) json(t *testing.T) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(r.body, &v); err != nil {
		t.Fatalf("corpo non JSON (%d): %.300s", r.status, r.body)
	}
	return v
}

// request è una richiesta: JSON (body) o multipart (file e campi).
type request struct {
	method, path string
	body         any
	file         *upload
	fields       [][2]string
}

type upload struct {
	field, name, mime string
	data              []byte
}

func do(t *testing.T, client *http.Client, base, token string, rq request) response {
	t.Helper()
	var rd io.Reader
	ctype := ""
	switch {
	case rq.file != nil || rq.fields != nil:
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for _, f := range rq.fields {
			_ = mw.WriteField(f[0], f[1])
		}
		if rq.file != nil {
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, rq.file.field, rq.file.name))
			if rq.file.mime != "" {
				h.Set("Content-Type", rq.file.mime)
			}
			pw, err := mw.CreatePart(h)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = pw.Write(rq.file.data)
		}
		_ = mw.Close()
		rd, ctype = &buf, mw.FormDataContentType()
	case rq.body != nil:
		data, err := json.Marshal(rq.body)
		if err != nil {
			t.Fatal(err)
		}
		rd, ctype = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequest(rq.method, base+rq.path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("User-Agent", userAgent)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", rq.method, rq.path, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response{status: res.StatusCode, header: res.Header, body: data}
}

func (g *goServer) do(t *testing.T, who string, rq request) response {
	t.Helper()
	return do(t, g.srv.Client(), g.srv.URL, g.token(t, who), rq)
}

// ---------------------------------------------------------------------------
// File di prova
// ---------------------------------------------------------------------------

// filledTemplate è il modello dell'anno compilato: cells sono "Foglio!A1"
// → valore (stringa o numero; nil svuota la cella).
func filledTemplate(t *testing.T, year string, settings *importer.TemplateSettings, cells map[string]any) []byte {
	t.Helper()
	data, err := importer.BuildMonteOreTemplate(year, settings, nil)
	if err != nil {
		t.Fatal(err)
	}
	return editXLSX(t, data, cells)
}

func editXLSX(t *testing.T, data []byte, cells map[string]any) []byte {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	keys := make([]string, 0, len(cells))
	for k := range cells {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		sheet, cell, _ := strings.Cut(k, "!")
		if !slices.Contains(f.GetSheetList(), sheet) {
			if _, err := f.NewSheet(sheet); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.SetCellValue(sheet, cell, cells[k]); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	return exceljsCompatible(t, buf.Bytes())
}

// sheetsXLSX è un file con i soli fogli e celle indicati.
func sheetsXLSX(t *testing.T, cells map[string]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	out := editXLSX(t, buf.Bytes(), cells)
	g, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if len(g.GetSheetList()) > 1 {
		if err := g.DeleteSheet("Sheet1"); err != nil {
			t.Fatal(err)
		}
	}
	buf.Reset()
	if _, err := g.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	return exceljsCompatible(t, buf.Bytes())
}

// exceljsCompatible riscrive docProps/core.xml con i prefissi "cp:" che il
// parser di ExcelJS si aspetta (excelize usa lo spazio dei nomi predefinito,
// valido ma rifiutato da ExcelJS con "Unexpected xml node in parseOpen"):
// serve solo a far leggere alla 1.x gli stessi file di prova.
func exceljsCompatible(t *testing.T, data []byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if f.Name == "docProps/core.xml" {
			content = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
				`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
				`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
				`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"><dc:creator>Cadenza</dc:creator>` +
				`<cp:lastModifiedBy>Cadenza</cp:lastModifiedBy></cp:coreProperties>`)
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(content)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// settingsA sono le impostazioni dell'anno A del seed (per i modelli dei
// file di prova).
func settingsA() *importer.TemplateSettings {
	h := 10.0
	return &importer.TemplateSettings{LessonsStartDate: "2030-11-04", LessonsEndDate: "2030-12-20", MinRequiredHours: &h}
}

// planFile è un piano compilato del docente email per l'anno year: fasce
// in Orario (riga 2 = prima settimana).
func planFile(t *testing.T, email, year string, orario map[string]any) []byte {
	t.Helper()
	cells := map[string]any{
		"Anagrafica!B1": year, "Anagrafica!B3": "Pianoforte", "Anagrafica!B5": email,
		"Anagrafica!B8": "Importato dal test",
	}
	for k, v := range orario {
		cells["Orario!"+k] = v
	}
	return filledTemplate(t, year, settingsA(), cells)
}

func xlsxUpload(name string, data []byte) *upload {
	return &upload{field: "file", name: name, mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data: data}
}

func csvUpload(name, text string) *upload {
	return &upload{field: "file", name: name, mime: "text/csv", data: []byte(text)}
}

// ---------------------------------------------------------------------------
// Stato del database
// ---------------------------------------------------------------------------

// dumpTables sono le tabelle che le rotte toccano.
var dumpTables = []string{"users", "courses", "monte_ore_proposals", "monte_ore_schedules", "monte_ore_slots",
	"integration_sync_runs", "integration_configs"}

// dumpDB legge le tabelle come JSON (row_to_json), normalizzate.
func dumpDB(t *testing.T, pool *pgxpool.Pool, n normalizer) map[string][]any {
	t.Helper()
	out := map[string][]any{}
	for _, tb := range dumpTables {
		rows, err := pool.Query(context.Background(), fmt.Sprintf(`SELECT row_to_json(t)::text FROM %s t ORDER BY id`, tb))
		if err != nil {
			t.Fatal(err)
		}
		var list []any
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			v, err := decodeOrdered([]byte(s))
			if err != nil {
				t.Fatal(err)
			}
			list = append(list, n.value(v))
		}
		rows.Close()
		out[tb] = list
	}
	return out
}

func diffDB(a, b map[string][]any) []string {
	var out []string
	for _, tb := range dumpTables {
		x, y := a[tb], b[tb]
		if len(x) != len(y) {
			out = append(out, fmt.Sprintf("%s: righe 1.x %d, 2.0 %d", tb, len(x), len(y)))
			continue
		}
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", tb, i), x[i], y[i], false)...)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// JSON con l'ordine delle chiavi
// ---------------------------------------------------------------------------

type object struct {
	keys []string
	vals map[string]any
}

func decodeOrdered(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return decodeValue(dec)
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); ok {
		switch d {
		case '{':
			o := &object{vals: map[string]any{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := o.vals[k]; !dup {
					o.keys = append(o.keys, k)
				}
				o.vals[k] = v
			}
			_, err := dec.Token()
			return o, err
		case '[':
			arr := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr = append(arr, v)
			}
			_, err := dec.Token()
			return arr, err
		}
	}
	return tok, nil
}

// diffJSON elenca le differenze fra a (1.x) e b (2.0); con ordered conta
// anche l'ordine delle chiavi.
func diffJSON(path string, a, b any, ordered bool) []string {
	switch x := a.(type) {
	case *object:
		y, ok := b.(*object)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x oggetto, 2.0 %s", path, show(b))}
		}
		var out []string
		for _, k := range x.keys {
			if _, ok := y.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: manca nella 2.0 (1.x %s)", path, k, show(x.vals[k])))
				continue
			}
			out = append(out, diffJSON(path+"."+k, x.vals[k], y.vals[k], ordered)...)
		}
		for _, k := range y.keys {
			if _, ok := x.vals[k]; !ok {
				out = append(out, fmt.Sprintf("%s.%s: in più nella 2.0 (%s)", path, k, show(y.vals[k])))
			}
		}
		if ordered && len(out) == 0 && !slices.Equal(x.keys, y.keys) {
			out = append(out, fmt.Sprintf("%s: ordine delle chiavi\n  1.x %v\n  2.0 %v", path, x.keys, y.keys))
		}
		return out
	case []any:
		y, ok := b.([]any)
		if !ok {
			return []string{fmt.Sprintf("%s: 1.x array, 2.0 %s", path, show(b))}
		}
		if len(x) != len(y) {
			return []string{fmt.Sprintf("%s: lunghezza 1.x %d, 2.0 %d\n  1.x %s\n  2.0 %s", path, len(x), len(y), show(x), show(y))}
		}
		var out []string
		for i := range x {
			out = append(out, diffJSON(fmt.Sprintf("%s[%d]", path, i), x[i], y[i], ordered)...)
		}
		return out
	}
	if fmt.Sprint(a) != fmt.Sprint(b) || fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
		if na, ok := a.(json.Number); ok {
			if nb, ok := b.(json.Number); ok {
				fa, _ := na.Float64()
				fb, _ := nb.Float64()
				if fa == fb {
					return nil
				}
			}
		}
		return []string{fmt.Sprintf("%s: 1.x %s, 2.0 %s", path, show(a), show(b))}
	}
	return nil
}

func show(v any) string {
	b, _ := json.Marshal(plain(v))
	s := string(b)
	if len(s) > 600 {
		s = s[:600] + "…"
	}
	return s
}

func plain(v any) any {
	switch x := v.(type) {
	case *object:
		m := map[string]any{}
		for k, val := range x.vals {
			m[k] = plain(val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = plain(val)
		}
		return out
	}
	return v
}

// ---------------------------------------------------------------------------
// Normalizzazione
// ---------------------------------------------------------------------------

var (
	tokenRE = regexp.MustCompile(`^\d+-\d+-[a-f0-9]{16}\.[a-z0-9]{1,8}$`)
	isoRE   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$`)
)

// normalizer sostituisce gli istanti scritti durante il test con
// "<adesso>" e i token dei file temporanei con "<token>".
type normalizer struct{ start time.Time }

func (n normalizer) value(v any) any {
	switch x := v.(type) {
	case *object:
		out := &object{keys: x.keys, vals: map[string]any{}}
		for k, val := range x.vals {
			out.vals[k] = n.value(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = n.value(val)
		}
		return out
	case string:
		switch {
		case tokenRE.MatchString(x):
			return "<token>"
		case isoRE.MatchString(x):
			for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999-07:00"} {
				if ts, err := time.Parse(layout, x); err == nil {
					if ts.Sub(n.start) >= -5*time.Second {
						return "<adesso>"
					}
					return ts.UTC().Format("2006-01-02T15:04:05.000Z")
				}
			}
		}
		return x
	}
	return v
}
