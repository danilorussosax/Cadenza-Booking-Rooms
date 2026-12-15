package bookingsextraapi

import (
	"net/http"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// bulkCancel è POST /api/bookings/bulk-cancel (admin): { ids[], reason }.
// Annulla in un'unica transazione le prenotazioni confermate fra gli id, con
// la mail di annullo a ciascun proprietario e la promozione della lista
// d'attesa. Risponde { cancelled, skipped } dove skipped conta anche gli id
// ripetuti o inesistenti (ids.length - annullate, come la 1.x).
func (h *handlers) bulkCancel(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	// ids.map(Number).filter(Boolean): restano anche i negativi e i non
	// interi (che nessuna riga può avere).
	var ids []int32
	total := 0
	if items, ok := configkit.Items(b["ids"]); ok {
		for _, it := range items {
			f, ok := configkit.Number(it)
			if !ok || f == 0 {
				continue
			}
			total++
			if id, valid := jsNumberID(f); valid {
				ids = append(ids, id)
			}
		}
	}
	if total == 0 {
		return apierror.HTTP(http.StatusBadRequest, "Nessun id fornito")
	}
	reason := "Cancellata dall'amministratore"
	if s, ok := configkit.StringOf(b["reason"]); ok && s != "" {
		reason = trimSlice255(s)
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	ctx := r.Context()
	targets, err := tenantdb.New(db).BxConfirmedAmong(ctx, ids)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return configkit.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": 0, "skipped": total})
	}
	bids := make([]int64, len(targets))
	for i, id := range targets {
		bids[i] = int64(id)
	}
	if err := lifecycle.EnsureNotMonteOreLocked(ctx, db, configkit.Identity(r), bids); err != nil {
		return lifecycleError(err)
	}
	done, err := h.life.BulkCancel(ctx, db, bids, reason, booking.MailCancellation)
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": len(done), "skipped": total - len(done)})
}

// swap è POST /api/bookings/swap (admin): { aId, bId }.
func (h *handlers) swap(w http.ResponseWriter, r *http.Request) error {
	b, err := configkit.ReadBody(w, r)
	if err != nil {
		return err
	}
	fa, okA := configkit.Number(b["aId"])
	fb, okB := configkit.Number(b["bId"])
	if !okA || !okB || fa == 0 || fb == 0 || fa == fb {
		return apierror.New(apierror.CodeValidationFailed, "Servono due id distinti (aId e bId)")
	}
	db, err := tenantConn(r)
	if err != nil {
		return err
	}
	aID, _ := jsNumberID(fa)
	bID, _ := jsNumberID(fb)
	if err := lifecycle.EnsureNotMonteOreLocked(r.Context(), db, configkit.Identity(r), []int64{int64(aID), int64(bID)}); err != nil {
		return lifecycleError(err)
	}
	a, bb, err := h.life.Swap(r.Context(), db, int64(aID), int64(bID))
	if err != nil {
		return lifecycleError(err)
	}
	fullA, err := lifecycle.LoadFull(r.Context(), db, int64(a.ID))
	if err != nil {
		return err
	}
	fullB, err := lifecycle.LoadFull(r.Context(), db, int64(bb.ID))
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"a": newFullBooking(fullA), "b": newFullBooking(fullB)})
}
