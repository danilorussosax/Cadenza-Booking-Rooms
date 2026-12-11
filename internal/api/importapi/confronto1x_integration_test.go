package importapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/importer/xlsxtest"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/testpg"
)

// EnvConfronto1x attiva il confronto con la 1.x: due database con lo stesso
// seed, l'app Express della 1.x (testdata/server1x.js) sul primo e le rotte
// Go sul secondo; gli stessi file vanno ai due backend e si confrontano
// stato HTTP, corpo (errori per riga compresi), i file Excel cella per
// cella e le tabelle toccate. Richiede node e backend/node_modules.
//
//	CADENZA_CONFRONTO_1X=1 CADENZA_TEST_DATABASE_URL=… go test ./internal/api/importapi -run Confronto1x
const EnvConfronto1x = "CADENZA_CONFRONTO_1X"

// backend è un lato del confronto: indirizzo, client, token e stato del
// flusso (i token dell'anteprima sono diversi sui due lati).
type backend struct {
	base   string
	client *http.Client
	token  func(who string) string
	state  map[string]string
	// exportFile è il file dell'export Excel di questo lato.
	exportFile string
}

// passo è un caso del confronto.
type passo struct {
	name, who string
	// req costruisce la richiesta per il lato (dal suo stato).
	req func(b *backend) request
	// after salva nello stato quello che serve ai passi successivi.
	after func(b *backend, r response)
	// sql gira sui due database prima della richiesta.
	sql string
	// xlsx: il corpo è un file Excel, si confronta cella per cella.
	xlsx bool
	// exportFile: dopo la richiesta si confrontano i file dell'export.
	exportFile bool
	// diverso: differenza voluta (si controlla solo lo stato della 2.0).
	diverso    string
	statusGo   int
	normalizza func(any) any
}

func TestIntegrazioneConfronto1xImport(t *testing.T) {
	if os.Getenv(EnvConfronto1x) != "1" {
		t.Skipf("%s non impostata: confronto con la 1.x saltato", EnvConfronto1x)
	}
	nodeDB := newSeededDB(t)
	goDB := newSeededDB(t)
	exportDir := t.TempDir()
	nodeExport := filepath.Join(exportDir, "cadenza-prenotazioni.xlsx")
	node := startNode1x(t, nodeDB, nodeExport)
	g := newGoServer(t, goDB)
	n := normalizer{start: time.Now()}

	sides := []*backend{
		{base: node.base, client: node.client, state: map[string]string{}, exportFile: nodeExport},
		{base: g.srv.URL, client: g.srv.Client(), state: map[string]string{},
			exportFile: filepath.Join(g.exportDir, testpg.EntitledTenantID, "cadenza-prenotazioni.xlsx")},
	}
	for _, s := range sides {
		s.token = func(who string) string { return g.token(t, who) }
	}
	if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
		t.Fatalf("i due database non partono uguali:\n%s", strings.Join(d, "\n"))
	}

	passi := passiConfronto(t, sides[0])
	identici, voluti := 0, 0
	for _, p := range passi {
		ok := t.Run(p.name, func(t *testing.T) {
			if p.sql != "" {
				for _, db := range []*pgxpool.Pool{nodeDB, goDB} {
					if _, err := db.Exec(context.Background(), p.sql); err != nil {
						t.Fatalf("preparazione: %v", err)
					}
				}
			}
			var res [2]response
			for i, s := range sides {
				res[i] = do(t, s.client, s.base, s.token(p.who), p.req(s))
				if p.after != nil {
					p.after(s, res[i])
				}
			}
			want, got := res[0], res[1]
			if p.diverso != "" {
				voluti++
				if got.status != p.statusGo {
					t.Fatalf("2.0: stato %d, atteso %d (%s): %s", got.status, p.statusGo, p.diverso, got.body)
				}
				t.Logf("differenza voluta (%s): 1.x %d %.200s, 2.0 %d %.200s", p.diverso, want.status, want.body, got.status, got.body)
				return
			}
			if got.status != want.status {
				t.Fatalf("stato: 1.x %d, 2.0 %d\n1.x %.2000s\n2.0 %.2000s", want.status, got.status, want.body, got.body)
			}
			for _, h := range []string{"Content-Disposition"} {
				if a, b := want.header.Get(h), got.header.Get(h); a != b {
					t.Errorf("header %s: 1.x %q, 2.0 %q", h, a, b)
				}
			}
			wantMT, _, _ := mime.ParseMediaType(want.header.Get("Content-Type"))
			gotMT, _, _ := mime.ParseMediaType(got.header.Get("Content-Type"))
			if wantMT != gotMT {
				t.Errorf("Content-Type: 1.x %q, 2.0 %q", wantMT, gotMT)
			}
			if p.xlsx {
				confrontaXLSX(t, want.body, got.body)
			} else {
				confrontaJSON(t, n, p, want, got)
			}
			if p.exportFile {
				a, err := os.ReadFile(sides[0].exportFile)
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(sides[1].exportFile)
				if err != nil {
					t.Fatal(err)
				}
				confrontaXLSX(t, a, b)
			}
			if d := diffDB(dumpDB(t, nodeDB, n), dumpDB(t, goDB, n)); len(d) > 0 {
				t.Errorf("database diversi dopo la richiesta:\n%s", strings.Join(d, "\n"))
			}
		})
		if ok {
			identici++
		}
	}
	t.Logf("confronto con la 1.x: %d/%d passi superati (%d con differenze volute)", identici, len(passi), voluti)
}

