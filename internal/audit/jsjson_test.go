package audit

import (
	"math"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) Value {
	t.Helper()
	v, err := ParseJSON([]byte(s))
	if err != nil {
		t.Fatalf("ParseJSON(%q): %v", s, err)
	}
	return v
}

func TestNumberToString(t *testing.T) {
	casi := map[float64]string{
		0:                     "0",
		math.Copysign(0, -1):  "0",
		1:                     "1",
		-1.5:                  "-1.5",
		0.1:                   "0.1",
		1e21:                  "1e+21",
		1e20:                  "100000000000000000000",
		123456789012345680000: "123456789012345680000",
		1e-6:                  "0.000001",
		1e-7:                  "1e-7",
		1.5e-7:                "1.5e-7",
		0.000123:              "0.000123",
		2.5e300:               "2.5e+300",
		5e-324:                "5e-324",
		math.MaxFloat64:       "1.7976931348623157e+308",
		9007199254740993:      "9007199254740992",
		100:                   "100",
		1.0000000000000002:    "1.0000000000000002",
	}
	for f, want := range casi {
		if got := NumberToString(f); got != want {
			t.Errorf("NumberToString(%v) = %q, want %q", f, got, want)
		}
	}
}

func TestStringifyComeJavaScript(t *testing.T) {
	casi := []struct{ in, js, stable string }{
		{`{"b":1,"a":2}`, `{"b":1,"a":2}`, `{"a":2,"b":1}`},
		{`{"b":1,"2":0,"10":0,"1":0,"01":0}`, `{"1":0,"2":0,"10":0,"b":1,"01":0}`, `{"01":0,"1":0,"10":0,"2":0,"b":1}`},
		{`{"a":1,"a":2,"b":3}`, `{"a":2,"b":3}`, `{"a":2,"b":3}`},
		{`["<&>", " ", "\u0007", "\/"]`, `["<&>","` + " " + `","\u0007","/"]`, ``},
		{`"😀"`, `"😀"`, ``},
		{`"\ud83d"`, `"\ud83d"`, ``},
		{`"\uDE00\uD83D"`, `"\ude00\ud83d"`, ``},
		{`[1E2, -0, 1e400, 0.1e1, 12345678901234567890]`, `[100,0,null,1,12345678901234567000]`, ``},
		{`{"":1,"😀":2}`, `{"` + "" + `":1,"😀":2}`, `{"😀":2,"` + "" + `":1}`},
		{` {"x" : [ true , false , null ] } `, `{"x":[true,false,null]}`, ``},
	}
	for _, c := range casi {
		v := mustParse(t, c.in)
		if got := Stringify(v); got != c.js {
			t.Errorf("Stringify(%s) = %s, want %s", c.in, got, c.js)
		}
		stable := c.stable
		if stable == "" {
			stable = c.js
		}
		if got := StableStringify(v); got != stable {
			t.Errorf("StableStringify(%s) = %s, want %s", c.in, got, stable)
		}
	}
}

func TestParseJSONRifiuta(t *testing.T) {
	for _, s := range []string{``, `{`, `{"a":}`, `[1,]`, `01`, `1.`, `.5`, `+1`, `"a` + "\x01" + `"`, `{'a':1}`, `NaN`, `[1] x`, `"\x"`, `"\u12"`} {
		if _, err := ParseJSON([]byte(s)); err == nil {
			t.Errorf("ParseJSON(%q) accettato", s)
		}
	}
	// Byte non UTF-8 → U+FFFD, BOM ignorato.
	v := mustParse(t, "\xEF\xBB\xBF\"a\xffb\"")
	if v.Str != "a�b" {
		t.Errorf("byte non validi: %q", v.Str)
	}
}

func TestSanitize(t *testing.T) {
	long := strings.Repeat("x", 999) + "😀" + "coda"
	in := `{"password":"segreta","nested":{"token":"t","a":{"b":{"c":{"d":{"e":1}}}}},` +
		`"lista":[` + strings.Repeat("1,", 60) + `1],"lungo":"` + long + `","__proto__":{"x":1},"n":null}`
	got := Stringify(Sanitize(mustParse(t, in)))
	want := `{"password":"[REDACTED]","nested":{"token":"[REDACTED]","a":{"b":{"c":{"d":"[truncated]"}}}},` +
		`"lista":[` + strings.Repeat("1,", 49) + `1],"lungo":"` + strings.Repeat("x", 999) + `\ud83d…","n":null}`
	if got != want {
		t.Errorf("Sanitize:\n got %s\nwant %s", got, want)
	}
}

