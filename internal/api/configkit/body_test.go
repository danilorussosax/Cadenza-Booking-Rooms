package configkit

import (
	"encoding/json"
	"math"
	"testing"
)

func TestJSNumberString(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", -5: "-5", 1.5: "1.5", 0.000001: "0.000001", 1e-7: "1e-7",
		1e21: "1e+21", 123456789012345680000: "123456789012345680000", 2.5e-10: "2.5e-10",
		math.NaN(): "NaN", math.Inf(1): "Infinity",
	}
	for in, want := range cases {
		if got := JSNumberString(in); got != want {
			t.Errorf("JSNumberString(%v) = %q, atteso %q", in, got, want)
		}
	}
}

func TestConversioniJS(t *testing.T) {
	num := map[string]struct {
		v  float64
		ok bool
	}{
		`null`: {0, true}, `true`: {1, true}, `""`: {0, true}, `" 12 "`: {12, true}, `"0x10"`: {16, true},
		`"abc"`: {0, false}, `[5]`: {5, true}, `[]`: {0, true}, `[1,2]`: {0, false}, `{}`: {0, false},
	}
	for in, want := range num {
		v, ok := Number(json.RawMessage(in))
		if ok != want.ok || (ok && v != want.v) {
			t.Errorf("Number(%s) = %v, %v", in, v, ok)
		}
	}
	str := map[string]string{`null`: "null", `[1,null,"a"]`: "1,,a", `{"a":1}`: "[object Object]", `1e3`: "1000", `false`: "false"}
	for in, want := range str {
		if got := ToString(json.RawMessage(in)); got != want {
			t.Errorf("ToString(%s) = %q", in, got)
		}
	}
	if !GreaterOrEqual(json.RawMessage(`"14:00"`), json.RawMessage(`"10:00"`)) || GreaterOrEqual(json.RawMessage(`5`), json.RawMessage(`"10:00"`)) {
		t.Error("GreaterOrEqual")
	}
	if SliceUTF16("a😀b", 2) != "a" || UTF16Len("a😀") != 3 {
		t.Error("UTF-16")
	}
}

func TestValidatori(t *testing.T) {
	isInt := IsInt(F(1), F(100))
	for s, want := range map[string]bool{"007": true, "+5": true, "0": false, "101": false, "1.0": false, "": false} {
		if isInt(s) != want {
			t.Errorf("IsInt(%q) = %v", s, !want)
		}
	}
	v := Validation{Location: "body"}
	v.Standard(Body{"a": json.RawMessage(`[1,"x"]`)}, "a", Optional, IsInt(nil, nil))
	v.Standard(Body{"b": json.RawMessage(`null`)}, "b", Optional, IsBoolean)
	v.Standard(Body{"c": json.RawMessage(`null`)}, "c", OptionalNull, IsBoolean)
	v.Standard(Body{}, "d", Required, IsBoolean)
	if len(v.Errors) != 3 || string(v.Errors[0].Value) != `"x"` || v.Errors[2].Value != nil {
		t.Errorf("errori: %+v", v.Errors)
	}
	if !IsUUID("11111111-1111-4111-8111-111111111111") || IsUUID("11111111-1111-1111-1111-111111111111") {
		t.Error("IsUUID")
	}
}
