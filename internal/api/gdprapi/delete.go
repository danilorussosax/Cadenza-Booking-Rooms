package gdprapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/audit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking/lifecycle"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Messaggi della 1.x.
const (
	msgAdminSelfDelete = "Gli account amministratore non possono auto-cancellarsi. Contatta un altro amministratore."
	msgUserNotFound    = "Utente non trovato"
	msgFKUser          = "Impossibile eliminare: l'utente è ancora referenziato da altri dati."
	msgDeleted         = "Account anonimizzato ed eliminato. La sessione è stata invalidata."
)

// savepointDB apre le "transazioni" del ciclo di vita delle prenotazioni
// come savepoint della transazione della cancellazione (come
// internal/monteore/bookingadapter): l'annullo fa parte della stessa
// unità atomica dell'anonimizzazione.
type savepointDB struct{ tx pgx.Tx }

func (s savepointDB) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	return s.tx.Begin(ctx)
}

// deleteRequest è POST /delete-request: diritto all'oblio. L'utente è
// anonimizzato e cancellato logicamente; lo storico (prenotazioni passate,
// audit) resta ma non è più riconducibile a lui.
func (h *handlers) deleteRequest(w http.ResponseWriter, r *http.Request) error {
	u := identity(r)
	// Un admin non si cancella da sé: lo deve fare un altro admin (niente
	// lock-out, catena di responsabilità). Un admin non approvato non è un
	// admin (isAdmin della 1.23.2) e può cancellarsi.
	if u.IsAdmin() {
		h.writeAudit(r, "GDPR_DELETE_DENIED", http.StatusForbidden, audit.NullValue())
		return apierror.New(apierror.CodeAdminSelfDeleteForbidden, msgAdminSelfDelete, apierror.WithStatus(http.StatusForbidden))
	}
	uid, err := userID(u)
	if err != nil {
		return err
	}
	ctx := r.Context()
	var cancelled, proposals int64
	var photo *string
	err = configkit.InTx(r, func(q *tenantdb.Queries, tx pgx.Tx) error {
		p, err := q.GdprLockUser(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return apierror.New(apierror.CodeUserNotFound, msgUserNotFound, apierror.WithStatus(http.StatusNotFound))
		}
		if err != nil {
			return err
		}
		photo = p
		now := configkit.JSMillis(h.now())

		// prepare(): identificatore anonimo stabile e univoco (UNIQUE su
		// email); il dominio .invalid è riservato (RFC 2606).
		suffix := make([]byte, 6)
		if _, err := rand.Read(suffix); err != nil {
			return err
		}
		email := "deleted_" + strconv.FormatInt(int64(uid), 10) + "_" + hex.EncodeToString(suffix) + "@anonymized.invalid"
		if err := q.GdprAnonymize(ctx, tenantdb.GdprAnonymizeParams{Email: email, Now: now, ID: uid}); err != nil {
			return err
		}

		// disposeBookings 'cancel': le prenotazioni future ancora attive,
		// annullate senza mail; la lista d'attesa avanza.
		ids, err := q.GdprFutureBookings(ctx, tenantdb.GdprFutureBookingsParams{UserID: uid, Now: now})
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			list := make([]int64, len(ids))
			for i, id := range ids {
				list[i] = int64(id)
			}
			done, err := h.life.CancelMany(ctx, savepointDB{tx}, lifecycle.CancelManyInput{BookingIDs: list})
			if err != nil {
				return err
			}
			cancelled = int64(len(done))
		}

		if proposals, err = q.GdprDeleteProposals(ctx, uid); err != nil {
			return err
		}
		deletedAt := configkit.JSMillis(h.now())
		_, err = q.GdprSoftDeleteUser(ctx, tenantdb.GdprSoftDeleteUserParams{Now: &deletedAt, ID: uid})
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" {
		return apierror.New(apierror.CodeFKConstraint, msgFKUser, apierror.WithStatus(http.StatusConflict), apierror.WithCause(err))
	}
	var le *lifecycle.Error
	if errors.As(err, &le) && !lifecycle.IsRetryable(err) {
		if le.Code == "" {
			return apierror.HTTP(le.Status, le.Message, apierror.WithCause(err))
		}
		return apierror.New(apierror.Code(le.Code), le.Message, apierror.WithStatus(le.Status), apierror.WithCause(err))
	}
	if err != nil {
		return err
	}

	// La foto profilo si toglie dal disco dopo il commit (best effort).
	if photo != nil && *photo != "" && h.removePhoto != nil {
		if err := h.removePhoto(context.WithoutCancel(ctx), *photo); err != nil {
			h.log.WarnContext(ctx, "gdprapi: rimozione della foto profilo non riuscita", "err", err)
		}
	}

	h.writeAudit(r, "GDPR_DELETE_OK", http.StatusOK,
		counts("cancelledFutureBookings", int(cancelled), "removedMonteOreProposals", int(proposals)))
	h.log.InfoContext(ctx, "gdpr account deletion completed", "userId", uid)
	return configkit.WriteJSON(w, http.StatusOK, struct {
		Message                  string `json:"message"`
		CancelledFutureBookings  int64  `json:"cancelledFutureBookings"`
		RemovedMonteOreProposals int64  `json:"removedMonteOreProposals"`
	}{msgDeleted, cancelled, proposals})
}