func confrontaJSON(t *testing.T, n normalizer, p passo, want, got response) {
	t.Helper()
	a, err := decodeOrdered(want.body)
	if err != nil {
		t.Fatalf("1.x: corpo non JSON: %v\n%.500s", err, want.body)
	}
	b, err := decodeOrdered(got.body)
	if err != nil {
		t.Fatalf("2.0: corpo non JSON: %v\n%.500s", err, got.body)
	}
	if os.Getenv("CADENZA_CONFRONTO_LOG") == "1" {
		t.Logf("%d %.1500s", got.status, got.body)
	}
	a, b = n.value(a), n.value(b)
	if p.normalizza != nil {
		a, b = p.normalizza(a), p.normalizza(b)
	}
	if d := diffJSON("", a, b, true); len(d) > 0 {
		t.Errorf("%d differenze nel corpo (1.x → 2.0):\n%s\n1.x %.3000s\n2.0 %.3000s", len(d), strings.Join(d, "\n"), want.body, got.body)
	}
}

// confrontaXLSX confronta due file Excel cella per cella (valori, stili,
// celle unite, larghezze, note, riquadri), salvo l'ora dell'export.
func confrontaXLSX(t *testing.T, want, got []byte) {
	t.Helper()
	opt := xlsxtest.Options{SkipCells: map[string]bool{"Info sync!B4": true}}
	a, err := xlsxtest.Describe(want, opt)
	if err != nil {
		t.Fatalf("1.x: file non leggibile: %v", err)
	}
	b, err := xlsxtest.Describe(got, opt)
	if err != nil {
		t.Fatalf("2.0: file non leggibile: %v", err)
	}
	if d := xlsxtest.Diff(a, b); len(d) > 0 {
		if len(d) > 80 {
			d = append(d[:80], "…")
		}
		t.Errorf("file Excel diversi (- 1.x, + 2.0):\n%s", strings.Join(d, "\n"))
	}
}

// ---------------------------------------------------------------------------
// Passi
// ---------------------------------------------------------------------------

func get(path string) func(*backend) request {
	return func(*backend) request { return request{method: "GET", path: path} }
}

func postJSON(path string, body any) func(*backend) request {
	return func(*backend) request { return request{method: "POST", path: path, body: body} }
}

func postFile(path string, u *upload, fields ...[2]string) func(*backend) request {
	return func(*backend) request { return request{method: "POST", path: path, file: u, fields: fields} }
}

