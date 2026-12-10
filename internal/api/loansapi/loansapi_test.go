package loansapi

import (
	"bytes"
	"reflect"
	"regexp"
	"strconv"
	"testing"
	"time"
)

func TestParseCSV(t *testing.T) {
	got := parseCSV("\ufeffa;b;c\r\n\"x;y\";\"q\"\"z\";w\n;;\n\"multi\nriga\";2")
	want := [][]string{{"a", "b", "c"}, {"x;y", `q"z`, "w"}, {"multi\nriga", "2"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseCSV = %q, atteso %q", got, want)
	}
	if got := parseCSV("a,b;c\n1;2"); !reflect.DeepEqual(got, [][]string{{"a,b", "c"}, {"1", "2"}}) {
		t.Errorf("a parità vince il punto e virgola: %q", got)
	}
	if got := parseCSV("a,b,c;d\n1,2"); !reflect.DeepEqual(got, [][]string{{"a", "b", "c;d"}, {"1", "2"}}) {
		t.Errorf("separatore virgola: %q", got)
	}
	if got := parseCSV("a\tb\n1\t2"); !reflect.DeepEqual(got, [][]string{{"a", "b"}, {"1", "2"}}) {
		t.Errorf("separatore tab: %q", got)
	}
}

func TestJSParse(t *testing.T) {
	for in, want := range map[string]float64{"12abc": 12, " 3.9x": 3.9, "-5": -5, "1e3": 1000, ".5": 0.5} {
		if got, ok := jsParseFloat(in); !ok || got != want {
			t.Errorf("parseFloat(%q) = %v %v", in, got, ok)
		}
	}
	if _, ok := jsParseFloat("abc"); ok {
		t.Error("parseFloat(abc)")
	}
	for in, want := range map[string]int64{"5abc": 5, "  -3": -3, "+7": 7, "08": 8} {
		if got, ok := jsParseInt(in); !ok || got != want {
			t.Errorf("parseInt(%q) = %v %v", in, got, ok)
		}
	}
	if _, ok := jsParseInt("x1"); ok {
		t.Error("parseInt(x1)")
	}
}

// TestSimplePDF: un PDF ben formato (xref coerente) anche su più pagine.
func TestSimplePDF(t *testing.T) {
	approver := PersonInfo{FirstName: "Admin", LastName: "E2E"}
	returned := time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	doc := LoanDocument{
		Kind: "return", LoanID: 42, Status: "returned",
		FromDate: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), ToDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		ReturnedAt: &returned, Notes: string(bytes.Repeat([]byte("Nota (lunga) con à è ì ò ù — e \\ barre. "), 120)),
		Instrument: InstrumentInfo{Name: "Violino", Code: "VL-01", Family: "archi", Brand: "Yamaha", Condition: "buono"},
		User:       PersonInfo{FirstName: "Stud", LastName: "Ente", Matricola: "STU001", Email: "s@test.local"},
		Approver:   &approver, Institute: &InstituteInfo{Name: "Conservatorio", City: "Monopoli"},
		GeneratedAt: returned, Location: time.UTC,
	}
	var buf bytes.Buffer
	if err := (SimplePDF{}).RenderLoanPDF(&buf, doc); err != nil {
		t.Fatal(err)
	}
	pdf := buf.Bytes()
	for _, want := range []string{"Modulo di restituzione strumento", "RESTITUENTE", "FIRMA RESTITUENTE", "RESTITUITO IL",
		"01/12/2026 · 15:00", "Nota (lunga) con à", `\ barre`, "© 2026 Conservatorio"} {
		if !bytes.Contains(pdf, []byte(pdfString(want))) {
			t.Errorf("manca %q", want)
		}
	}
	if n := bytes.Count(pdf, []byte("/Type /Page ")); n < 2 {
		t.Errorf("pagine: %d, attese almeno 2", n)
	}
	// Ogni voce della xref punta all'inizio del suo oggetto.
	m := regexp.MustCompile(`startxref\n(\d+)\n`).FindSubmatch(pdf)
	if m == nil {
		t.Fatal("startxref mancante")
	}
	off, _ := strconv.Atoi(string(m[1]))
	entries := regexp.MustCompile(`(\d{10}) 00000 n `).FindAllSubmatch(pdf[off:], -1)
	for i, e := range entries {
		pos, _ := strconv.Atoi(string(e[1]))
		if want := strconv.Itoa(i+1) + " 0 obj"; !bytes.HasPrefix(pdf[pos:], []byte(want)) {
			t.Errorf("xref %d: all'offset %d non c'è %q", i+1, pos, want)
		}
	}
}
