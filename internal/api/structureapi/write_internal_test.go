package structureapi

import (
	"encoding/json"
	"math"
	"testing"
)

func TestValidateCidrComeIpaddr(t *testing.T) {
	casi := []struct {
		in, want string
		ok       bool
	}{
		{"10.0.0.0/8", "10.0.0.0/8", true},
		{" 192.168.001.0/24 ", "192.168.1.0/24", true},
		{"0xC0A80001/32", "192.168.0.1/32", true},
		{"10.1/16", "10.0.0.1/16", true},
		{"1.2.3/24", "1.2.0.3/24", true},
		{"010.0.0.1/8", "8.0.0.1/8", true},
		{"2001:DB8::/32", "2001:db8:0:0:0:0:0:0/32", true},
		{"::ffff:10.1.2.3/128", "0:0:0:0:0:ffff:a01:203/128", true},
		{"::10.1.2.3/96", "0:0:0:0:0:ffff:a01:203/96", true},
		{"fe80::1%eth0/64", "fe80:0:0:0:0:0:0:1%eth0/64", true},
		{"::/0", "0:0:0:0:0:0:0:0/0", true},
		{"1:2:3:4:5:6:7:8/64", "1:2:3:4:5:6:7:8/64", true},
		{"192.168.1.300/24", "", false},
		{"10.0.0.0/33", "", false},
		{"::1/129", "", false},
		{"09.0.0.1/8", "", false},
		{"1::2::3/64", "", false},
		{"1:2:3:4:5:6:7/64", "", false},
		{"12345::/16", "", false},
		{"abc/8", "", false},
	}
	for _, c := range casi {
		got, msg := validateCidr(c.in, true)
		if c.ok && (msg != "" || got != c.want) {
			t.Errorf("%q: %q %q, atteso %q", c.in, got, msg, c.want)
		}
		if !c.ok && msg != "ipaddr: the address has neither IPv6 nor IPv4 CIDR format" {
			t.Errorf("%q: atteso il rifiuto di ipaddr.js, avuto %q %q", c.in, got, msg)
		}
	}
	if _, msg := validateCidr("10.0.0.0", true); msg != `Formato CIDR non valido (atteso "ip/prefisso")` {
		t.Errorf("senza barra: %q", msg)
	}
	if _, msg := validateCidr("", false); msg != `Formato CIDR non valido (atteso "ip/prefisso")` {
		t.Errorf("non stringa: %q", msg)
	}
}

func TestJSONStringifyComeJavaScript(t *testing.T) {
	casi := map[string]string{
		`[ "a" , 1.50, 1e2, -0, 1e21, 0.0000001, 0.00001 ]`: `["a",1.5,100,0,1e+21,1e-7,0.00001]`,
		`{"b":1,"a":{"c":[true,null]},"b":2}`:               `{"b":2,"a":{"c":[true,null]}}`,
		`"é\/<>& \u0001\n"`:                                 "\"é/<>& \\u0001\\n\"",
	}
	for in, want := range casi {
		got, err := jsonStringify(json.RawMessage(in))
		if err != nil || string(got) != want {
			t.Errorf("%s: %s %v, atteso %s", in, got, err, want)
		}
	}
}

func TestNumberJavaScript(t *testing.T) {
	casi := map[string]float64{
		`""`: 0, `" 12 "`: 12, `"0x10"`: 16, `"1e3"`: 1000, `true`: 1, `null`: 0,
		`[]`: 0, `[7]`: 7, `["8"]`: 8,
	}
	for in, want := range casi {
		if got := jsNumber(json.RawMessage(in)); got != want {
			t.Errorf("Number(%s) = %v, atteso %v", in, got, want)
		}
	}
	for _, in := range []string{`"abc"`, `{}`, `[1,2]`, `"1,5"`} {
		if got := jsNumber(json.RawMessage(in)); !math.IsNaN(got) {
			t.Errorf("Number(%s) = %v, atteso NaN", in, got)
		}
	}
}

func TestBulkIDs(t *testing.T) {
	ids, err := bulkIDs(body{"ids": json.RawMessage(`["2", 0, "x", null, 3.5, 4, 99999999999]`)})
	if err != nil || len(ids) != 2 || ids[0] != 2 || ids[1] != 4 {
		t.Errorf("ids %v %v", ids, err)
	}
	for _, raw := range []string{`[0, "x", null]`, `"1,2"`, `[]`} {
		if _, err := bulkIDs(body{"ids": json.RawMessage(raw)}); err != errNoIDs {
			t.Errorf("%s: atteso 'Nessun id fornito', avuto %v", raw, err)
		}
	}
	// Solo id non interi: la 1.x prosegue e non trova nulla.
	if ids, err := bulkIDs(body{"ids": json.RawMessage(`[1.5]`)}); err != nil || len(ids) != 0 {
		t.Errorf("[1.5]: %v %v", ids, err)
	}
}

func TestPgBoolELogoExt(t *testing.T) {
	for in, want := range map[string]bool{"t": true, " YES ": true, "on": true, "1": true, "fal": false, "of": false, "n": false, "0": false} {
		if got, ok := pgBool(in); !ok || got != want {
			t.Errorf("pgBool(%q) = %v %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "o", "forse", "2"} {
		if _, ok := pgBool(in); ok {
			t.Errorf("pgBool(%q) accettato", in)
		}
	}
	for in, want := range map[string]string{"Logo.PNG": ".png", "logo": ".png", ".svg": ".png", "a.b.JPG": ".jpg", "file.": "."} {
		if got := logoExt(in); got != want {
			t.Errorf("logoExt(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestCourseLevelsSetter(t *testing.T) {
	casi := map[string]string{
		`[" biennio ", "", 3, "master"]`: `["biennio","master"]`,
		`"[\"a\", \" b \"]"`:             `["a","b"]`,
		`"non json"`:                     `[]`,
		`null`:                           `[]`,
		`5`:                              `[]`,
	}
	for in, want := range casi {
		got, err := courseLevelsValue(json.RawMessage(in))
		if err != nil || got != want {
			t.Errorf("%s: %s %v, atteso %s", in, got, err, want)
		}
	}
	if _, err := courseLevelsValue(json.RawMessage(`"\"triennio\""`)); err == nil {
		t.Error("stringa JSON non array: atteso errore (TypeError della 1.x)")
	}
}
