package mailadminapi

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/api/configkit"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/jsonx"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

const (
	outboxMaxLimit     = 100
	outboxDefaultLimit = 25
	msgEmailNotFound   = "Email non trovata"
)

// outboxJSON è toSafeJson della 1.x: la riga senza bodyHtml.
type outboxJSON struct {
	ID             string      `json:"id"`
	Kind           string      `json:"kind"`
	To             string      `json:"to"`
	Subject        string      `json:"subject"`
	ReplyTo        *string     `json:"replyTo"`
	Priority       int16       `json:"priority"`
	IdempotencyKey *string     `json:"idempotencyKey"`
	Status         string      `json:"status"`
	Attempts       int32       `json:"attempts"`
	MaxAttempts    int32       `json:"maxAttempts"`
	NextAttemptAt  jsonx.Time  `json:"nextAttemptAt"`
	LastError      *string     `json:"lastError"`
	SentAt         *jsonx.Time `json:"sentAt"`
	CreatedAt      jsonx.Time  `json:"createdAt"`
	UpdatedAt      jsonx.Time  `json:"updatedAt"`
}

func newOutboxJSON(m tenantdb.MailOutbox) outboxJSON {
	return outboxJSON{
		ID: uuidString(m.ID), Kind: m.Kind, To: m.To, Subject: m.Subject, ReplyTo: m.ReplyTo,
		Priority: m.Priority, IdempotencyKey: m.IdempotencyKey, Status: string(m.Status),
		Attempts: m.Attempts, MaxAttempts: m.MaxAttempts, NextAttemptAt: jsonx.NewTime(m.NextAttemptAt),
		LastError: m.LastError, SentAt: jsonx.TimePtr(m.SentAt),
		CreatedAt: jsonx.NewTime(m.CreatedAt), UpdatedAt: jsonx.NewTime(m.UpdatedAt),
	}
}

// uuidString formatta un uuid come lo restituisce PostgreSQL.
func uuidString(u pgtype.UUID) string {
	b := u.Bytes
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// outboxList è GET /api/admin/mail-outbox?status&kind&to&q&page&limit.
func (h *handlers) outboxList(w http.ResponseWriter, r *http.Request) error {
	query := configkit.Query(r)
	v := configkit.Validation{Location: "query"}
	v.Standard(query, "status", configkit.Optional, configkit.IsIn("pending", "sent", "dead"))
	for _, f := range []struct {
		name string
		max  int
	}{{"kind", 40}, {"to", 320}, {"q", 200}} {
		v.Custom(query, f.name, configkit.Optional, configkit.IsString)
		v.Standard(query, f.name, configkit.Optional, configkit.IsLength(f.max))
	}
	v.Standard(query, "page", configkit.Optional, configkit.IsInt(configkit.F(1), nil))
	v.Standard(query, "limit", configkit.Optional, configkit.IsInt(configkit.F(1), configkit.F(outboxMaxLimit)))
	if v.Failed() {
		return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails(v.Errors))
	}
	// page e limit ripetuti: la 1.x calcola un offset NaN (vedi il package).
	for _, k := range []string{"page", "limit"} {
		if configkit.KindOf(query[k]) == configkit.KindArray {
			return apierror.HTTP(http.StatusBadRequest, "Validazione fallita", apierror.WithDetails([]configkit.FieldError{{
				Type: "field", Value: query[k], Msg: "Invalid value", Path: k, Location: "query",
			}}))
		}
	}
	// page e limit escono come li dà la query string: il sanitizer toInt di
	// express-validator non sopravvive al getter req.query di Express 5.
	page, pageOut := intParam(query["page"], 1)
	limit, limitOut := intParam(query["limit"], outboxDefaultLimit)

	var p tenantdb.MailAdminOutboxListParams
	if raw := query["status"]; configkit.Truthy(raw) {
		if items, ok := configkit.Items(raw); ok {
			for _, it := range items {
				s, _ := configkit.StringOf(it)
				p.Statuses = append(p.Statuses, s)
			}
		} else {
			s, _ := configkit.StringOf(raw)
			p.Statuses = []string{s}
		}
	}
	str := func(k string) *string {
		if s, ok := configkit.StringOf(query[k]); ok && s != "" {
			return &s
		}
		return nil
	}
	p.Kind, p.ToAddr, p.Q = str("kind"), str("to"), str("q")
	p.Lim = limit
	p.Off = (page - 1) * limit

	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	rows, err := q.MailAdminOutboxList(r.Context(), p)
	if err != nil {
		return err
	}
	total, err := q.MailAdminOutboxCount(r.Context(), tenantdb.MailAdminOutboxCountParams{
		Statuses: p.Statuses, Kind: p.Kind, ToAddr: p.ToAddr, Q: p.Q,
	})
	if err != nil {
		return err
	}
	items := make([]outboxJSON, len(rows))
	for i, row := range rows {
		items[i] = newOutboxJSON(row)
	}
	pages := int64(math.Max(1, math.Ceil(float64(total)/float64(limit))))
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": pageOut, "limit": limitOut, "pages": pages,
	})
}

