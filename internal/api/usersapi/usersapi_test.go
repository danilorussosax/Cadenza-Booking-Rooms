package usersapi

import (
	"encoding/json"
	"net/url"
	"os"
	"reflect"
	"testing"
)

// TestIsEmailComeValidator confronta isEmail con validator.isEmail della 1.x
// (validator.js): testdata/isemail_golden.json è l'esito di Node sugli
// stessi indirizzi.
func TestIsEmailComeValidator(t *testing.T) {
	data, err := os.ReadFile("testdata/isemail_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][2]any
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		email, want := c[0].(string), c[1].(bool)
		if got := isEmail(email); got != want {
			t.Errorf("isEmail(%q) = %v, validator.js %v", email, got, want)
		}
	}
}

func TestParsePagination(t *testing.T) {
	for _, c := range []struct {
		query         string
		limit, offset int
	}{
		{"", 100, 0},
		{"limit=2&offset=1", 2, 1},
		{"limit=abc&offset=-3", 100, 0},
		{"limit=0", 100, 0},
		{"limit=-5", 100, 0},
		{"limit=0.5", 100, 0},
		{"limit=1000&offset=5", 500, 5},
		{"limit=2.9&offset=1.7", 2, 1},
		{"limit=%2010abc&offset=%20%2B12x", 10, 12},
		{"limit=Infinity", 500, 0},
		{"limit=1e2", 100, 0},
		{"limit=3&limit=4", 100, 0},
		{"offset=5&offset=6", 100, 5},
		{"offset=999999999", 100, 100000},
	} {
		q, _ := url.ParseQuery(c.query)
		l, o := parsePagination(q)
		if l != c.limit || o != c.offset {
			t.Errorf("%q: limit %d offset %d, attesi %d %d", c.query, l, o, c.limit, c.offset)
		}
	}
}

func TestPasswordOK(t *testing.T) {
	for pw, want := range map[string]bool{
		"Password123":      true,
		"Password1!":       true,
		"password123":      false,
		"PASSWORDXYZ":      false,
		"Pass1":            false,
		"Passwörd12":       true,
		"Password12\n":     false,
		"Pässwörd\u2028x1": false,
		"ÀÈÌÒÙàèìòù1":      false, // maiuscole non ASCII: [A-Z] della 1.x non le prende
	} {
		if got := passwordOK(pw); got != want {
			t.Errorf("passwordOK(%q) = %v, atteso %v", pw, got, want)
		}
	}
}

func TestParseCSVText(t *testing.T) {
	got := parseCSVText("a;b;c\r\n\"x;y\";\"q\"\"z\";w\"v\n1,2;3\n\"multi\nriga\";;")
	want := [][]string{{"a", "b", "c"}, {"x;y", `q"z`, `w"v`}, {"1,2", "3"}, {"multi\nriga", "", ""}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseCSVText = %q, atteso %q", got, want)
	}
	// Separatore ",": nella prima riga le virgole sono di più.
	if got := parseCSVText("a,b;c\n1,2"); !reflect.DeepEqual(got, [][]string{{"a", "b;c"}, {"1", "2"}}) {
		t.Errorf("separatore: %q", got)
	}
}

func TestNormalizeHeaderEMappa(t *testing.T) {
	for in, want := range map[string]string{
		"E-MAIL": "email", "Matrícola": "matricola", " Codice Corso ": "codicecorso", "Città": "citta", "Ruolo/Qualifica": "ruoloqualifica",
	} {
		if got := normalizeHeader(in); got != want {
			t.Errorf("normalizeHeader(%q) = %q, atteso %q", in, got, want)
		}
	}
	m := buildHeaderMap([]string{"Tipo", "Ruolo", "Stato", "Attivo", "Mail", "Email"})
	want := map[string]string{"role": "Ruolo", "userStatus": "Stato", "isActive": "Attivo", "email": "Email"}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("buildHeaderMap = %v, atteso %v", m, want)
	}
}

func TestDecodeImportText(t *testing.T) {
	if got := decodeImportText([]byte("\xef\xbb\xbfciao")); got != "ciao" {
		t.Errorf("BOM: %q", got)
	}
	if got := decodeImportText([]byte("perch\xe8")); got != "perchè" {
		t.Errorf("Latin-1: %q", got)
	}
	if got := decodeImportText([]byte("perchè")); got != "perchè" {
		t.Errorf("UTF-8: %q", got)
	}
}

func TestJSConversions(t *testing.T) {
	for in, want := range map[string]float64{"12abc": 12, "  -7.5e1x": -75, ".5": 0.5, "1e": 1, "+3": 3} {
		if got, ok := jsParseFloat(in); !ok || got != want {
			t.Errorf("parseFloat(%q) = %v %v, atteso %v", in, got, ok, want)
		}
	}
	if _, ok := jsParseFloat("abc"); ok {
		t.Error("parseFloat(abc) dovrebbe essere NaN")
	}
	for in, want := range map[string]float64{"6abc": 6, " 12": 12, "-3.9": -3, "1e5": 1} {
		if got, ok := jsParseInt(in); !ok || got != want {
			t.Errorf("parseInt(%q) = %v %v, atteso %v", in, got, ok, want)
		}
	}
	for raw, want := range map[string]string{`null`: "null", `[1,null,"a",[2,3]]`: "1,,a,2,3", `{"a":1}`: "[object Object]", `1.5`: "1.5", `true`: "true"} {
		if got := jsToString(json.RawMessage(raw)); got != want {
			t.Errorf("String(%s) = %q, atteso %q", raw, got, want)
		}
	}
}