// saveToken salva token e hash dell'anteprima.
func saveToken(b *backend, r response) {
	var v struct{ Token, Hash string }
	_ = json.Unmarshal(r.body, &v)
	b.state["token"], b.state["hash"] = v.Token, v.Hash
}

// applyBody è il corpo dell'applicazione con il token del lato.
func applyBody(path string, extra map[string]any) func(*backend) request {
	return func(b *backend) request {
		body := map[string]any{"token": b.state["token"], "confirmedDiffHash": b.state["hash"]}
		for k, v := range extra {
			body[k] = v
		}
		return request{method: "POST", path: path, body: body}
	}
}

// statusExport toglie dallo stato dell'export i valori che dipendono dal
// lato (percorso) o dall'orologio (durata, dimensione, data del file).
func statusExport(v any) any {
	o, ok := v.(*object)
	if !ok {
		return v
	}
	for _, k := range []string{"path", "durationMs", "sizeBytes", "lastExportDurationMs", "lastExportSizeBytes", "fileMtime", "lastExportAt"} {
		if _, ok := o.vals[k]; ok {
			o.vals[k] = "<variabile>"
		}
	}
	return o
}

const (
	pathTemplate = "/api/admin/monte-ore/import-template.xlsx"
	pathImport   = "/api/admin/monte-ore/import"
	pathCourses  = "/api/courses/import"
	pathIsiPrev  = "/api/admin/integrations/isidata-csv/preview"
	pathIsiApply = "/api/admin/integrations/isidata-csv/apply"
	pathE3Prev   = "/api/admin/integrations/esse3-csv/preview"
	pathE3Apply  = "/api/admin/integrations/esse3-csv/apply"
	pathRuns     = "/api/admin/integrations/runs"
)

