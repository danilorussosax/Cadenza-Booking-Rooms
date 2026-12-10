package importer

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

func str(s string) *string { return &s }

// fill compila un file con excelize.
func fill(t *testing.T, data []byte, cells map[string]any) []byte {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for k, v := range cells {
		sheet, cell, _ := strings.Cut(k, "!")
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if _, err := f.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestModelloMonteOre(t *testing.T) {
	h := 250.0
	data, err := BuildMonteOreTemplate("2026/2027", &TemplateSettings{LessonsStartDate: "2026-11-04", LessonsEndDate: "2027-01-20", MinRequiredHours: &h},
		[]TemplateSuspension{
			{DateFrom: "2026-12-21", DateTo: "2027-01-06", Kind: "full_week", Category: str("holiday"), Name: "Natale"},
			{DateFrom: "2026-11-13", DateTo: "2026-11-13", Kind: "partial", Category: str("exam_session"), Name: "Esami"},
		})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got := f.GetSheetList(); !reflect.DeepEqual(got, []string{"Istruzioni", "Anagrafica", "Orario", "Sospensioni", "Tipi attività"}) {
		t.Fatalf("fogli: %v", got)
	}
	check := func(sheet, cell, want string) {
		t.Helper()
		if v, _ := f.GetCellValue(sheet, cell); v != want {
			t.Errorf("%s!%s = %q, atteso %q", sheet, cell, v, want)
		}
	}
	check("Orario", "B2", "02 nov – 07 nov 2026")
	check("Orario", "G3", "Esame")
	check("Orario", "C9", "SOSPENSIONE: Natale")
	check("Orario", "H9", "SOSPENSIONE: Natale") // celle unite
	check("Orario", "C11", "Festa")
	check("Anagrafica", "B7", "250")
	check("Sospensioni", "D2", "holiday")
	if TemplateFileName("2026/2027") != "monteore-template-2026-2027.xlsx" || TemplateFileName("") != "monteore-template-AA.xlsx" {
		t.Error("nome del file")
	}
}

func TestLetturaPianoMonteOre(t *testing.T) {
	h := 10.0
	tpl, err := BuildMonteOreTemplate("2030/2031", &TemplateSettings{LessonsStartDate: "2030-11-04", LessonsEndDate: "2030-12-20", MinRequiredHours: &h}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data := fill(t, tpl, map[string]any{
		"Anagrafica!B5": " Doc@Test.Local ", "Anagrafica!B3": "Organo", "Anagrafica!B7": "abc",
		"Orario!C2": "09:00-11:00 (A1)", "Orario!C3": "09:00-11:00", "Orario!C4": "9:00 - 11:00 (B2)",
		"Orario!D2": "8:00-9:00; 10:00-10:30 ;", "Orario!E2": "boh", "Orario!F2": "24:00-25:00",
		"Orario!G2": "11:00-10:00", "Orario!H2": "Esame orale", "Orario!D3": true,
	})
	p, err := ParseMonteOreExcel(data)
	if err != nil {
		t.Fatal(err)
	}
	if p.Anagrafica.Email != "doc@test.local" || p.Anagrafica.MinHours != nil || *p.Anagrafica.Materia != "Organo" {
		t.Errorf("anagrafica: %+v", p.Anagrafica)
	}
	want := []ParsedSchedule{
		{DayOfWeek: 1, StartTime: "09:00", EndTime: "11:00", BookingType: "lezione", RoomHint: str("A1"), Notes: str("Aula consigliata: A1"), Occurrences: 3},
		{DayOfWeek: 2, StartTime: "08:00", EndTime: "09:00", BookingType: "lezione", Occurrences: 1},
		{DayOfWeek: 2, StartTime: "10:00", EndTime: "10:30", BookingType: "lezione", Occurrences: 1},
	}
	if !reflect.DeepEqual(p.Schedules, want) {
		t.Errorf("fasce:\n%+v\natteso\n%+v", p.Schedules, want)
	}
	wantWarn := []string{
		`Cella E2 (settimana "04 nov – 09 nov 2030"): segmento non riconosciuto "boh"`,
		`Cella F2: orario fuori range "24:00-25:00"`,
		`Cella G2: fine (10:00) non posteriore all'inizio (11:00)`,
		`Cella D3 (settimana "11 nov – 16 nov 2030"): segmento non riconosciuto "true"`,
	}
	if !reflect.DeepEqual(p.Warnings, wantWarn) {
		t.Errorf("avvisi:\n%q\natteso\n%q", p.Warnings, wantWarn)
	}

	for name, data := range map[string][]byte{"vuoto": nil, "non zip": []byte("ciao"), "zip rotto": []byte("PK\x03\x04xx")} {
		if _, err := ParseMonteOreExcel(data); err == nil {
			t.Errorf("%s: atteso un errore", name)
		}
	}
}

func TestDataDiExcel(t *testing.T) {
	if got := excelSerialISO(46000.5, false); got != "2025-12-09T12:00:00.000Z" {
		t.Errorf("seriale: %s", got)
	}
	for f, want := range map[string]bool{"dd/mm/yyyy": true, `"giorno" 0`: false, "[Red]0.00": false, "h:mm": true, "": false} {
		if isDateFormat(f) != want {
			t.Errorf("isDateFormat(%q) != %t", f, want)
		}
	}
}

func TestCorsiCSV(t *testing.T) {
	p := ParseCoursesCSV("\uFEFFSAD;Denominazione;X\r\nA1;\"Uno\"\n\n  \nB2\n")
	want := []CourseRow{{2, "A1", "Uno"}, {3, "B2", ""}}
	if p.Error != "" || !reflect.DeepEqual(p.Rows, want) || !reflect.DeepEqual(p.Headers, []string{"sad", "denominazione", "x"}) {
		t.Errorf("%+v", p)
	}
	if p := ParseCoursesCSV("code,name\nA,B"); p.Error != "" || p.Rows[0].Denominazione != "B" {
		t.Errorf("virgola: %+v", p)
	}
	if p := ParseCoursesCSV("a;b\n1;2"); p.Error != "Colonne richieste: SAD, Denominazione" {
		t.Errorf("colonne: %+v", p)
	}
	if p := ParseCoursesCSV(" \n"); len(p.Rows) != 0 || p.Error != "" {
		t.Errorf("vuoto: %+v", p)
	}
}

func TestMappingIsidata(t *testing.T) {
	if got := normalizeHeader(" Città-Né_1 "); got != "cittane1" {
		t.Errorf("normalizeHeader: %q", got)
	}
	headers := []string{"Matricola", "Nominativo", "E-mail", "Qualifica", "Stato"}
	ov, err := sanitizeOverrides(json.RawMessage(`{"email":" E-mail ","boh":"x","role":3}`))
	if err != nil {
		t.Fatal(err)
	}
	hm := buildHeaderMap(headers, ov)
	if b, _ := json.Marshal(hm); string(b) != `{"externalId":"Matricola","email":"E-mail","role":"Qualifica","matricola":"Matricola","status":"Stato","contractType":"Qualifica","userStatus":"Stato"}` {
		t.Errorf("headerMap: %s", b)
	}
	row := map[string]string{"Matricola": " 007 ", "Nominativo": "De Luca  Maria Rosa", "E-mail": "MR@X.IT", "Qualifica": "Docente a contratto", "Stato": "laureata"}
	u, msg := applyMapping(row, headers, hm)
	if u == nil {
		t.Fatal(msg)
	}
	if u.LastName != "De" || u.FirstName != "Luca Maria Rosa" || *u.Email != "mr@x.it" || u.Role != "docente" ||
		u.Status != "inactive" || *u.ContractType != "contratto_orario" || u.ExternalID != "007" {
		t.Errorf("utente: %+v", u)
	}
	b, _ := json.Marshal(u)
	if !strings.HasPrefix(string(b), `{"externalId":"007","email":"mr@x.it","firstName":"Luca Maria Rosa"`) ||
		!strings.HasSuffix(string(b), `"raw":{"Matricola":" 007 ","Nominativo":"De Luca  Maria Rosa","E-mail":"MR@X.IT","Qualifica":"Docente a contratto","Stato":"laureata"},"contractType":"contratto_orario"}`) {
		t.Errorf("JSON: %s", b)
	}
	if _, msg := applyMapping(map[string]string{"Nominativo": "Solo"}, headers, hm); msg != "riga senza matricola né email — impossibile matchare" {
		t.Errorf("senza chiavi: %q", msg)
	}
	u, _ = applyMapping(map[string]string{"E-mail": "a@b.it", "Nominativo": "A B"}, headers, hm)
	if u.ExternalID != "email_a13820235386" { // sha1("a@b.it"), primi 12 caratteri
		t.Errorf("externalId da email: %s", u.ExternalID)
	}
	if _, err := sanitizeOverrides(json.RawMessage(`[1]`)); err == nil {
		t.Error("override non oggetto accettato")
	}
	if _, err := parseOverridesInput(json.RawMessage(`"{x"`)); err == nil {
		t.Error("override non JSON accettato")
	}
	if ov, err := parseOverridesInput(json.RawMessage(`""`)); ov != nil || err != nil {
		t.Error("override vuoto")
	}
}

func TestDiffIsidata(t *testing.T) {
	active, inactive := true, false
	src := "isidata"
	locals := []tenantdb.User{
		{ID: 1, Email: "a@x.it", FirstName: "A", LastName: "A", Role: "studente", Matricola: str("0001"), IsActive: &active, ExternalSource: &src, ExternalId: str("0001")},
		{ID: 2, Email: "b@x.it", FirstName: "B", LastName: "B", Role: "studente", IsActive: &active, ExternalSource: &src, ExternalId: str("2")},
		{ID: 3, Email: "admin@x.it", FirstName: "C", LastName: "C", Role: "admin", IsActive: &active, ExternalSource: &src, ExternalId: str("3")},
		{ID: 4, Email: "d@x.it", FirstName: "D", LastName: "D", Role: "docente", IsActive: &inactive, ContractType: str("titolare")},
	}
	ext := []*ExternalUser{
		{ExternalID: "1", Email: str("a@x.it"), FirstName: "A", LastName: "A", Role: "studente", Matricola: str("1"), Status: "active"},
		{ExternalID: "9", Email: str("D@x.it"), FirstName: "D", LastName: "D", Role: "docente", Status: "active", CourseCode: str("ZZ")},
		{ExternalID: "8", FirstName: "N", LastName: "N", Role: "studente", Status: "active", CourseCode: str(" PIA ")},
	}
	d := computeDiff(ext, locals, src, map[string]int32{"PIA": 7})
	if len(d.ToCreate) != 1 || d.ToCreate[0].ExternalID != "8" || *d.ToCreate[0].CourseID != 7 {
		t.Errorf("toCreate: %+v", d.ToCreate)
	}
	if len(d.ToUpdate) != 2 || !reflect.DeepEqual(d.ToUpdate[0].FieldsChanged, []string{}) || !d.ToUpdate[0].LinkChanged ||
		!reflect.DeepEqual(d.ToUpdate[1].FieldsChanged, []string{"isActive"}) {
		t.Errorf("toUpdate: %+v", d.ToUpdate)
	}
	if len(d.ToOrphan) != 1 || d.ToOrphan[0].ID != 2 {
		t.Errorf("toOrphan: %+v", d.ToOrphan)
	}
	if len(d.Warnings) != 1 || d.Warnings[0].Msg != `1 utente con courseCode "ZZ" non riconosciuto: courseId non impostato. Verifica il catalogo corsi.` {
		t.Errorf("avvisi: %+v", d.Warnings)
	}
	s := computeSafetyChecks(d, 3)
	if len(s.Warnings) != 1 || s.Warnings[0].Level != "critical" || s.Warnings[0].Message != "Saranno disattivati 1 utenti (33% del totale, 1/3). Verifica che il file di import sia completo prima di proseguire." {
		t.Errorf("sicurezza: %+v", s)
	}
	if s := computeSafetyChecks(Diff{ToOrphan: make([]tenantdb.User, 20), ToCreate: make([]*ExternalUser, 100)}, 1000); len(s.Warnings) != 2 ||
		s.Warnings[0].Level != "warning" || s.Warnings[1].Code != "MASS_CREATION" {
		t.Errorf("soglie: %+v", s.Warnings)
	}
}

func TestFileTemporanei(t *testing.T) {
	now := time.Now()
	ts := TempStore{Dir: t.TempDir(), Now: func() time.Time { return now }}
	token, hash, err := ts.Persist("istituto-a", 7, []byte("dati"), "C:\\export\\Isidata 2026.CSV")
	if err != nil {
		t.Fatal(err)
	}
	if !tokenRE.MatchString(token) || !strings.HasPrefix(token, "7-") || !strings.HasSuffix(token, ".CSV") || len(hash) != 64 {
		t.Errorf("token %q hash %q", token, hash)
	}
	if string(ts.Read("istituto-a", token)) != "dati" {
		t.Error("rilettura")
	}
	if ts.Read("istituto-b", token) != nil {
		t.Error("il token vale in un altro istituto")
	}
	if ts.Read("istituto-a", "../"+token) != nil {
		t.Error("percorso relativo accettato")
	}
	now = now.Add(TempTTL + time.Second)
	if ts.Read("istituto-a", token) != nil {
		t.Error("file scaduto letto")
	}
	if _, err := os.Stat(filepath.Join(ts.Dir, "istituto-a", token)); !os.IsNotExist(err) {
		t.Error("file scaduto non eliminato")
	}
	for name, want := range map[string]string{"a.b.csv": ".csv", ".bashrc": "", "x": "", "a.": ".", "..": "", "d/e.xlsx": ".xlsx"} {
		if got := nodeExtname(name); got != want {
			t.Errorf("extname(%q) = %q, atteso %q", name, got, want)
		}
	}
}

func TestNomiDeiFogli(t *testing.T) {
	used := map[string]bool{}
	for _, c := range []struct{ in, want string }{
		{"Griglia · Sede: A/B", "Griglia · Sede A B"},
		{"Griglia · sede a b", "Griglia · sede a b (2)"},
		{"Griglia · Un nome molto lungo per un foglio", "Griglia · Un nome molto lung"},
		{"   ", "Sede"},
	} {
		if got := safeSheetName(c.in, used); got != c.want {
			t.Errorf("safeSheetName(%q) = %q, atteso %q", c.in, got, c.want)
		}
	}
}
