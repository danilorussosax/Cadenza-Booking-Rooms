package authapi

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// nodeShape sono chiavi e tipi delle risposte reali della 1.x, catturati dal
// server E2E Node (testdata/node_user_shape.json).
type nodeShape struct {
	LoginKeys []string    `json:"loginKeys"`
	LoginUser [][2]string `json:"loginUser"`
	MeKeys    []string    `json:"meKeys"`
	MeUser    [][2]string `json:"meUser"`
	MeCourse  [][2]string `json:"meCourse"`
}

func loadNodeShape(t *testing.T) nodeShape {
	t.Helper()
	data, err := os.ReadFile("testdata/node_user_shape.json")
	if err != nil {
		t.Fatal(err)
	}
	var s nodeShape
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func keysOf(shape [][2]string) []string {
	out := make([]string, len(shape))
	for i, kv := range shape {
		out[i] = kv[0]
	}
	return out
}

// orderedKeys restituisce le chiavi di primo livello di un oggetto JSON
// nell'ordine in cui compaiono.
func orderedKeys(t *testing.T, data []byte) []string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		t.Fatalf("non è un oggetto JSON: %s", data)
	}
	var keys []string
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// jsTypes restituisce chiave e tipo JavaScript (typeof, con null e array).
func jsTypes(t *testing.T, data []byte) [][2]string {
	t.Helper()
	keys := orderedKeys(t, data)
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	out := make([][2]string, len(keys))
	for i, k := range keys {
		typ := ""
		switch kindOf(m[k]) {
		case kindNull:
			typ = "null"
		case kindString:
			typ = "string"
		case kindNumber:
			typ = "number"
		case kindBool:
			typ = "boolean"
		case kindObject:
			typ = "object"
			if bytes.HasPrefix(bytes.TrimSpace(m[k]), []byte("[")) {
				typ = "array"
			}
		}
		out[i] = [2]string{k, typ}
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// fullUser è una riga con TUTTE le colonne valorizzate, segreti compresi.
func fullUser() tenantdb.User {
	ts := time.Date(2026, 12, 10, 8, 13, 47, 92_345_678, time.UTC)
	day := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	return tenantdb.User{
		ID: 7, Email: "a@test.local", PasswordHash: ptr("$2a$04$segreto"),
		FirstName: "Anna", LastName: "Bianchi",
		Role: tenantdb.EnumUsersRoleStudente, Status: tenantdb.EnumUsersStatusApproved,
		Matricola: ptr("M1"), CourseId: ptr(int32(3)), GoogleId: ptr("g"), MicrosoftId: ptr("m"),
		M365Groups: []byte(`[ "docenti" ]`), IsActive: ptr(true),
		EmailNotifications: ptr(true), NotifyOnConfirmation: ptr(false), NotifyOnReminder: ptr(true),
		NotifyOnCancellation: ptr(true), NotifyOnAnnouncements: ptr(true),
		EmailBouncedAt: &ts, EmailBouncedReason: ptr("550"), ProfilePhotoUrl: ptr("/storage/x.png"),
		IcalTokenHash: ptr("abc"), LastLogin: &ts, FailedLoginAttempts: 2, LockedUntil: &ts,
		TokenVersion: 4, TwoFaEnabled: true,
		TwoFaChallenge:       []byte(`{"hash":"segreto"}`),
		TwoFaSecretEncrypted: ptr("segreto"),
		TwoFaRecoveryCodes:   []byte(`["segreto"]`),
		TwoFaActivatedAt:     &ts,
		BotBindingChallenge:  []byte(`{"tokenHash":"segreto"}`),
		ExternalSource:       ptr("isidata"), ExternalId: ptr("X1"), ExternalStatusNote: ptr("n"),
		LastExternalSyncAt: &ts, ContractType: ptr("titolare"),
		MonteOreAnnualHoursOverride: ptr(60.5), MonteOreBypassDayConstraint: true,
		MonteOreOverrideReason: ptr("r"), MonteOreOverrideSetAt: &ts, MonteOreOverrideSetBy: ptr(int32(1)),
		MonteOreSubmissionAllowedUntil: &day,
		CreatedAt:                      ts, UpdatedAt: ts, DeletedAt: nil,
	}
}

// L'ordine delle chiavi è quello di toSafeJSON nella 1.x, e i segreti non ci
// sono anche quando le colonne sono valorizzate.
func TestSafeUserCampiEOrdineComeLa1x(t *testing.T) {
	shape := loadNodeShape(t)
	data, err := json.Marshal(NewSafeUser(fullUser()))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := orderedKeys(t, data), keysOf(shape.LoginUser); !reflect.DeepEqual(got, want) {
		t.Errorf("chiavi:\n got  %v\n want %v", got, want)
	}
	for _, secret := range []string{"passwordHash", "twoFaSecretEncrypted", "twoFaChallenge", "twoFaRecoveryCodes", "botBindingChallenge"} {
		if bytes.Contains(data, []byte(`"`+secret+`"`)) {
			t.Errorf("segreto %q esposto", secret)
		}
	}
	if bytes.Contains(data, []byte("segreto")) {
		t.Errorf("valore segreto esposto: %s", data)
	}
	var m map[string]any
	_ = json.Unmarshal(data, &m)
	checks := map[string]any{
		"lastLogin":                      "2026-12-10T08:13:47.092Z",
		"monteOreSubmissionAllowedUntil": "2027-01-31",
		"monteOreAnnualHoursOverride":    60.5,
		"courseId":                       3.0,
		"tokenVersion":                   4.0,
		"deletedAt":                      nil,
	}
	for k, want := range checks {
		if !reflect.DeepEqual(m[k], want) {
			t.Errorf("%s = %#v, atteso %#v", k, m[k], want)
		}
	}
	if !bytes.Contains(data, []byte(`"m365Groups":["docenti"]`)) {
		t.Errorf("m365Groups non compatto: %s", data)
	}
}

func TestSafeUserNullERipieghi(t *testing.T) {
	u := tenantdb.User{ID: 1, Email: "x@y.z", Role: "studente", Status: "pending"}
	data, err := json.Marshal(NewSafeUser(u))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"matricola":null`, `"courseId":null`, `"isActive":null`, `"m365Groups":[]`, `"lastLogin":null`, `"monteOreSubmissionAllowedUntil":null`} {
		if !bytes.Contains(data, []byte(want)) {
			t.Errorf("manca %s in %s", want, data)
		}
	}
}

// GET /me: "course" in fondo all'utente; nel corso "levels" viene per primo.
func TestSafeUserWithCourseComeLa1x(t *testing.T) {
	shape := loadNodeShape(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	c := NewCourseJSON(tenantdb.Course{ID: 3, Code: "PIA", Name: "Pianoforte", IsActive: ptr(true), CreatedAt: ts, UpdatedAt: ts})
	data, err := json.Marshal(SafeUserWithCourse{SafeUser: NewSafeUser(fullUser()), Course: &c})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := orderedKeys(t, data), keysOf(shape.MeUser); !reflect.DeepEqual(got, want) {
		t.Errorf("chiavi:\n got  %v\n want %v", got, want)
	}
	cdata, _ := json.Marshal(c)
	if got, want := jsTypes(t, cdata), shape.MeCourse; !reflect.DeepEqual(got, want) {
		t.Errorf("corso:\n got  %v\n want %v", got, want)
	}
	nullCourse, _ := json.Marshal(SafeUserWithCourse{SafeUser: NewSafeUser(fullUser())})
	if !bytes.HasSuffix(nullCourse, []byte(`,"course":null}`)) {
		t.Errorf("course assente deve essere null: %s", nullCourse)
	}
}

// Il getter di Course.levels: vuoto o JSON rotto → default; altrimenti il valore.
func TestCourseLevelsGetter(t *testing.T) {
	cases := []struct {
		raw  *string
		want string
	}{
		{nil, `["triennio","biennio"]`},
		{ptr(""), `["triennio","biennio"]`},
		{ptr("non json"), `["triennio","biennio"]`},
		{ptr(`["master"]`), `["master"]`},
		{ptr(`[]`), `[]`},
	}
	for _, c := range cases {
		if got := string(courseLevels(c.raw)); got != c.want {
			t.Errorf("courseLevels(%v) = %s, atteso %s", c.raw, got, c.want)
		}
	}
}

// buildCodeEmail e maskEmail coincidono con la 1.x: output generato
// eseguendo le funzioni di backend/services/twoFaFlow.js e twoFa.js.
func TestCodeEmailEMaskComeLa1x(t *testing.T) {
	data, err := os.ReadFile("testdata/node_2fa_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Emails []struct {
			Issuer, FirstName, Purpose, Code, Subject, HTML string
			Expires                                         int
		}
		Masks []struct{ Email, Masked string }
	}
	if err := json.Unmarshal(data, &golden); err != nil {
		t.Fatal(err)
	}
	for _, e := range golden.Emails {
		subject, html := buildCodeEmail(e.Issuer, e.FirstName, e.Purpose, e.Code, e.Expires)
		if subject != e.Subject {
			t.Errorf("subject = %q, atteso %q", subject, e.Subject)
		}
		if html != e.HTML {
			t.Errorf("html diverso dalla 1.x per %q:\n got  %q\n want %q", e.FirstName, html, e.HTML)
		}
	}
	for _, m := range golden.Masks {
		if got := maskEmail(m.Email); got != m.Masked {
			t.Errorf("maskEmail(%q) = %q, atteso %q", m.Email, got, m.Masked)
		}
	}
}

func TestNewChallenge(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 123_456_789, time.UTC)
	code, record, err := newChallenge(CryptoRandom{}, now, 10*time.Minute, "login")
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		t.Errorf("codice %q non di 6 cifre", code)
	}
	if got := orderedKeys(t, record); !reflect.DeepEqual(got, []string{"hash", "expiresAt", "attempts", "purpose"}) {
		t.Errorf("chiavi della sfida = %v", got)
	}
	var c challengeRecord
	_ = json.Unmarshal(record, &c)
	if c.ExpiresAt != "2026-12-10T08:10:00.123Z" || c.Attempts != 0 || c.Purpose != "login" {
		t.Errorf("sfida = %+v", c)
	}
	if strings.Contains(string(record), code) {
		t.Error("il codice in chiaro non deve finire nella sfida")
	}
}

func TestJSTrimEJSString(t *testing.T) {
	if got := jsTrim("\ufeff\u00a0 ciao\u3000\n"); got != "ciao" {
		t.Errorf("jsTrim = %q", got)
	}
	// U+0085 non è uno spazio per JavaScript.
	if got := jsTrim("\u0085x"); got != "\u0085x" {
		t.Errorf("jsTrim(NEL) = %q", got)
	}
	cases := map[string]string{`"a"`: "a", `12`: "12", `1.50`: "1.5", `1e21`: "1e+21", `true`: "true", `-0`: "0", `1e-7`: "1e-7"}
	for raw, want := range cases {
		if got, ok := jsString(json.RawMessage(raw)); !ok || got != want {
			t.Errorf("jsString(%s) = %q,%v, atteso %q", raw, got, ok, want)
		}
	}
	if _, ok := jsString(json.RawMessage(`{"a":1}`)); ok {
		t.Error("un oggetto non è uno scalare")
	}
}

// I validatori di PATCH /me: stessa lista details della 1.x per lo stesso
// corpo (risposta catturata dal server E2E Node).
func TestParseProfilePatchDetailsComeLa1x(t *testing.T) {
	var body map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"firstName":"  ","courseId":"x","emailNotifications":"maybe","matricola":"m"}`), &body)
	_, errs := parseProfilePatch(body)
	got, _ := json.Marshal(errs)
	want := `[{"type":"field","value":"x","msg":"Invalid value","path":"courseId","location":"body"},{"type":"field","value":"","msg":"Invalid value","path":"firstName","location":"body"},{"type":"field","value":"maybe","msg":"Invalid value","path":"emailNotifications","location":"body"}]`
	if string(got) != want {
		t.Errorf("details:\n got  %s\n want %s", got, want)
	}
}