func passiConfronto(t *testing.T, node *backend) []passo {
	var ps []passo
	add := func(p passo) {
		if p.who == "" {
			p.who = "admin"
		}
		if p.who == "-" {
			p.who = ""
		}
		ps = append(ps, p)
	}
	a := url.QueryEscape(yearA)

	// ---- Monte Ore: modello -------------------------------------------------
	add(passo{name: "modello dell'anno", req: get(pathTemplate + "?academicYear=" + a), xlsx: true})
	add(passo{name: "modello di un anno senza impostazioni", req: get(pathTemplate + "?year=" + url.QueryEscape(yearNone)), xlsx: true})
	add(passo{name: "modello senza login", who: "-", req: get(pathTemplate)})
	add(passo{name: "modello da studente", who: "studente", req: get(pathTemplate)})
	add(passo{name: "modello da admin in attesa", who: "adminattesa", req: get(pathTemplate)})

	// ---- Monte Ore: import ---------------------------------------------------
	doc := func(orario map[string]any) []byte { return planFile(t, "Doc@Test.local ", yearA, orario) }
	valid := map[string]any{
		"C3": "09:00-11:00 (A12)", "C4": "09:00-11:00", "C5": "9:00 - 11:00 (Aula 3)",
		"D3": "8:00-9:00 (B1)", "E3": "14:00-16:00; 16:30-17:30;", "F3": "boh", "G3": "25:00-26:00",
		"H3": "12:00-11:00", "E5": "Esame orale", "D4": 0.5,
	}
	add(passo{name: "import senza file", req: postJSON(pathImport, map[string]any{})})
	add(passo{name: "import con un tipo non ammesso", req: postFile(pathImport, csvUpload("piano.csv", "a;b"))})
	add(passo{name: "import con un campo diverso da file",
		req: postFile(pathImport, &upload{field: "documento", name: "piano.xlsx", mime: "application/octet-stream", data: doc(valid)})})
	add(passo{name: "import di un file non Excel", req: postFile(pathImport, xlsxUpload("piano.xlsx", []byte("ciao, non sono un xlsx")))})
	add(passo{name: "import di un file vuoto", req: postFile(pathImport, xlsxUpload("piano.xlsx", nil))})
	add(passo{name: "import senza foglio Anagrafica", req: postFile(pathImport, xlsxUpload("piano.xlsx", sheetsXLSX(t, map[string]any{"Dati!A1": "x"})))})
	add(passo{name: "import con email non valida", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "doc at test", yearA, valid)))})
	add(passo{name: "import con anno non valido", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "doc@test.local", "2030-2031", valid)))})
	add(passo{name: "import con anno incoerente", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "doc@test.local", "2030/2032", valid)))})
	add(passo{name: "import di un docente inesistente", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "nessuno@test.local", yearA, valid)))})
	add(passo{name: "import di un anno non configurato", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "doc@test.local", yearNone, valid)))})
	add(passo{name: "import di un anno archiviato", req: postFile(pathImport, xlsxUpload("piano.xlsx", planFile(t, "doc@test.local", yearArch, valid)))})
	add(passo{name: "import con un solo giorno", req: postFile(pathImport, xlsxUpload("uno.xlsx", doc(map[string]any{"C3": "09:00-11:00"})))})
	add(passo{name: "import senza foglio Orario",
		req: postFile(pathImport, xlsxUpload("solo-anagrafica.xlsx", sheetsXLSX(t, map[string]any{
			"Anagrafica!A1": "Anno Accademico", "Anagrafica!B1": yearA, "Anagrafica!A2": " EMAIL ", "Anagrafica!B2": "studente@test.local",
			"Anagrafica!A3": "Soglia ore", "Anagrafica!B3": 12, "Anagrafica!A4": "Note", "Anagrafica!B4": "  ",
		})))})
	// Solo docenti, 2–4 giorni controllati prima di scrivere (864acaa).
	add(passo{name: "import per un admin", req: postFile(pathImport, xlsxUpload("admin.xlsx", planFile(t, "admin@test.local", yearA, valid)))})
	add(passo{name: "import con cinque giorni", req: postFile(pathImport, xlsxUpload("cinque.xlsx", doc(map[string]any{
		"C3": "09:00-10:00", "D3": "09:00-10:00", "E3": "09:00-10:00", "F3": "09:00-10:00", "G3": "09:00-10:00",
	})))})
	add(passo{name: "import senza fasce", req: postFile(pathImport, xlsxUpload("vuoto.xlsx", doc(map[string]any{})))})
	add(passo{name: "import valido con avvisi", req: postFile(pathImport, xlsxUpload("piano Doc.xlsx", doc(valid)))})
	add(passo{name: "reimport senza sovrascrivere", req: postFile(pathImport, xlsxUpload("piano.xlsx", doc(valid)), [2]string{"overwrite", "FALSE"})})
	add(passo{name: "reimport che sovrascrive", req: postFile(pathImport, xlsxUpload("piano2.xlsx", doc(map[string]any{
		"C3": "10:00-12:00", "F3": "15:00-17:00 (Sala)", "F4": "15:00-17:00", "F6": "SOSPENSIONE: x",
	})))})
	// Il modello scaricato dalla 1.x (ExcelJS), compilato e caricato sui
	// due lati: i file nati prima del passaggio alla 2.0 restano validi.
	add(passo{name: "import di un modello della 1.x compilato", req: func(*backend) request {
		tpl := do(t, node.client, node.base, node.token("admin"), request{method: "GET", path: pathTemplate + "?academicYear=" + a})
		if tpl.status != http.StatusOK {
			t.Fatalf("modello della 1.x: %d %s", tpl.status, tpl.body)
		}
		data := editXLSX(t, tpl.body, map[string]any{
			"Anagrafica!B3": "Organo", "Anagrafica!B5": "doc@test.local", "Anagrafica!B8": "Dal modello 1.x",
			"Orario!D2": "11:00-13:00 (Organo)", "Orario!D3": "11:00-13:00", "Orario!H5": "09:00-10:30",
		})
		return request{method: "POST", path: pathImport, file: xlsxUpload("modello-1x.xlsx", data)}
	}})
	add(passo{name: "import su una proposta generata", req: postFile(pathImport, xlsxUpload("dora.xlsx", planFile(t, "dora@test.local", yearA, valid)))})
	add(passo{name: "import su una proposta approvata", req: postFile(pathImport, xlsxUpload("ezio.xlsx", planFile(t, "ezio@test.local", yearA, valid)))})
	add(passo{name: "import su una proposta approvata con force", req: func(*backend) request {
		return request{method: "POST", path: pathImport + "?force=true", file: xlsxUpload("ezio.xlsx", planFile(t, "ezio@test.local", yearA, valid))}
	}})
	add(passo{name: "import di un titolare sotto contratto", req: postFile(pathImport, xlsxUpload("tito.xlsx", planFile(t, "tito@test.local", yearA, valid)))})
	add(passo{name: "import di un docente cancellato", req: postFile(pathImport, xlsxUpload("olga.xlsx", planFile(t, "old@test.local", yearA, valid)))})
	add(passo{name: "import da studente", who: "studente", req: postFile(pathImport, xlsxUpload("piano.xlsx", doc(valid)))})

	// ---- Corsi ------------------------------------------------------------------
	add(passo{name: "corsi senza csv", req: postJSON(pathCourses, map[string]any{})})
	add(passo{name: "corsi senza le colonne", req: postJSON(pathCourses, map[string]any{"csv": "Codice Corso;Nome Corso\nA;B"})})
	add(passo{name: "corsi", req: postJSON(pathCourses, map[string]any{"csv": "\uFEFFSAD;Denominazione;Altro\r\n" +
		"PIA;Pianoforte;x\nVIO;Violino;\nOLD;Vecchio corso ripristinato;\nNEW1;Nuovo corso;\n;Senza codice;\n" +
		"\"QQ\";\"Tra virgolette\"\nCODICE-TROPPO-LUNGO-PER-IL-CAMPO;Troncato\n  \nCHI\n"})})
	add(passo{name: "corsi con la virgola", req: postJSON(pathCourses, map[string]any{"csv": "code,name\nPIA,Pianoforte storico\nNEW2,Altro corso"})})
	add(passo{name: "corsi da docente", who: "docente", req: postJSON(pathCourses, map[string]any{"csv": "SAD;Denominazione\nX;Y"})})

	// ---- Isidata / ESSE3 ---------------------------------------------------------
	isidata := "Matricola;Cognome;Nome;Email;Ruolo;Stato;Codice Corso;Corso;Qualifica\n" +
		"0001001;Rossi;Anna;anna.rossi@isi.it;Studente;Attivo;PIA;;\n" +
		"1002;Verdi;Bruno Maria;bruno.verdi@isi.it;Studente;Cessato;VIO;;\n" +
		"1003;Neri;Carla;CARLA.NERI@isi.it;Docente;;;;Titolare di cattedra\n" +
		"2001;Gialli;Gino;;Studente;;XYZ;;\n" +
		"2002;Viola;Vera;vera.viola@isi.it;Docente;;;Organo;Contratto orario\n" +
		"M999;Senzalegame;Mario;mario.m999@test.local;Studente;;CHI;;\n" +
		";Senza;Matricola;;;;;;\n" +
		"2003;;;x@y.it;;;;;\n" +
		"2004;Errato;Email;non-una-email;Studente;;XYZ;;\n" +
		// Un admin (matricola 1005) non si modifica mai: IMPORT_ADMIN_SKIPPED.
		"1005;Admin;Ivo;admin.isi@isi.it;Docente;Cessato;;;\n" +
		// Tipologie del Monte Ore (88f7dad).
		"2005;Collab;Ora;ora.collab@isi.it;Docente;;;;Collaborazione\n" +
		"2006;Tempo;Teo;teo.tempo@isi.it;Docente;;;;Titolare a tempo definito\n" +
		// Email di un utente cancellato: errore per riga (rowErrors).
		"2007;Uscente;Olga;old@test.local;Docente;;;;\n" +
		"\n"
	add(passo{name: "anteprima senza file", req: postJSON(pathIsiPrev, map[string]any{})})
	add(passo{name: "anteprima con override non JSON", req: postFile(pathIsiPrev, csvUpload("isi.csv", isidata), [2]string{"mappingOverrides", "{boh"})})
	add(passo{name: "anteprima con override non oggetto", req: postFile(pathIsiPrev, csvUpload("isi.csv", isidata), [2]string{"mappingOverrides", "[1]"})})
	add(passo{name: "anteprima con un tipo non ammesso", req: postFile(pathIsiPrev, &upload{field: "file", name: "foto.png", mime: "image/png", data: []byte("x")})})
	add(passo{name: "anteprima con un campo inatteso", req: postFile(pathIsiPrev, &upload{field: "documento", name: "isi.csv", mime: "text/csv", data: []byte(isidata)})})
	add(passo{name: "anteprima di un file oltre 10 MB", req: postFile(pathIsiPrev, csvUpload("grande.csv", strings.Repeat("x", 10*1024*1024+1)))})
	add(passo{name: "anteprima Isidata", req: postFile(pathIsiPrev, csvUpload("export isidata.csv", isidata),
		[2]string{"mappingOverrides", `{"courseName":"Corso","boh":"x","email":"  "}`}), after: saveToken})
	add(passo{name: "applica senza token", req: postJSON(pathIsiApply, map[string]any{})})
	add(passo{name: "applica con token non valido", req: postJSON(pathIsiApply, map[string]any{"token": "../etc/passwd", "confirmedDiffHash": "x"})})
	add(passo{name: "applica con hash non valido", req: postJSON(pathIsiApply, map[string]any{"token": "1-1700000000000-0123456789abcdef.csv", "confirmedDiffHash": "zz"})})
	add(passo{name: "applica il token di un altro admin", req: postJSON(pathIsiApply, map[string]any{
		"token": "2-1700000000000-0123456789abcdef.csv", "confirmedDiffHash": strings.Repeat("a", 64)})})
	add(passo{name: "applica un token scaduto", req: postJSON(pathIsiApply, map[string]any{
		"token": "1-1700000000000-0123456789abcdef.csv", "confirmedDiffHash": strings.Repeat("a", 64)})})
	add(passo{name: "applica con un hash diverso", req: func(b *backend) request {
		return request{method: "POST", path: pathIsiApply, body: map[string]any{"token": b.state["token"], "confirmedDiffHash": strings.Repeat("0", 64)}}
	}})
	add(passo{name: "applica con override non oggetto", req: applyBody(pathIsiApply, map[string]any{"mappingOverrides": `{"email":"Email"}`})})
	add(passo{name: "applica Isidata", req: applyBody(pathIsiApply, map[string]any{"mappingOverrides": map[string]any{"courseName": "Corso"}})})
	add(passo{name: "applica di nuovo lo stesso file", req: applyBody(pathIsiApply, nil)})
	add(passo{name: "storico", req: get(pathRuns)})

	xlsxE3 := sheetsXLSX(t, map[string]any{
		"Studenti!A1": "Matricola Studente", "Studenti!B1": "Cognome", "Studenti!C1": "Nome", "Studenti!D1": "Mail Istituzionale",
		"Studenti!E1": "Stato Carriera", "Studenti!F1": "Codice CdS", "Studenti!G1": "__proto__",
		"Studenti!A2": "E3001", "Studenti!B2": "Bianchi", "Studenti!C2": "Elena", "Studenti!D2": "elena.bianchi@unimi.it",
		"Studenti!E2": "Laureato", "Studenti!F2": "PIA", "Studenti!G2": "x",
		"Studenti!A3": 3002, "Studenti!B3": "Ferri", "Studenti!C3": "Luca", "Studenti!D3": "luca.ferri@unimi.it",
		"Studenti!E3": "In corso", "Studenti!F3": "CHI",
		"Studenti!A5": "E3003", "Studenti!C5": "Solo Nome",
	})
	add(passo{name: "anteprima ESSE3 da Excel", req: postFile(pathE3Prev, &upload{field: "file", name: "esse3.xlsx", mime: "application/octet-stream", data: xlsxE3}), after: saveToken})
	add(passo{name: "applica ESSE3", req: applyBody(pathE3Apply, nil)})

	// Disattivazione di massa: il file ha un solo utente di Isidata.
	add(passo{name: "anteprima con disattivazione di massa", req: postFile(pathIsiPrev, csvUpload("parziale.csv", "Matricola,Cognome,Nome\n1002,Verdi,Bruno\n")), after: saveToken})
	add(passo{name: "applica senza conferma", req: applyBody(pathIsiApply, map[string]any{"confirmCriticalWarnings": "true"})})
	add(passo{name: "applica con conferma", req: applyBody(pathIsiApply, map[string]any{"confirmCriticalWarnings": true})})
	ritorno := "Matricola;Cognome;Nome;Email\n1002;Verdi;Bruno;bruno.verdi@isi.it\n1003;Neri;Carla;carla.neri@isi.it\n2001;Gialli;Gino;\n"
	add(passo{name: "anteprima di ritorno", req: postFile(pathIsiPrev, csvUpload("ritorno.csv", ritorno)), after: saveToken})
	add(passo{name: "applica di ritorno", req: applyBody(pathIsiApply, map[string]any{"confirmCriticalWarnings": true})})
	add(passo{name: "storico filtrato", req: get(pathRuns + "?provider=isidata&limit=2")})
	add(passo{name: "storico di un provider non valido", req: get(pathRuns + "?provider=boh")})
	add(passo{name: "storico per configurazione", req: get(pathRuns + "?configId=1&limit=0")})
	add(passo{name: "confronto col run precedente", req: get(pathRuns + "/4/compare-previous")})
	add(passo{name: "confronto del primo run", req: get(pathRuns + "/1/compare-previous")})
	add(passo{name: "confronto di un run inesistente", req: get(pathRuns + "/999/compare-previous")})
	add(passo{name: "confronto con id non valido", req: get(pathRuns + "/abc/compare-previous")})
	add(passo{name: "storico da studente", who: "studente", req: get(pathRuns)})

	// ---- Export Excel -----------------------------------------------------------------
	add(passo{name: "stato dell'export", req: get("/api/admin/excel-export/status"), normalizza: statusExport, sql: bookingsSQL()})
	add(passo{name: "export immediato", req: postJSON("/api/admin/excel-export/export-now", map[string]any{}),
		normalizza: statusExport, exportFile: true})
	add(passo{name: "stato dopo l'export", req: get("/api/admin/excel-export/status"), normalizza: statusExport})
	add(passo{name: "scarica l'export", req: get("/api/admin/excel-export/download"), xlsx: true})
	add(passo{name: "export da docente", who: "docente", req: postJSON("/api/admin/excel-export/export-now", map[string]any{})})
	return ps
}