// intParam è `req.query.x || def`: il valore numerico e quello da
// rimandare nel JSON (la stringa della query, o il default).
func intParam(raw json.RawMessage, def int64) (int64, json.RawMessage) {
	if !configkit.Truthy(raw) {
		return def, configkit.JSON(def)
	}
	f, _ := configkit.Number(raw)
	return int64(f), raw
}

// outboxCounts è GET /api/admin/mail-outbox/counts.
func (h *handlers) outboxCounts(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	c, err := q.MailAdminOutboxCounts(r.Context())
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]int64{
		"pending": c.Pending, "sent": c.Sent, "dead": c.Dead, "total": c.Pending + c.Sent + c.Dead,
	})
}

// outboxHealth è GET /api/admin/mail-outbox/health: configurazione SMTP,
// verifica della connessione (Sender.Verify) e righe in coda o morte.
func (h *handlers) outboxHealth(w http.ResponseWriter, r *http.Request) error {
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	cfg, err := h.smtpConfig(r.Context(), q)
	if err != nil {
		return err
	}
	verifyOK := false
	var verifyErr *string
	if cfg != nil {
		if err := h.sender.Verify(r.Context(), *cfg); err != nil {
			msg := err.Error()
			verifyErr = &msg
		} else {
			verifyOK = true
		}
	}
	c, err := q.MailAdminOutboxCounts(r.Context())
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{
		"smtpConfigured": cfg != nil,
		"verifyOk":       verifyOK,
		"verifyError":    verifyErr,
		"pending":        c.Pending,
		"dead":           c.Dead,
		"healthy":        cfg != nil && verifyOK && c.Dead == 0,
	})
}

// outboxID legge {id}: un UUID valido per validator.isUUID, altrimenti
// 400 "ID non valido".
func outboxID(r *http.Request) (pgtype.UUID, error) {
	s := r.PathValue("id")
	var id pgtype.UUID
	if !configkit.IsUUID(s) || id.Scan(s) != nil {
		return id, apierror.HTTP(http.StatusBadRequest, "ID non valido")
	}
	return id, nil
}

// outboxRetry è POST /api/admin/mail-outbox/{id}/retry: solo le righe dead
// tornano in coda (pending, tentativi azzerati, subito). Nessun invio qui:
// lo farà il worker.
func (h *handlers) outboxRetry(w http.ResponseWriter, r *http.Request) error {
	id, err := outboxID(r)
	if err != nil {
		return err
	}
	var out tenantdb.MailOutbox
	err = configkit.InTx(r, func(q *tenantdb.Queries, _ pgx.Tx) error {
		row, err := q.MailAdminOutboxForUpdate(r.Context(), id)
		if configkit.IsNoRows(err) {
			return apierror.HTTP(http.StatusNotFound, msgEmailNotFound)
		}
		if err != nil {
			return err
		}
		if row.Status != tenantdb.EnumMailOutboxStatusDead {
			return apierror.HTTP(http.StatusBadRequest,
				fmt.Sprintf("Retry consentito solo per status='dead' (attuale: %s)", row.Status))
		}
		out, err = q.MailAdminOutboxRetry(r.Context(), tenantdb.MailAdminOutboxRetryParams{ID: id, Now: h.clock()})
		return err
	})
	if err != nil {
		return err
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]any{"ok": true, "item": newOutboxJSON(out)})
}

// outboxDelete è DELETE /api/admin/mail-outbox/{id}.
func (h *handlers) outboxDelete(w http.ResponseWriter, r *http.Request) error {
	id, err := outboxID(r)
	if err != nil {
		return err
	}
	q, err := configkit.Queries(r)
	if err != nil {
		return err
	}
	n, err := q.MailAdminOutboxDelete(r.Context(), id)
	if err != nil {
		return err
	}
	if n == 0 {
		return apierror.HTTP(http.StatusNotFound, msgEmailNotFound)
	}
	return configkit.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
