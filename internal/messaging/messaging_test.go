package messaging

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
)

func rome(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// giovedì 10 dicembre 2026, 12:00 a Roma.
func testClock(t *testing.T) Clock {
	loc := rome(t)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, loc)
	return Clock{Loc: loc, Now: func() time.Time { return now }}
}

func TestParseDayQuery(t *testing.T) {
	c := testClock(t)
	cases := map[string]string{
		"oggi": "2026-12-10", " Domani ": "2026-12-11", "gio": "2026-12-10", "mer": "2026-12-16", "venerdì": "2026-12-11",
		"lun": "2026-12-14", "DOM": "2026-12-13", "2026-04-30": "2026-04-30", "30/04/2026": "2026-04-30",
		"30-04-2026": "2026-04-30", "1/5/2026": "2026-05-01", "2026-02-31": "", "31/02/2026": "",
		"0026-04-30": "", "ieri": "", "": "", "constructor": "", "__proto__": "", "2026-13-01": "",
	}
	for in, want := range cases {
		if got := c.parseDayQuery(in); got != want {
			t.Errorf("parseDayQuery(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestParseTimeRange(t *testing.T) {
	ok := map[string]timeRange{
		"14-15": {14, 0, 15, 0}, "9:30-10": {9, 30, 10, 0}, "14:00 – 15:30": {14, 0, 15, 30},
		"ore 8-9 circa": {8, 0, 9, 0}, "9:75-11": {9, 75, 11, 0},
	}
	for in, want := range ok {
		if got, valid := parseTimeRange(in); !valid || got != want {
			t.Errorf("parseTimeRange(%q) = %v %v, atteso %v", in, got, valid, want)
		}
	}
	for _, in := range []string{"15-14", "14-14", "25-26", "14", "abc", "14:00-14:00"} {
		if _, valid := parseTimeRange(in); valid {
			t.Errorf("parseTimeRange(%q) valido", in)
		}
	}
}

func TestAtLocalEGiorni(t *testing.T) {
	c := testClock(t)
	if got := isoMillis(c.atLocal("2026-12-11", 14, 0)); got != "2026-12-11T13:00:00.000Z" {
		t.Errorf("inverno: %s", got)
	}
	if got := isoMillis(c.atLocal("2026-07-01", 9, 75)); got != "2026-07-01T08:15:00.000Z" {
		t.Errorf("minuti oltre 59 in estate: %s", got)
	}
	// Ora saltata (29 marzo 2026, 02:30 non esiste): slitta alle 03:30.
	if got := isoMillis(c.atLocal("2026-03-29", 2, 30)); got != "2026-03-29T01:30:00.000Z" {
		t.Errorf("ora legale: %s", got)
	}
	from, to := c.dayBounds("2026-12-11")
	if isoMillis(from) != "2026-12-10T23:00:00.000Z" || isoMillis(to) != "2026-12-11T22:59:59.999Z" {
		t.Errorf("giorno: %s %s", isoMillis(from), isoMillis(to))
	}
	if got := c.formatSlot(c.atLocal("2026-12-11", 14, 0), c.atLocal("2026-12-11", 15, 30)); got != "ven 11 dic 14:00–15:30" {
		t.Errorf("formatSlot: %q", got)
	}
	if got := dayLabelISO("2026-05-01", true); got != "venerdì 1 maggio" {
		t.Errorf("etichetta lunga: %q", got)
	}
}

func TestTesto(t *testing.T) {
	if got := mdSafe("  Ann_a  *[Maria]* `x` "); got != "Ann a Maria x" {
		t.Errorf("mdSafe: %q", got)
	}
	long := strings.Repeat("riga di testo\n", 400)
	got := truncateForTelegram(long, "\n…", 4000)
	if utf16Len(got) > 4000 || !strings.HasSuffix(got, "riga di testo\n…") {
		t.Errorf("troncamento: %d %q", utf16Len(got), got[len(got)-30:])
	}
	if truncateForTelegram("breve", "…", 4000) != "breve" {
		t.Error("testo breve troncato")
	}
	if sliceUTF16("😀ab", 3) != "😀a" || utf16Len("😀") != 2 {
		t.Error("UTF-16")
	}
}

func TestAbbinamentiEScomposizioni(t *testing.T) {
	bs := []building{{1, "Sede Centrale"}, {2, "Succursale Verdi"}}
	for in, want := range map[string]int64{"2": 2, "2 verdi": 2, "+1": 1, "sede centrale": 1, "verdi": 2, "SEDE": 1} {
		if m := matchBuilding(bs, in); m == nil || m.ID != want {
			t.Errorf("matchBuilding(%q) = %v, atteso %d", in, m, want)
		}
	}
	for _, in := range []string{"0", "3", "nessuna", ""} {
		if m := matchBuilding(bs, in); m != nil {
			t.Errorf("matchBuilding(%q) = %v", in, m)
		}
	}
	ts := []bookingType{{"studio_individuale", "Studio individuale"}, {"lezione", "Lezione"}}
	for in, want := range map[string]string{"lezione": "lezione", "Lezione": "lezione", "2": "lezione", "stud": "studio_individuale", "individuale": "studio_individuale"} {
		if m := matchBookingType(ts, in); m == nil || m.Code != want {
			t.Errorf("matchBookingType(%q) = %v, atteso %s", in, m, want)
		}
	}
	for in, want := range map[string][2]string{
		"A12@Storica": {"A12", "Storica"}, "Storica/A12": {"A12", "Storica"}, "A/12": {"A/12", ""},
		"A12": {"A12", ""}, "a@b@c": {"a@b@c", ""}, "Sede/A/1": {"Sede/A/1", ""},
	} {
		if r, b := splitRoomBuilding(in); r != want[0] || b != want[1] {
			t.Errorf("splitRoomBuilding(%q) = %q %q", in, r, b)
		}
	}
}

func TestMaschere(t *testing.T) {
	for in, want := range map[string]string{
		"123456789": "123…89", "-1001234567890": "-10…90", "12345": "12345", "+393331234567": "+393…67",
		"mario.rossi@example.it": "ma***@example.it", "abc": "abc", "": "",
	} {
		if got := MaskExternalID(in); got != want {
			t.Errorf("MaskExternalID(%q) = %q, atteso %q", in, got, want)
		}
	}
	otp, err := GenerateOTP()
	if err != nil || len(otp) != OTPLength || strings.ContainsAny(otp, "01OIL") {
		t.Fatalf("codice %q %v", otp, err)
	}
}

func TestVerificaEParsingDeiWebhook(t *testing.T) {
	cfg := Config{Credentials: map[string]string{"webhookSecret": "s3greto", "appSecret": "app"}}
	h := http.Header{}
	if VerifyWebhook(Telegram, h, nil, cfg) {
		t.Error("telegram senza intestazione accettato")
	}
	h.Set("X-Telegram-Bot-Api-Secret-Token", "s3greto")
	if !VerifyWebhook(Telegram, h, nil, cfg) || VerifyWebhook(Telegram, h, nil, Config{}) {
		t.Error("telegram")
	}
	body := []byte(`{"a":1}`)
	mac := hmac.New(sha256.New, []byte("app"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	wa := http.Header{"X-Hub-Signature-256": {"sha256=" + strings.ToUpper(sig)}}
	if VerifyWebhook(WhatsAppCloud, wa, body, cfg) {
		t.Error("whatsapp: la firma in maiuscolo non coincide (come la 1.x)")
	}
	wa.Set("X-Hub-Signature-256", "sha256="+sig)
	if !VerifyWebhook(WhatsAppCloud, wa, body, cfg) || VerifyWebhook(WhatsAppCloud, wa, nil, cfg) {
		t.Error("whatsapp")
	}

	parse := func(ch, js string) (Incoming, bool) {
		v, err := audit.ParseJSON([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		return ParseIncoming(ch, v)
	}
	if in, ok := parse(Telegram, `{"message":{"chat":{"id":-100123},"text":"/help"}}`); !ok || in.ExternalID != "-100123" || in.Text != "/help" {
		t.Errorf("telegram: %+v %v", in, ok)
	}
	if in, ok := parse(Telegram, `{"message":0,"edited_message":{"chat":{"id":"x"},"photo":[]}}`); !ok || in.ExternalID != "x" || in.Text != "" {
		t.Errorf("telegram modificato senza testo: %+v %v", in, ok)
	}
	if _, ok := parse(Telegram, `{"message":{"chat":{}}}`); ok {
		t.Error("telegram senza chat")
	}
	if in, ok := parse(WhatsAppCloud, `{"entry":[{"changes":[{"value":{"messages":[{"from":"39333","type":"text","text":{"body":"ciao"}}]}}]}]}`); !ok || in.ExternalID != "39333" || in.Text != "ciao" {
		t.Errorf("whatsapp: %+v %v", in, ok)
	}
	if _, ok := parse(WhatsAppCloud, `{"entry":[{"changes":[{"value":{"statuses":[]}}]}]}`); ok {
		t.Error("whatsapp senza messaggi")
	}
	if in, ok := parse(SignalCLI, `{"envelope":{"source":"+39333","dataMessage":{"message":"ciao"}}}`); !ok || in.ExternalID != "+39333" {
		t.Errorf("signal: %+v %v", in, ok)
	}
}

func TestLimiteMessaggi(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	l := newRateLimiter(RateLimitConfig{PerMinute: 2, PerDay: 3}, func() time.Time { return now })
	for i := range 2 {
		if ok, _ := l.check("k"); !ok {
			t.Fatalf("messaggio %d rifiutato", i)
		}
	}
	if ok, msg := l.check("k"); ok || !strings.Contains(msg, "Limite messaggi superato") {
		t.Fatalf("terzo messaggio: %v %q", ok, msg)
	}
	now = now.Add(30*time.Minute + time.Second)
	if _, msg := l.check("k"); msg != "⛔ Hai inviato troppi messaggi. Riprova tra 30 minuti." {
		t.Fatalf("raffreddamento: %q", msg)
	}
	l.reset("k")
	if ok, _ := l.check("k"); !ok {
		t.Fatal("dopo il reset")
	}
}

// fakeCatalog è un catalogo in memoria per il wizard.
type fakeCatalog struct {
	buildings []building
	rooms     map[string]room
	types     []bookingType
}

func (f fakeCatalog) ActiveBuildings(context.Context) ([]building, error) { return f.buildings, nil }
func (f fakeCatalog) FindRoom(_ context.Context, q string, _ *int64) (*room, error) {
	if r, ok := f.rooms[q]; ok {
		return &r, nil
	}
	return nil, nil
}
func (f fakeCatalog) ActiveBookingTypes(context.Context) ([]bookingType, error) { return f.types, nil }

func TestWizardConUnaSedeEUnTipo(t *testing.T) {
	var finalized *Slots
	w := wizard{
		cat:   fakeCatalog{buildings: []building{{1, "Unica"}}, rooms: map[string]room{"A12": {7, "Aula 12"}}, types: []bookingType{{"lezione", "Lezione"}}},
		clock: testClock(t),
		finalize: func(_ context.Context, s Slots) (result, error) {
			finalized = &s
			return result{Reply: "fatto", Session: resetPatch}, nil
		},
	}
	ctx := context.Background()
	res, _ := w.start(ctx, "", "")
	if !strings.Contains(res.Reply, "Quale aula in *Unica*") || res.Session.State != StateRoom {
		t.Fatalf("passo aula: %+v", res)
	}
	res, _ = w.step(ctx, "A12", res.Session.State, *res.Session.Slots)
	if res.Session.State != StateWhen {
		t.Fatalf("passo quando: %+v", res)
	}
	res, _ = w.step(ctx, "ven 9-10", res.Session.State, *res.Session.Slots)
	if res.Session.State != StateConfirm || !strings.Contains(res.Reply, "*Tipo:* Lezione") {
		t.Fatalf("conferma (tipo saltato): %+v", res)
	}
	s := *res.Session.Slots
	if s.StartTime != "2026-12-11T08:00:00.000Z" || s.Type != "lezione" || s.RoomID != 7 {
		t.Fatalf("slot: %+v", s)
	}
	res, _ = w.step(ctx, "ok", StateConfirm, s)
	if res.Reply != "fatto" || finalized == nil || finalized.RoomName != "Aula 12" {
		t.Fatalf("finale: %+v %+v", res, finalized)
	}
}