func TestParseProfilePatch(t *testing.T) {
	parse := func(s string) (profilePatch, []validationError) {
		var body map[string]json.RawMessage
		if err := json.Unmarshal([]byte(s), &body); err != nil {
			t.Fatal(err)
		}
		return parseProfilePatch(body)
	}
	p, errs := parse(`{"matricola":"  M9 ","courseId":"007","firstName":" Ugo ","emailNotifications":"false","notifyOnReminder":false,"notifyOnConfirmation":1}`)
	if len(errs) != 0 {
		t.Fatalf("errori inattesi: %+v", errs)
	}
	if !p.matricolaSet || p.matricola != "M9" || !p.courseSet || p.courseID != 7 || !p.courseTruthy || p.firstName != "Ugo" {
		t.Errorf("patch = %+v", p)
	}
	// Solo i booleani JSON veri si applicano (typeof === 'boolean').
	if !reflect.DeepEqual(p.bools, map[string]bool{"notifyOnReminder": false}) {
		t.Errorf("bools = %v", p.bools)
	}

	p, errs = parse(`{"matricola":null,"courseId":null,"firstName":null}`)
	if len(errs) != 0 || !p.matricolaSet || p.matricola != "" || !p.courseSet || !p.courseNull || p.firstName != "" {
		t.Errorf("null: %+v %+v", p, errs)
	}

	p, _ = parse(`{"courseId":0}`)
	if p.courseTruthy {
		t.Error("courseId 0 (numero) è falso in JavaScript")
	}
	p, _ = parse(`{"courseId":"0"}`)
	if !p.courseTruthy {
		t.Error(`courseId "0" (stringa) è vero in JavaScript`)
	}

	for _, body := range []string{`{"courseId":1.5}`, `{"courseId":true}`, `{"courseId":""}`, `{"courseId":[1]}`, `{"lastName":""}`, `{"notifyOnCancellation":"yes"}`, `{"matricola":{"a":1}}`, `{"firstName":["a"]}`} {
		if _, errs := parse(body); len(errs) != 1 {
			t.Errorf("%s: errori = %+v, atteso 1", body, errs)
		}
	}
}
