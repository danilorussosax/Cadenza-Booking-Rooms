package structureapi

import (
	"reflect"
	"testing"
	"time"
)

// I valori attesi vengono da services/structureImporter.js e dalle funzioni
// di JavaScript della 1.x (eseguite con node).

func TestParseImportCSVComeLa1x(t *testing.T) {
	cases := []struct {
		in   string
		want [][]string
	}{
		{"", nil},
		{bom + "a;b\r\n1;2\r\n", [][]string{{"a", "b"}, {"1", "2"}}},
		{"a,b;c\n1,2;3", [][]string{{"a,b", "c"}, {"1,2", "3"}}},               // ";" vince a parità
		{"a,b,c;d\n1,2,3;4", [][]string{{"a", "b", "c;d"}, {"1", "2", "3;4"}}}, // "," più frequente
		{"a\tb,c\tx\n1\t2", [][]string{{"a", "b,c", "x"}, {"1", "2"}}},
		{"a;b\n\"x;\"\"y\"\"\nz\";2\n ; \n;\n", [][]string{{"a", "b"}, {"x;\"y\"\nz", "2"}}},
		{"a;b\n1;2;", [][]string{{"a", "b"}, {"1", "2", ""}}},
		{"x\"y;z", [][]string{{"xy;z"}}}, // virgoletta aperta: il resto è un campo
	}
	for _, c := range cases {
		if got := parseImportCSV(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseCSV(%q) = %q, atteso %q", c.in, got, c.want)
		}
	}
}

func TestRowsToObjects(t *testing.T) {
	rows := rowsToObjects([][]string{
		{" Edificio ", "AULA", "ignota", "_line"},
		{"A", " ", "x", ""},
		{"B", "1", "", "7"},
	})
	if len(rows) != 2 {
		t.Fatalf("%d righe", len(rows))
	}
	if rows[0].line != 2 || rows[0].get("building") != "A" || rows[0].get("room") != "" || rows[0].get("ignota") != "x" {
		t.Errorf("riga 1: %+v", rows[0])
	}
	// Una colonna "_line" sovrascrive il numero di riga, come nella 1.x.
	if rows[1].line != "7" || rows[1].get("room") != "1" {
		t.Errorf("riga 2: %+v", rows[1])
	}
}

func TestMergeFloors(t *testing.T) {
	cases := []struct {
		raw   string
		csv   []string
		want  string // "" = nessun cambio
		fails bool
	}{
		{`["Terra"]`, []string{"Terra"}, "", false},
		{`["Terra"]`, []string{"Primo", "Primo"}, `["Terra","Primo"]`, false},
		{`["T","T"]`, nil, `["T"]`, false}, // i doppioni esistenti spariscono
		{`[1, 1.0, "1", {"a": 1}, {"a": 1}, null, null]`, []string{"1"}, `[1,"1",{"a":1},{"a":1},null]`, false},
		{`[-0, 0]`, nil, `[0]`, false},
		{`null`, []string{"Terra"}, `["Terra"]`, false},
		{`"ab"`, []string{"a"}, "", false}, // lo spread di una stringa: stessa lunghezza
		{`"ab"`, []string{"c"}, `["a","b","c"]`, false},
		{`"😀"`, nil, `["😀"]`, false}, // length 2 (UTF-16), un solo code point
		{`{"a":1}`, nil, "", true},
		{`3`, nil, "", true},
	}
	for _, c := range cases {
		got, _, err := mergeFloors([]byte(c.raw), c.csv)
		if (err != nil) != c.fails {
			t.Errorf("%s: errore %v", c.raw, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("%s + %q = %s, atteso %s", c.raw, c.csv, got, c.want)
		}
	}
}

func TestImportHelpers(t *testing.T) {
	one := int32(1)
	for _, c := range []struct {
		in   string
		def  *int32
		want any
	}{
		{"", &one, int32(1)}, {"abc", nil, nil}, {"0", &one, int32(1)}, {" 12abc", &one, int32(12)},
		{"1e5", &one, int32(1)}, {"-3", &one, int32(1)}, {"+7", nil, int32(7)},
	} {
		got, err := clampInt(c.in, c.def)
		if err != nil {
			t.Fatal(err)
		}
		var v any
		if got != nil {
			v = *got
		}
		if v != c.want {
			t.Errorf("clampInt(%q) = %v, atteso %v", c.in, v, c.want)
		}
	}
	if _, err := clampInt("99999999999", &one); err == nil {
		t.Error("clampInt fuori da INTEGER senza errore")
	}
	for in, want := range map[string]bool{"": true, "NO": false, " off ": false, "sì": true, "boh": true, "0": false} {
		if got := importParseBool(in); got != want {
			t.Errorf("parseBool(%q) = %v", in, got)
		}
	}
	if got := pickEnum(" Classe ", importRoomTypes, "studio"); got != "classe" {
		t.Errorf("pickEnum = %q", got)
	}
	if got := pickEnum("palestra", importRoomTypes, "studio"); got != "studio" {
		t.Errorf("pickEnum = %q", got)
	}
}

func TestCSVEncodeComeCsvStringify(t *testing.T) {
	got := csvEncode([][]any{{"Dotazione"}, {"a;b"}, {`x"y`}, {""}, {int32(5), "", csvNull{}, "si"}, {"a\nb"}})
	want := bom + "\"Dotazione\"\n\"a;b\"\n\"x\"\"y\"\n\"\"\n5;\"\";;\"si\"\n\"a\nb\"\n"
	if got != want {
		t.Errorf("csvEncode = %q, atteso %q", got, want)
	}
}

func TestStripQuotesEParseInt(t *testing.T) {
	for in, want := range map[string]string{`"a"`: "a", `"`: "", `""`: "", `"a`: "a", `a"`: "a", `""a""`: `"a"`} {
		if got := stripQuotes(in); got != want {
			t.Errorf("stripQuotes(%q) = %q, atteso %q", in, got, want)
		}
	}
	for in, want := range map[string]float64{" 12": 12, "1.9": 1, "1e+21": 1, "-4x": -4, "  7": 7} {
		if got, ok := jsParseIntPrefix(in); !ok || got != want {
			t.Errorf("parseInt(%q) = %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "abc", "true", "[object Object]", "--1"} {
		if _, ok := jsParseIntPrefix(in); ok {
			t.Errorf("parseInt(%q) non è NaN", in)
		}
	}
}

func TestNormalizeIPEISOString(t *testing.T) {
	for in, want := range map[string]string{
		"::ffff:192.168.1.234": "192.168.1.234", "::1": "::1", "127.0.0.1": "127.0.0.1",
		"0:0:0:0:0:0:0:1": "::1", "fe80::1%eth0": "fe80::1%eth0", "x": "x", "": "",
	} {
		if got := normalizeIP(in); got != want {
			t.Errorf("normalizeIp(%q) = %q, atteso %q", in, got, want)
		}
	}
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{time.Date(2026, 2, 1, 10, 0, 0, 123e6, time.UTC), "2026-02-01T10:00:00.123Z"},
		{time.Date(12345, 1, 1, 0, 0, 0, 0, time.UTC), "+012345-01-01T00:00:00.000Z"},
		{time.Date(-50, 1, 1, 0, 0, 0, 0, time.UTC), "-000050-01-01T00:00:00.000Z"},
	} {
		if got := jsISOString(c.t); got != c.want {
			t.Errorf("toISOString = %q, atteso %q", got, c.want)
		}
	}
}
