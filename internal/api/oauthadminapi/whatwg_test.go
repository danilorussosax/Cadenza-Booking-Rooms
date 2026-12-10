package oauthadminapi

import (
	"encoding/json"
	"testing"
)

// I valori attesi sono quelli di new URL(s) in Node 22.
func TestParseWHATWG(t *testing.T) {
	cases := []struct {
		in     string
		scheme string
		ok     bool
	}{
		{"https://aule.test/cb", "https", true},
		{"HTTP://Aule.Test:8080/cb?x#y", "http", true},
		{"http:aule.test/cb", "http", true},
		{`http:\\aule.test\cb`, "http", true},
		{"http://user:pw@aule.test/cb", "http", true},
		{"http://[::1]:3000/cb", "http", true},
		{"http://192.168.0.1/cb", "http", true},
		{"http://0x7f.1/cb", "http", true},
		{"http://aule.test:/cb", "http", true},
		{"ftp://x.it", "ftp", true},
		{"mailto:a@b.it", "mailto", true},
		{"javascript:alert(1)", "javascript", true},
		{"non un url", "", false},
		{"aule.test/cb", "", false},
		{"1http://x", "", false},
		{"http://", "", false},
		{"http:///cb", "http", true},
		{"https://a b.it", "", false},
		{"http://a<b.it", "", false},
		{"http://1.2.3.999/", "", false},
		{"http://1.2.3.4.5/", "", false},
		{"http://x.it:99999/", "", false},
		{"http://x.it:8a/", "", false},
		{"http://[::1/", "", false},
		{"http://[zz]/", "", false},
		{"http://user@/cb", "", false},
	}
	for _, c := range cases {
		scheme, ok := parseWHATWG(c.in)
		if ok != c.ok || (ok && scheme != c.scheme) {
			t.Errorf("parseWHATWG(%q) = %q, %v; atteso %q, %v", c.in, scheme, ok, c.scheme, c.ok)
		}
	}
}

func TestNormalizeAllowedDomains(t *testing.T) {
	cases := map[string]string{
		`"Uno.IT, @due.it;uno.it  tre.it"`:     "uno.it,due.it,tre.it",
		`["@A.it", null, 5, ["b.it", "c.it"]]`: "a.it,5,b.it,c.it",
		`"  ,; "`:                              "<null>",
		`null`:                                 "<null>",
		`5`:                                    "<null>",
		`{}`:                                   "<null>",
	}
	for in, want := range cases {
		got := "<null>"
		if p := normalizeAllowedDomains(json.RawMessage(in)); p != nil {
			got = *p
		}
		if got != want {
			t.Errorf("normalizeAllowedDomains(%s) = %q, atteso %q", in, got, want)
		}
	}
}

func TestJSParseInt(t *testing.T) {
	cases := map[string]float64{`" 3abc"`: 3, `1.9`: 1, `1e21`: 1, `[7]`: 7, `"-2"`: -2, `"+4"`: 4}
	for in, want := range cases {
		if got, ok := jsParseInt(json.RawMessage(in)); !ok || got != want {
			t.Errorf("jsParseInt(%s) = %v, %v; atteso %v", in, got, ok, want)
		}
	}
	for _, in := range []string{`"abc"`, `null`, `true`, `{}`, `""`, `"-"`} {
		if _, ok := jsParseInt(json.RawMessage(in)); ok {
			t.Errorf("jsParseInt(%s): atteso NaN", in)
		}
	}
}
