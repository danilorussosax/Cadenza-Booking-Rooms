package authapi

import (
	"encoding/hex"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Token personale della sottoscrizione iCal (GET/POST /api/auth/ical-token):
// a sola lettura, senza scadenza, legato all'utente. Nel database c'è solo
// l'hash SHA-256: il token in chiaro si vede una volta sola, quando nasce
// (come una chiave API), e un dump del database non espone URL funzionanti.

type icalResponse struct {
	Token    *string `json:"token"`
	HasToken bool    `json:"hasToken"`
}

// newIcalToken genera 32 byte casuali in esadecimale e salva il loro hash;
// onlyIfMissing lascia il token esistente (ok=false).
func (h *handler) newIcalToken(r *http.Request, onlyIfMissing bool) (token string, ok bool, err error) {
	id, err := identity(r)
	if err != nil {
		return "", false, err
	}
	q, err := queries(r.Context())
	if err != nil {
		return "", false, err
	}
	b, err := h.random.Bytes(32)
	if err != nil {
		return "", false, err
	}
	plain := hex.EncodeToString(b)
	hash := sha256Hex(plain)
	_, err = q.AuthFlowSetIcalToken(r.Context(), tenantdb.AuthFlowSetIcalTokenParams{
		TokenHash: &hash, Now: h.clock(), ID: int32(id.User.ID), OnlyIfMissing: onlyIfMissing,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return plain, true, nil
}

// getIcalToken è GET /api/auth/ical-token: crea il token se l'utente non ne
// ha uno, altrimenti risponde token null (il vecchio non è recuperabile: per
// un nuovo URL serve POST).
func (h *handler) getIcalToken(w http.ResponseWriter, r *http.Request) error {
	plain, ok, err := h.newIcalToken(r, true)
	if err != nil {
		return err
	}
	out := icalResponse{HasToken: true}
	if ok {
		out.Token = &plain
	}
	return writeJSON(w, http.StatusOK, out)
}

// regenerateIcalToken è POST /api/auth/ical-token: nuovo token, il
// precedente smette di funzionare.
func (h *handler) regenerateIcalToken(w http.ResponseWriter, r *http.Request) error {
	plain, ok, err := h.newIcalToken(r, false)
	if err != nil {
		return err
	}
	out := icalResponse{HasToken: true}
	if ok {
		out.Token = &plain
	}
	return writeJSON(w, http.StatusOK, out)
}