// bookingsSQL sono le prenotazioni di oggi e di domani (ora di Roma) per
// l'export.
func bookingsSQL() string {
	now := time.Now().In(rome)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, rome)
	at := func(d time.Time, h, m int) string {
		return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, rome).UTC().Format(time.RFC3339)
	}
	tomorrow := day.AddDate(0, 0, 1)
	ts := "'2026-01-15 10:00:00+00'"
	rows := []string{
		fmt.Sprintf("(1, 3, 1, '%s', '%s', 'confirmed', 'lezione', 'manual', %s, %s)", at(day, 10, 0), at(day, 11, 30), ts, ts),
		fmt.Sprintf("(2, 2, 2, '%s', '%s', 'confirmed', 'studio_individuale', 'manual', %s, %s)", at(day, 9, 15), at(day, 10, 0), ts, ts),
		fmt.Sprintf("(3, 1, 4, '%s', '%s', 'confirmed', 'concerto', 'manual', %s, %s)", at(day, 20, 0), at(day, 22, 30), ts, ts),
		fmt.Sprintf("(4, 3, 6, '%s', '%s', 'confirmed', 'prova', 'manual', %s, %s)", at(tomorrow, 10, 0), at(tomorrow, 11, 0), ts, ts),
		fmt.Sprintf("(5, 2, 3, '%s', '%s', 'cancelled', 'lezione', 'manual', %s, %s)", at(day, 12, 0), at(day, 13, 0), ts, ts),
		fmt.Sprintf("(6, 3, 3, '%s', '%s', 'confirmed', 'altro', 'manual', %s, %s)", at(day, 7, 0), at(day, 8, 30), ts, ts),
	}
	return `INSERT INTO bookings (id, "userId", "roomId", "startTime", "endTime", status, type, origin, "createdAt", "updatedAt") VALUES ` +
		strings.Join(rows, ", ") + `;
		INSERT INTO concert_info ("bookingId", title, "createdAt", "updatedAt") VALUES (3, 'Gala di Natale', ` + ts + `, ` + ts + `);
		SELECT setval('bookings_id_seq', 100)`
}

