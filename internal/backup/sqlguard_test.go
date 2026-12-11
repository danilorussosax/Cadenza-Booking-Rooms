package backup

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// Casi di backend/tests/unit/psqlScriptGuard.test.js della 1.x (stessi
// testi): il lexer della 2.0 deve accettare e rifiutare gli stessi dump.

// guardGood ha la forma di un dump di pg_dump recente: \restrict in testa,
// \unrestrict in coda, dati COPY che possono contenere qualunque cosa fino a
// "\.".
var guardGood = strings.Join([]string{
	`--`,
	`-- PostgreSQL database dump`,
	`--`,
	``,
	`\restrict K1abc`,
	``,
	`SET client_encoding = 'UTF8';`,
	`SELECT pg_catalog.set_config('search_path', '', false);`,
	`CREATE TABLE public.users (`,
	`    id integer NOT NULL,`,
	`    note text DEFAULT ''::text,`,
	`    "we""ird\name" text`,
	`);`,
	`CREATE FUNCTION public.f() RETURNS text LANGUAGE sql AS $_$SELECT $x$\d+$x$ || $1$_$;`,
	`/* commento \ con /* annidato */ e barra */`,
	`-- commento con \! che psql ignora`,
	`COPY public.users (id, note) FROM stdin;`,
	"1\t\\N",
	`\! dati di una cella, non un comando`,
	"2\tO'Brien ; COPY",
	`\.`,
	``,
	`ALTER TABLE ONLY public.users ADD CONSTRAINT users_pkey PRIMARY KEY (id);`,
	``,
	`\unrestrict K1abc`,
	``,
}, "\n")

var guardBad = map[string]string{
	"meta-comando a inizio riga":     "SET x = 1;\n\\! id\n",
	"meta-comando dopo spazi":        "SET x = 1;\n   \\! id\n",
	"meta-comando a metà riga":       "SELECT 1 \\! id\n;\n",
	"meta-comando dopo una stringa":  "SELECT 'x' \\g |id\n",
	"copy da programma":              "\\copy t from program 'id'\n",
	"output su pipe":                 "\\o |id\nSELECT 1;\n",
	"include di file":                "\\i /etc/passwd\n",
	"include relativo":               "\\ir x.sql\n",
	"setenv":                         "\\setenv PAGER id\n",
	"cambio database":                "\\c altro\n",
	"chiave restrict diversa":        "\\restrict A\nSET x=1;\n\\unrestrict B\n",
	"contenuto dopo unrestrict":      "\\restrict A\n\\unrestrict A\nDROP TABLE x;\n",
	"restrict senza chiusura":        "\\restrict A\nSET x=1;\n",
	"copy troncato":                  "COPY public.t (a) FROM stdin;\n1\n",
	"fine copy con coda":             "COPY public.t (a) FROM stdin;\n1\n\\. x\n\\! id\n\\.\n",
	"copy dentro una stringa":        "SELECT '\nCOPY t (a) FROM stdin;\n';\n\\! id\n\\.\n",
	"copy seguito da altra istruz.":  "COPY t TO stdout; SELECT * FROM stdin;\n\\! id\n\\.\n",
	"copy non a inizio istruzione":   "SELECT 1\nCOPY t (a) FROM stdin;\n\\! id\n\\.\n",
	"barra in una stringa":           "SET standard_conforming_strings = off;\nSELECT 'a\\'' \\! id\n",
	"dollar-quote ambiguo":           "SELECT 1$a$ E' $a$ \\! id\n",
	"variabile psql":                 "SELECT :DBNAME;\n",
	"variabile psql quotata":         "SELECT :'VERSION';\n",
	"stringa non chiusa":             "SELECT 'abc\n",
	"byte NUL":                       "SELECT 1;\x00\\! id\n",
	"commento chiuso da CR":          "SELECT 1; -- x\r\\! id\n",
	"riga SQL oltre il limite (2.0)": "SELECT '" + strings.Repeat("a", maxSQLLine) + "';\n",
}

func TestSQLGuardAccetta(t *testing.T) {
	if _, err := ScanSQL(strings.NewReader(guardGood)); err != nil {
		t.Fatalf("dump di pg_dump rifiutato: %v", err)
	}
	// Anche con fine riga CRLF e senza \restrict (pg_dump meno recente).
	crlf := regexp.MustCompile(`(?m)^\\(un)?restrict.*$`).ReplaceAllString(guardGood, "")
	crlf = strings.ReplaceAll(crlf, "\n", "\r\n")
	if _, err := ScanSQL(strings.NewReader(crlf)); err != nil {
		t.Fatalf("dump CRLF rifiutato: %v", err)
	}
	if _, err := ScanSQL(strings.NewReader("SELECT 1::int, arr[1:2] FROM t;\n")); err != nil {
		t.Fatalf("cast e slice rifiutati: %v", err)
	}
	info, err := ScanSQL(strings.NewReader(guardGood))
	if err != nil || info.CreateTables != 1 || !info.Tables["users"] || !info.HasData {
		t.Fatalf("info %+v %v", info, err)
	}
}

func TestSQLGuardRifiuta(t *testing.T) {
	for name, sql := range guardBad {
		t.Run(name, func(t *testing.T) {
			if _, err := ScanSQL(strings.NewReader(sql)); !errors.Is(err, ErrUnsafeSQL) {
				t.Fatalf("errore %v, atteso ErrUnsafeSQL", err)
			}
		})
	}
}

// Lettura a blocchi: righe di dati molto lunghe accettate, numero di riga
// giusto nell'errore anche dopo molte righe.
func TestSQLGuardFileLungo(t *testing.T) {
	ok := "COPY public.t (a) FROM stdin;\n" + strings.Repeat("a", 3<<20) + "\n\\.\n" + guardGood + "\n-- fine senza a capo"
	if _, err := ScanSQL(strings.NewReader(ok)); err != nil {
		t.Fatalf("dump con riga di dati lunga: %v", err)
	}
	bad := strings.Repeat("-- riempitivo\n", 20000) + "SELECT 1 \\! id\n"
	_, err := ScanSQL(strings.NewReader(bad))
	if !errors.Is(err, ErrUnsafeSQL) || !strings.Contains(err.Error(), "riga 20001") {
		t.Fatalf("errore %v, atteso alla riga 20001", err)
	}
}
