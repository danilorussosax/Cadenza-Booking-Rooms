package importapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/config"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// TestIntegrazioneMonteOreImport: modello scaricato, compilato e caricato;
// la proposta è inviata, marcata come importata, con le date libere
// selezionate.
func TestIntegrazioneMonteOreImport(t *testing.T) {
	pool := newSeededDB(t)
	g := newGoServer(t, pool)

	tpl := g.do(t, "admin", request{method: "GET", path: "/api/admin/monte-ore/import-template.xlsx?academicYear=" + url.QueryEscape(yearA)})
	if tpl.status != http.StatusOK {
		t.Fatalf("modello: %d %s", tpl.status, tpl.body)
	}
	if cd := tpl.header.Get("Content-Disposition"); cd != `attachment; filename="monteore-template-2030-2031.xlsx"` {
		t.Errorf("Content-Disposition: %q", cd)
	}
	data := editXLSX(t, tpl.body, map[string]any{
		"Anagrafica!B5": "doc@test.local", "Anagrafica!B3": "Violino",
		"Orario!C3": "09:00-11:00 (A1)", "Orario!E3": "14:00-15:30", "Orario!C4": "09:00-11:00",
	})
	res := g.do(t, "admin", request{method: "POST", path: "/api/admin/monte-ore/import", file: xlsxUpload("piano.xlsx", data)})
	if res.status != http.StatusCreated {
		t.Fatalf("import: %d %s", res.status, res.body)
	}
	var body struct {
		Proposal struct {
			ID        int32
			Status    string
			Source    string
			Schedules []struct {
				DayOfWeek int
				StartTime string
				Notes     *string
				Purpose   *string
			}
		}
		Summary struct {
			SchedulesCreated  int
			TotalHoursPattern float64
		}
	}
	if err := json.Unmarshal(res.body, &body); err != nil {
		t.Fatal(err)
	}
	p := body.Proposal
	if p.Status != "submitted" || p.Source != "admin_import" || len(p.Schedules) != 2 {
		t.Fatalf("proposta inattesa: %+v", p)
	}
	if body.Summary.TotalHoursPattern != 3.5 || body.Summary.SchedulesCreated != 2 {
		t.Errorf("riepilogo: %+v", body.Summary)
	}
	if n := p.Schedules[0].Notes; n == nil || *n != "Aula consigliata: A1" {
		t.Errorf("note del pattern: %v", n)
	}
	var active, locked int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FILTER (WHERE "isActive"), count(*) FILTER (WHERE "isLocked")
		FROM monte_ore_slots WHERE "proposalId" = $1`, p.ID).Scan(&active, &locked); err != nil {
		t.Fatal(err)
	}
	if active != 12 || locked != 0 { // 7 settimane meno quella degli esami, lunedì e mercoledì
		t.Errorf("slot attivi %d, bloccati %d: attesi 12 e 0", active, locked)
	}
}

// TestIntegrazioneMonteOreModuloSpento: senza modulo le rotte del Monte Ore
// rispondono 404 MODULE_DISABLED anche senza login.
func TestIntegrazioneMonteOreModuloSpento(t *testing.T) {
	pool := newSeededDB(t)
	if _, err := pool.Exec(context.Background(), `UPDATE institutes SET "moduleMonteOreEnabled" = false`); err != nil {
		t.Fatal(err)
	}
	g := newGoServer(t, pool)
	for _, who := range []string{"", "admin"} {
		res := g.do(t, who, request{method: "GET", path: "/api/admin/monte-ore/import-template.xlsx"})
		if res.status != http.StatusNotFound || res.json(t)["code"] != "MODULE_DISABLED" {
			t.Errorf("%q: %d %s", who, res.status, res.body)
		}
	}
	// I corsi non dipendono dal modulo.
	res := g.do(t, "admin", request{method: "POST", path: "/api/courses/import", body: map[string]any{"csv": "SAD;Denominazione\nNEW;Nuovo"}})
	if res.status != http.StatusOK {
		t.Errorf("corsi: %d %s", res.status, res.body)
	}
}

// TestIntegrazioneIsidataErroreDelDatabase: un utente che viola un vincolo
// (email di un utente cancellato) si scarta da solo; gli altri restano
// (differenza voluta: nella 1.x il primo errore del database annulla tutto
// in silenzio).
func TestIntegrazioneIsidataErroreDelDatabase(t *testing.T) {
	pool := newSeededDB(t)
	g := newGoServer(t, pool)
	csv := "Matricola;Cognome;Nome;Email\n3001;Uno;Utente;uno@isi.it\n3002;Olga;Uscente;old@test.local\n3003;Tre;Utente;tre@isi.it\n"
	prev := g.do(t, "admin", request{method: "POST", path: "/api/admin/integrations/isidata-csv/preview", file: csvUpload("isi.csv", csv)})
	if prev.status != http.StatusOK {
		t.Fatalf("anteprima: %d %s", prev.status, prev.body)
	}
	var pv struct{ Token, Hash string }
	_ = json.Unmarshal(prev.body, &pv)
	res := g.do(t, "admin", request{method: "POST", path: "/api/admin/integrations/isidata-csv/apply",
		body: map[string]any{"token": pv.Token, "confirmedDiffHash": pv.Hash, "confirmCriticalWarnings": true}})
	if res.status != http.StatusCreated {
		t.Fatalf("applicazione: %d %s", res.status, res.body)
	}
	var ap struct {
		Status  string
		Summary struct{ Created, Errors int }
	}
	_ = json.Unmarshal(res.body, &ap)
	if ap.Status != "partial" || ap.Summary.Created != 2 || ap.Summary.Errors != 1 {
		t.Fatalf("esito: %s", res.body)
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE email IN ('uno@isi.it', 'tre@isi.it')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("utenti creati nel database: %d, attesi 2", n)
	}
	var payload string
	if err := pool.QueryRow(context.Background(), `SELECT "errorPayload"::text FROM integration_sync_runs ORDER BY id DESC LIMIT 1`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if payload != `[{"kind":"create","externalId":"3002","matricola":"3002","email":"old@test.local","msg":"Valore già usato da un altro utente (anche cancellato): email"}]` {
		t.Errorf("errorPayload: %s", payload)
	}
}

// TestIntegrazioneExportPeriodico: il job del processor scrive un file per
// istituto, con lo stato accanto; con l'export spento non parte.
func TestIntegrazioneExportPeriodico(t *testing.T) {
	pool := newSeededDB(t)
	if _, err := pool.Exec(context.Background(), bookingsSQL()); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	exp := &importer.Exporter{Config: config.ExcelExport{Enabled: true, Dir: dir, Tick: time.Minute, LookaheadDays: 30}}
	tenants := []importer.ExportTenant{{ID: "11111111-1111-1111-1111-111111111111", Location: rome},
		{ID: "22222222-2222-2222-2222-222222222222", Location: time.UTC}}
	job := &importer.ExportJob{
		Exporter:    exp,
		Tenants:     func(context.Context) ([]importer.ExportTenant, error) { return tenants, nil },
		Concurrency: 2,
		Acquire: func(ctx context.Context, _ string) (tenantdb.DBTX, func(), error) {
			c, err := pool.Acquire(ctx)
			if err != nil {
				return nil, nil, err
			}
			return c, c.Release, nil
		},
	}
	job.RunOnce(context.Background())
	for _, tn := range tenants {
		st := exp.Status(tn.ID)
		if !st.FileExists || st.LastExportRowCount != 5 || st.LastExportError != nil {
			t.Errorf("%s: stato %+v", tn.ID, st)
		}
		if _, err := os.Stat(filepath.Join(dir, tn.ID, importer.ExportFileName)); err != nil {
			t.Error(err)
		}
	}
	off := &importer.ExportJob{Exporter: &importer.Exporter{Config: config.ExcelExport{Dir: dir}}}
	if err := off.Run(context.Background()); err != nil {
		t.Errorf("job spento: %v", err)
	}
	res := (&importer.Exporter{Config: config.ExcelExport{Dir: dir}}).ExportNow(context.Background(), pool, "x", rome)
	if res.OK || res.Reason != importer.MsgExportDisabled {
		t.Errorf("export spento: %+v", res)
	}
}
