package messaging

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Sedi, aule e tipi di attività del bot (services/messaging/catalog.js):
// query sul database dell'istituto più abbinamenti e liste puri.

// building è una sede con almeno un'aula prenotabile.
type building struct {
	ID   int64
	Name string
}

// room è un'aula trovata da findRoom.
type room struct {
	ID   int64
	Name string
}

// bookingType è un tipo di attività del catalogo.
type bookingType struct{ Code, Label string }

// Catalog è l'accesso del wizard ai dati: sedi, aule e tipi. Lo soddisfa
// dbCatalog; i test del wizard ne usano uno finto.
type Catalog interface {
	ActiveBuildings(ctx context.Context) ([]building, error)
	FindRoom(ctx context.Context, term string, buildingID *int64) (*room, error)
	ActiveBookingTypes(ctx context.Context) ([]bookingType, error)
}

type dbCatalog struct{ q *tenantdb.Queries }

func (c dbCatalog) ActiveBuildings(ctx context.Context) ([]building, error) {
	rows, err := c.q.MessagingActiveBuildings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]building, 0, len(rows))
	for _, r := range rows {
		out = append(out, building{ID: int64(r.ID), Name: r.Name})
	}
	return out, nil
}

// FindRoom è findRoomByQuery della 1.x; nil se nessuna aula corrisponde.
func (c dbCatalog) FindRoom(ctx context.Context, q string, buildingID *int64) (*room, error) {
	term := jsTrim(q)
	if term == "" {
		return nil, nil
	}
	var bid *int32
	if buildingID != nil {
		v := int32(*buildingID)
		bid = &v
	}
	r, err := c.q.MessagingFindRoom(ctx, tenantdb.MessagingFindRoomParams{Term: term, BuildingID: bid})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &room{ID: int64(r.ID), Name: r.Name}, nil
}

func (c dbCatalog) ActiveBookingTypes(ctx context.Context) ([]bookingType, error) {
	rows, err := c.q.MessagingActiveBookingTypes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]bookingType, 0, len(rows))
	for _, r := range rows {
		out = append(out, bookingType{Code: r.Code, Label: r.Label})
	}
	return out, nil
}

// jsParseInt è Number.parseInt(s, 10): spazi iniziali, segno facoltativo,
// le cifre iniziali; ok=false se non ce ne sono (NaN).
func jsParseInt(s string) (int64, bool) {
	s = strings.TrimLeftFunc(s, isJSSpace)
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(s[:n], 10, 64)
	if err != nil {
		// Oltre int64: comunque fuori da qualunque elenco.
		v = 1 << 62
	}
	if neg {
		v = -v
	}
	return v, true
}

// matchBuilding è matchBuildingByQuery della 1.x: numero dell'elenco
// (1-based), nome esatto senza maiuscole, poi nome contenuto.
func matchBuilding(list []building, q string) *building {
	term := jsTrim(q)
	if term == "" {
		return nil
	}
	if n, ok := jsParseInt(term); ok && n >= 1 && n <= int64(len(list)) {
		return &list[n-1]
	}
	lower := strings.ToLower(term)
	for i := range list {
		if strings.ToLower(list[i].Name) == lower {
			return &list[i]
		}
	}
	for i := range list {
		if strings.Contains(strings.ToLower(list[i].Name), lower) {
			return &list[i]
		}
	}
	return nil
}

// renderBuildings è renderBuildingsList della 1.x.
func renderBuildings(list []building) string {
	lines := make([]string, len(list))
	for i, b := range list {
		lines[i] = itoa(i+1) + ". *" + mdSafe(b.Name) + "*"
	}
	return strings.Join(lines, "\n")
}

// matchBookingType è matchBookingTypeByQuery della 1.x: numero
// dell'elenco, codice esatto, etichetta esatta, poi contenuti.
func matchBookingType(list []bookingType, q string) *bookingType {
	term := jsTrim(q)
	if term == "" {
		return nil
	}
	if n, ok := jsParseInt(term); ok && n >= 1 && n <= int64(len(list)) {
		return &list[n-1]
	}
	lower := strings.ToLower(term)
	for i := range list {
		if list[i].Code == lower {
			return &list[i]
		}
	}
	for i := range list {
		if strings.ToLower(list[i].Label) == lower {
			return &list[i]
		}
	}
	for i := range list {
		if strings.Contains(list[i].Code, lower) || strings.Contains(strings.ToLower(list[i].Label), lower) {
			return &list[i]
		}
	}
	return nil
}

// renderBookingTypes è renderBookingTypesList della 1.x.
func renderBookingTypes(list []bookingType) string {
	lines := make([]string, len(list))
	for i, t := range list {
		lines[i] = itoa(i+1) + ". *" + mdSafe(t.Label) + "*"
	}
	return strings.Join(lines, "\n")
}

// splitRoomBuilding è splitRoomBuildingQuery della 1.x: "aula@sede" o
// "sede/aula" (sede di almeno 3 caratteri, una sola barra).
func splitRoomBuilding(q string) (roomTerm, buildingTerm string) {
	term := jsTrim(q)
	if term == "" {
		return "", ""
	}
	if at := strings.Split(term, "@"); len(at) == 2 && jsTrim(at[0]) != "" && jsTrim(at[1]) != "" {
		return jsTrim(at[0]), jsTrim(at[1])
	}
	// La 1.x confronta indici in unità UTF-16.
	u := []rune(term)
	slash := -1
	for i, r := range u {
		if r == '/' {
			slash = i
			break
		}
	}
	if slash >= 0 && utf16Len(string(u[:slash])) >= 3 && !strings.ContainsRune(string(u[slash+1:]), '/') {
		left, right := jsTrim(string(u[:slash])), jsTrim(string(u[slash+1:]))
		if left != "" && right != "" {
			return right, left
		}
	}
	return term, ""
}