func TestSummarizeResponse(t *testing.T) {
	casi := map[string]string{
		`{"room":{"id":7,"name":"A"},"message":"ok","code":"X","deleted":2}`:    `{"entityId":7,"entityKey":"room","message":"ok","code":"X","deleted":2}`,
		`{"user":{"id":null},"booking":{"id":"b1"}}`:                            `{"entityId":"b1","entityKey":"booking"}`,
		`{"code":0,"deleted":"3","message":"` + strings.Repeat("m", 200) + `"}`: `null`,
		`[{"room":{"id":1}}]`:                        `null`,
		`{"room":[1]}`:                               `null`,
		`{"code":{"a":1}}`:                           `{"code":{"a":1}}`,
		`{"success":true}`:                           `null`,
		`{"quota":{"id":3},"template":{"id":4}}`:     `{"entityId":3,"entityKey":"quota"}`,
		`{"institute":{"id":1},"message":"Salvato"}`: `{"entityId":1,"entityKey":"institute","message":"Salvato"}`,
	}
	for in, want := range casi {
		if got := Stringify(SummarizeResponse(mustParse(t, in))); got != want {
			t.Errorf("SummarizeResponse(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestMatch(t *testing.T) {
	casi := []struct {
		method, uri, typ string
		id               int64 // 0 = nessuno
		ok               bool
	}{
		{"POST", "/api/structure/buildings", "building", 0, true},
		{"PUT", "/api/structure/buildings/12?x=1", "building", 12, true},
		{"DELETE", "/api/structure/rooms/3/photo", "room", 3, true},
		{"GET", "/api/structure/rooms/3", "", 0, false},
		{"POST", "/api/admin/audit-log/x", "", 0, false},
		{"PUT", "/api/users/5/role", "user", 5, true},
		{"PUT", "/api/users/me", "", 0, false},
		{"POST", "/api/bookings", "", 0, false},
		{"PUT", "/api/admin/mail-templates/42", "mail_template", 42, true},
		{"PUT", "/api/admin/mail-templates/booking_created", "mail_template", 0, true},
		// Svista della 1.x replicata: equipment-templates corrisponde a equipment.
		{"POST", "/api/structure/equipment-templates/9", "equipment", 0, true},
		{"PATCH", "/api/rules/exceptions/4", "booking_rule", 4, true},
		{"POST", "/api/course-levels", "course_level", 0, true},
		{"POST", "/api/courses-extra", "course", 0, true},
	}
	for _, c := range casi {
		tg, ok := Match(c.method, c.uri)
		if ok != c.ok || tg.Type != c.typ {
			t.Errorf("Match(%s %s) = %+v %v", c.method, c.uri, tg, ok)
			continue
		}
		switch {
		case c.id == 0 && tg.ID != nil:
			t.Errorf("Match(%s %s): id %d inatteso", c.method, c.uri, *tg.ID)
		case c.id != 0 && (tg.ID == nil || *tg.ID != c.id):
			t.Errorf("Match(%s %s): id %v, want %d", c.method, c.uri, tg.ID, c.id)
		}
	}
}

func TestRowHash(t *testing.T) {
	actor, target := int64(1), int64(2)
	ip, ua := "127.0.0.1", "curl/8"
	r := Record{
		ActorID: &actor, Action: "PUT", TargetType: "room", TargetID: &target,
		Path: "/api/structure/rooms/2", StatusCode: 200,
		Payload:  mustParse(t, `{"b":1,"a":"x"}`),
		Response: mustParse(t, `{"entityId":2,"entityKey":"room"}`),
		IP:       &ip, UserAgent: &ua,
	}
	want := `1|PUT|room|2|/api/structure/rooms/2|200|{"a":"x","b":1}|{"entityId":2,"entityKey":"room"}|127.0.0.1|curl/8`
	if got := CanonicalString(r); got != want {
		t.Fatalf("CanonicalString = %s", got)
	}
	// Valore calcolato con computeRowHash di backend/models/AuditLog.js.
	if got := RowHash(r, "abc"); got != "c3ca4dd17472516ca0effd8ee60fe7437800ada78111fe2a5d537f61a2e0b1f8" {
		t.Errorf("RowHash = %s", got)
	}
	if RowHash(r, "") == RowHash(r, "abc") {
		t.Error("prevHash non entra nell'hash")
	}
}
