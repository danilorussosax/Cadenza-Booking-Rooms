// Package icalapi espone l'esportazione iCalendar delle prenotazioni con la
// stessa risposta della 1.x (GET /api/bookings/ical di
// backend/routes/bookings/read.js e services/icalService.js):
//
//	GET /api/bookings/ical?token=<token iCal>   oppure   Authorization: Bearer <JWT>
//
// Le prenotazioni confermate dell'utente con inizio da oggi a fine giornata
// fra 90 giorni (fuso dell'istituto), come text/calendar. Il token iCal è
// quello di /api/auth/ical-token: nel database c'è solo il suo SHA-256
// (icalTokenHash). Il JWT vale come per authenticate: firma HS256, niente
// token pre-2FA, tokenVersion uguale a quella dell'utente; un utente non
// attivo è rifiutato. Ogni rifiuto è 401 { error: "Token non valido", code:
// "INVALID_TOKEN" }.
//
// La rotta è pubblica (senza authenticate): il limite di richieste
// (icalLimiter) lo applica il core (internal/ratelimit).
//
// Differenze volute rispetto alla 1.x:
//
//   - le serie settimanali riconosciute dall'euristica (stessa aula, tipo,
//     titolo e orario, a 7 giorni l'una dall'altra) usano gli orari nel fuso
//     dell'istituto; la 1.x usa il fuso del processo Node (UTC sul VPS, dove
//     una serie che attraversa il cambio dell'ora non è riconosciuta);
//   - la piegatura delle righe a 75 caratteri conta i punti di codice: le
//     sequenze di emoji composte (ZWJ, bandiere) che la libreria ics tiene
//     insieme possono essere spezzate in un punto diverso.
package icalapi

import (
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Deps sono le dipendenze della rotta.
type Deps struct {
	// Tokens verifica i JWT (Bearer) con il segreto condiviso con la 1.x:
	// nel core è auth.Service.Tokens. Obbligatorio.
	Tokens *auth.Tokens
	// Location forza il fuso dell'istituto; nil → quello del tenant della
	// richiesta.
	Location *time.Location
	// Now è l'orologio (finestra di 90 giorni, DTSTAMP); nil → time.Now.
	Now func() time.Time
}

// Mux è ciò su cui Register monta la rotta.
type Mux = configkit.Mux

type handler struct {
	tokens *auth.Tokens
	loc    *time.Location
	now    func() time.Time
}

// Register monta GET /api/bookings/ical (pubblica: senza Authenticate).
func Register(mux Mux, deps Deps) {
	if deps.Tokens == nil {
		panic("icalapi: Deps.Tokens obbligatorio")
	}
	h := &handler{tokens: deps.Tokens, loc: deps.Location, now: deps.Now}
	if h.now == nil {
		h.now = time.Now
	}
	mux.Handle("GET /api/bookings/ical", apierror.Handler(h.serve))
}

var bearerRE = regexp.MustCompile(`(?is)^Bearer\s+(.+)$`)

func invalidToken() error {
	return apierror.New(apierror.CodeInvalidToken, "Token non valido", apierror.WithStatus(http.StatusUnauthorized))
}

// user risolve l'utente dal token iCal o dal JWT; 0 se nessuno valido.
func (h *handler) user(r *http.Request, q *tenantdb.Queries) (int32, error) {
	ctx := r.Context()
	// typeof req.query.token === 'string': con più valori è un array.
	queryToken := ""
	if vals := r.URL.Query()["token"]; len(vals) == 1 {
		queryToken = configkit.JSTrim(vals[0])
	}
	n := configkit.UTF16Len(queryToken)
	switch {
	case queryToken != "" && n >= 32 && n <= 128:
		sum := sha256.Sum256([]byte(queryToken))
		hash := hex.EncodeToString(sum[:])
		u, err := q.IcalUserByTokenHash(ctx, &hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		if u.IsActive == nil || !*u.IsActive {
			return 0, nil
		}
		return u.ID, nil
	case queryToken == "":
		m := bearerRE.FindStringSubmatch(r.Header.Get("Authorization"))
		if m == nil {
			return 0, nil
		}
		claims, err := h.tokens.Verify(m[1])
		if err != nil || claims.IsPre2FA() || claims.UserID <= 0 || claims.UserID > 1<<31-1 {
			return 0, nil
		}
		u, err := q.IcalUserByID(ctx, int32(claims.UserID))
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		if claims.TokenVersion != int64(u.TokenVersion) || u.IsActive == nil || !*u.IsActive {
			return 0, nil
		}
		return u.ID, nil
	}
	return 0, nil
}

func (h *handler) serve(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	uid, err := h.user(r, q)
	if err != nil {
		return err
	}
	if uid == 0 {
		return invalidToken()
	}
	loc := configkit.Location(r, h.loc)
	now := h.now()
	local := now.In(loc)
	from := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	end := local.AddDate(0, 0, 90)
	to := time.Date(end.Year(), end.Month(), end.Day(), 23, 59, 59, 999_000_000, loc)
	rows, err := q.IcalBookings(r.Context(), tenantdb.IcalBookingsParams{UserID: uid, FromTime: from, ToTime: to})
	if err != nil {
		return err
	}
	body := BuildICS(rows, loc, now)

	sum := sha1.Sum([]byte(body))
	etag := `W/"` + strconv.FormatInt(int64(len(body)), 16) + "-" + base64.StdEncoding.EncodeToString(sum[:])[:27] + `"`
	hd := w.Header()
	hd.Set("Content-Type", "text/calendar; charset=utf-8")
	hd.Set("Content-Disposition", `inline; filename="cadenza.ics"`)
	hd.Set("Cache-Control", "no-cache")
	hd.Set("ETag", etag)
	if inm := r.Header.Get("If-None-Match"); inm != "" && etagMatches(inm, etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	hd.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
	return nil
}

// etagMatches è il confronto debole di fresh (If-None-Match) di Express.
func etagMatches(header, etag string) bool {
	if strings.TrimSpace(header) == "*" {
		return true
	}
	strip := func(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "W/") }
	for _, part := range strings.Split(header, ",") {
		if strip(part) == strip(etag) {
			return true
		}
	}
	return false
}
