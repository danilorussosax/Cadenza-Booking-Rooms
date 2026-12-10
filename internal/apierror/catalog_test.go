package apierror

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var langs = []string{"it", "en", "es", "de", "fr"}

// Cap delle allowlist: possono solo ridursi (come MAX_INTERNAL_ONLY nella 1.x).
const (
	maxInternalOnly = 20
	maxBaseline     = 26
)

// moduleRoot risale dalla cartella del test fino al go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod non trovato risalendo dalla cartella del test")
		}
		dir = parent
	}
}

// loadLocales legge errors.code di ogni lingua del frontend.
func loadLocales(t *testing.T) map[string]map[string]any {
	t.Helper()
	dir := filepath.Join(moduleRoot(t), "frontend", "src", "i18n", "locales")
	out := make(map[string]map[string]any, len(langs))
	for _, l := range langs {
		raw, err := os.ReadFile(filepath.Join(dir, l+".json"))
		if err != nil {
			t.Fatalf("lettura locale %s: %v", l, err)
		}
		var doc struct {
			Errors struct {
				Code map[string]any `json:"code"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("locale %s non è JSON valido: %v", l, err)
		}
		if len(doc.Errors.Code) == 0 {
			t.Fatalf("locale %s: errors.code vuoto o assente", l)
		}
		out[l] = doc.Errors.Code
	}
	return out
}

func translatedEverywhere(locales map[string]map[string]any, c Code) bool {
	for _, l := range langs {
		if _, ok := locales[l][string(c)].(string); !ok {
			return false
		}
	}
	return true
}

func TestCatalogoBenFormato(t *testing.T) {
	format := regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*$`)
	if !slices.IsSorted(allCodes) {
		t.Error("allCodes non è in ordine alfabetico")
	}
	seen := map[Code]bool{}
	for _, c := range allCodes {
		if !format.MatchString(string(c)) {
			t.Errorf("%q non è UPPER_SNAKE_CASE", c)
		}
		if seen[c] {
			t.Errorf("%s duplicato", c)
		}
		seen[c] = true
		if !c.Known() {
			t.Errorf("%s non risulta Known()", c)
		}
	}
	if Code("NON_ESISTE").Known() {
		t.Error("un codice fuori catalogo risulta Known()")
	}
	got := Codes()
	got[0] = "MODIFICATO"
	if allCodes[0] == "MODIFICATO" {
		t.Error("Codes() espone la slice interna")
	}
}

// TestCostantiInAllCodes impedisce che una costante Code nuova resti fuori
// da allCodes (e quindi dai controlli sulle traduzioni).
func TestCostantiInAllCodes(t *testing.T) {
	t.Parallel()
	file, err := parser.ParseFile(token.NewFileSet(), "codes.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var consts []Code
	for _, decl := range file.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			if id, ok := vs.Type.(*ast.Ident); !ok || id.Name != "Code" {
				continue
			}
			for _, v := range vs.Values {
				lit := v.(*ast.BasicLit)
				s, _ := strconv.Unquote(lit.Value)
				consts = append(consts, Code(s))
			}
		}
	}
	slices.Sort(consts)
	if !slices.Equal(consts, allCodes) {
		t.Errorf("le costanti Code di codes.go (%d) e allCodes (%d) non coincidono", len(consts), len(allCodes))
	}
}

func TestAllowlistCoerenti(t *testing.T) {
	if n := len(internalOnly); n > maxInternalOnly {
		t.Errorf("internalOnly ha %d codici, massimo %d", n, maxInternalOnly)
	}
	if n := len(untranslatedBaseline); n > maxBaseline {
		t.Errorf("untranslatedBaseline ha %d codici, massimo %d: può solo ridursi", n, maxBaseline)
	}
	for c, reason := range internalOnly {
		if !c.Known() {
			t.Errorf("internalOnly: %s non è nel catalogo", c)
		}
		if len(reason) <= 10 {
			t.Errorf("internalOnly: %s senza un motivo esplicito", c)
		}
	}
	for c, reason := range v2Only {
		if !c.Known() || len(reason) <= 10 {
			t.Errorf("v2Only: %s fuori catalogo o senza motivo", c)
		}
	}
	for _, c := range untranslatedBaseline {
		if !c.Known() {
			t.Errorf("baseline: %s non è nel catalogo", c)
		}
		if _, ok := internalOnly[c]; ok {
			t.Errorf("%s sta sia in internalOnly sia in baseline", c)
		}
	}
}

func TestTraduzioniFrontend(t *testing.T) {
	locales := loadLocales(t)

	t.Run("le 5 lingue hanno le stesse chiavi errors.code", func(t *testing.T) {
		keys := func(m map[string]any) []string {
			out := make([]string, 0, len(m))
			for k := range m {
				out = append(out, k)
			}
			sort.Strings(out)
			return out
		}
		ref := keys(locales["it"])
		for _, l := range langs[1:] {
			if got := keys(locales[l]); !slices.Equal(got, ref) {
				t.Errorf("%s ha chiavi errors.code diverse da it", l)
			}
		}
	})

	t.Run("ogni codice è tradotto o in allowlist", func(t *testing.T) {
		var missing []string
		for _, c := range allCodes {
			_, internal := internalOnly[c]
			if translatedEverywhere(locales, c) || internal || slices.Contains(untranslatedBaseline, c) {
				continue
			}
			missing = append(missing, string(c))
		}
		if len(missing) > 0 {
			t.Errorf("codici senza errors.code.<CODE> in it/en/es/de/fr: %s "+
				"(aggiungi la traduzione o motiva il codice in internalOnly)", strings.Join(missing, ", "))
		}
	})

	t.Run("la baseline non contiene codici ormai tradotti", func(t *testing.T) {
		for _, c := range untranslatedBaseline {
			if translatedEverywhere(locales, c) {
				t.Errorf("%s ora è tradotto: toglilo da untranslatedBaseline", c)
			}
		}
	})

	t.Run("internalOnly non contiene codici tradotti", func(t *testing.T) {
		for c := range internalOnly {
			if translatedEverywhere(locales, c) {
				t.Errorf("%s è tradotto: toglilo da internalOnly", c)
			}
		}
	})
}

// Pattern dei codici letterali nel backend Node. I primi tre sono quelli di
// backend/tests/helpers/scanErrorCodes.js, gli altri coprono le forme che lo
// scanner Node non vede.
const (
	codeRe  = `[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)*`
	snakeRe = `[A-Z][A-Z0-9]*_[A-Z0-9_]+` // almeno un "_", per i ternari
	argRe   = "(?:`[^`]*`|'[^']*'|\"[^\"]*\"|[^,]+)"
)

var (
	nodePatterns = []*regexp.Regexp{
		// scanErrorCodes.js: code: 'X' / .code = 'X'
		regexp.MustCompile(`\bcode\s*[:=]\s*'(` + codeRe + `)'`),
		// scanErrorCodes.js: domainError('X', …)
		regexp.MustCompile(`\bdomainError\(\s*'(` + codeRe + `)'`),
		// scanErrorCodes.js: fail(msg, 'X')
		regexp.MustCompile(`\bfail\(\s*` + argRe + `,\s*'(` + codeRe + `)'`),
		// cond ? 'X_Y' : 'Z_W' (middleware/auth.js, services/authSecurity.js)
		regexp.MustCompile(`\?\s*'(` + snakeRe + `)'\s*:\s*'(` + snakeRe + `)'`),
		// error(401, 'X', …) (services/authSecurity.js)
		regexp.MustCompile(`\berror\(\s*\d{3}\s*,\s*'(` + codeRe + `)'`),
		// new ValidationError(msg, 'X') / new RecurrenceError(msg, 'X')
		regexp.MustCompile(`\bnew\s+\w*Error\(\s*` + argRe + `,\s*'(` + codeRe + `)'`),
		// push(msg, 'X') (services/bookingValidator.js)
		regexp.MustCompile(`\bpush\(\s*` + argRe + `,\s*'(` + codeRe + `)'`),
		// 'X', 409) : codice seguito dallo stato HTTP (fail con template annidati)
		regexp.MustCompile(`'(` + codeRe + `)'\s*,\s*[45]\d\d\s*[,)]`),
	}
	// Tabelle di mappatura: const SCOPE_TO_CODE = { global: 'X', … }
	codeTableRe = regexp.MustCompile(`\bconst\s+[A-Z_]*CODES?\b[A-Z_]*\s*=\s*(?:Object\.freeze\()?\{([^}]*)\}`)
	tableValRe  = regexp.MustCompile(`:\s*'(` + codeRe + `)'`)
	// Stesse cartelle saltate da scanErrorCodes.js.
	nodeSkipDirs = map[string]bool{
		"node_modules": true, "tests": true, "data": true, "coverage": true,
		"scripts": true, "seeders": true, "migrations": true,
	}
)

// scanNodeCodes estrae i codici letterali dal codice di produzione Node.
func scanNodeCodes(t *testing.T, backend string) map[Code][]string {
	t.Helper()
	found := map[Code][]string{}
	add := func(c, file string) {
		if c != "" && !slices.Contains(found[Code(c)], file) {
			found[Code(c)] = append(found[Code(c)], file)
		}
	}
	err := filepath.WalkDir(backend, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if nodeSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".js") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(raw)
		rel, _ := filepath.Rel(backend, path)
		for _, re := range nodePatterns {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				for _, g := range m[1:] {
					add(g, rel)
				}
			}
		}
		for _, m := range codeTableRe.FindAllStringSubmatch(text, -1) {
			for _, v := range tableValRe.FindAllStringSubmatch(m[1], -1) {
				add(v[1], rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scansione di %s: %v", backend, err)
	}
	return found
}

// TestParitaConNode verifica che il catalogo Go coincida con i codici del
// backend Node finché la 1.x vive nel repository.
func TestParitaConNode(t *testing.T) {
	backend := filepath.Join(moduleRoot(t), "backend")
	if _, err := os.Stat(filepath.Join(backend, "app.js")); errors.Is(err, fs.ErrNotExist) {
		t.Skip("backend Node assente: niente confronto con la 1.x")
	}
	found := scanNodeCodes(t, backend)
	// Sanity: lo scanner vede almeno quanto vede quello Node.
	if _, ok := found[CodeBookingConflict]; !ok || len(found) < 200 {
		t.Fatalf("scanner rotto: %d codici trovati", len(found))
	}

	var missing []string
	for c, files := range found {
		if !c.Known() {
			missing = append(missing, string(c)+" ("+strings.Join(files, ", ")+")")
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("codici emessi dal backend Node assenti dal catalogo Go: %s", strings.Join(missing, "; "))
	}

	for _, c := range allCodes {
		_, inNode := found[c]
		_, internal := internalOnly[c]
		_, onlyV2 := v2Only[c]
		if !inNode && !internal && !onlyV2 {
			t.Errorf("%s è nel catalogo ma il backend Node non lo emette: refuso, o va in v2Only", c)
		}
	}
}
