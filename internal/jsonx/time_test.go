package jsonx

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTimeLikeToISOString(t *testing.T) {
	rome := time.FixedZone("CET", 3600)
	cases := []struct {
		in   time.Time
		want string
	}{
		// valori verificati con new Date(...).toISOString() in Node
		{time.Date(2026, 12, 10, 9, 13, 47, 92_345_678, rome), `"2026-12-10T08:13:47.092Z"`},
		{time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), `"2026-01-02T03:04:05.000Z"`},
		{time.Date(2026, 3, 29, 1, 59, 59, 999_999_999, time.UTC), `"2026-03-29T01:59:59.999Z"`},
	}
	for _, c := range cases {
		b, err := json.Marshal(NewTime(c.in))
		if err != nil || string(b) != c.want {
			t.Errorf("%v → %s (%v), want %s", c.in, b, err, c.want)
		}
	}
}

func TestNullable(t *testing.T) {
	type row struct {
		A *Time `json:"a"`
		D *Date `json:"d"`
	}
	b, _ := json.Marshal(row{A: TimePtr(nil), D: DatePtr(nil)})
	if string(b) != `{"a":null,"d":null}` {
		t.Errorf("nil → %s", b)
	}
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	b, _ = json.Marshal(row{A: TimePtr(&now), D: DatePtr(&now)})
	if string(b) != `{"a":"2026-11-02T00:00:00.000Z","d":"2026-11-02"}` {
		t.Errorf("valori → %s", b)
	}
}

func TestRoundTrip(t *testing.T) {
	var tm Time
	if err := json.Unmarshal([]byte(`"2026-12-10T08:13:47.092Z"`), &tm); err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(tm); string(b) != `"2026-12-10T08:13:47.092Z"` {
		t.Errorf("round trip → %s", b)
	}
	var d Date
	if err := json.Unmarshal([]byte(`"2026-02-30"`), &d); err == nil {
		t.Error("data impossibile accettata")
	}
	if err := json.Unmarshal([]byte(`"2026-11-02"`), &d); err != nil {
		t.Fatal(err)
	}
}

func TestYearOutOfRange(t *testing.T) {
	if _, err := json.Marshal(NewTime(time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC))); err == nil {
		t.Error("anno 10000 accettato: toISOString lo scriverebbe come +010000")
	}
}