// ---------------------------------------------------------------------------
// Server Node della 1.x
// ---------------------------------------------------------------------------

type node1x struct {
	base   string
	client *http.Client
}

// startNode1x avvia testdata/server1x.js sul database db (porta libera, mai
// la 3199 di Playwright) e lo spegne a fine test.
func startNode1x(t *testing.T, db *pgxpool.Pool, exportPath string) *node1x {
	t.Helper()
	root := moduleRoot(t)
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node non trovato: confronto con la 1.x saltato")
	}
	if _, err := os.Stat(filepath.Join(root, "backend", "node_modules")); err != nil {
		t.Skip("backend/node_modules assente (npm ci in backend/): confronto con la 1.x saltato")
	}
	port := freePort(t)
	cfg := db.Config().ConnConfig
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, nodeBin, filepath.Join(root, "internal", "api", "importapi", "testdata", "server1x.js"),
		filepath.Join(root, "backend"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"NODE_ENV=test",
		"PORT="+strconv.Itoa(port),
		"DB_DIALECT=postgres",
		"DB_HOST="+cfg.Host,
		"DB_PORT="+strconv.Itoa(int(cfg.Port)),
		"DB_NAME="+cfg.Database,
		"DB_USER="+cfg.User,
		"DB_PASSWORD="+cfg.Password,
		"DB_LOGGING=false",
		"DB_SYNC_MODE=none",
		"JWT_SECRET="+jwtSecret,
		"SESSION_SECRET=confronto-importapi",
		"BCRYPT_COST=4",
		"DISABLE_RATE_LIMIT=true",
		"TZ=Europe/Rome",
		"INSTITUTION_TZ=Europe/Rome",
		"EXCEL_EXPORT_ENABLED=true",
		"EXCEL_EXPORT_PATH="+exportPath,
		"EXCEL_EXPORT_LOOKAHEAD_DAYS=30",
	)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "node1x.log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdout, cmd.Stderr = logFile, logFile
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("avvio node: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = cmd.Wait()
		_ = logFile.Close()
		if t.Failed() {
			if out, err := os.ReadFile(logFile.Name()); err == nil {
				s := string(out)
				if len(s) > 6000 {
					s = s[len(s)-6000:]
				}
				t.Logf("log della 1.x:\n%s", s)
			}
		}
	})
	nd := &node1x{base: fmt.Sprintf("http://127.0.0.1:%d", port), client: &http.Client{Timeout: 60 * time.Second}}
	deadline := time.Now().Add(90 * time.Second)
	for {
		res, err := nd.client.Get(nd.base + "/api/health")
		if err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nd
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("la 1.x non risponde su %s: %v", nd.base, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("percorso del test non disponibile")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "..")
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
