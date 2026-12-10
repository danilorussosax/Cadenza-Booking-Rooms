// Package lifecycletest contiene i fake e i dati di partenza per i test del
// ciclo di vita delle prenotazioni (lifecycle e bookingsapi): un Validator
// configurabile, un Mailer che scrive davvero in mail_outbox nella
// transazione ricevuta, un Suggester e un Notifier della lista d'attesa.
// Solo per i test.
package lifecycletest

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/booking"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Seed sono i dati di partenza, con gli id di e2e/fixtures/seed-e2e.js:
// utenti 1 admin, 2 studente, 3 docente, 4 docente in attesa; aule 1 "Aula
// 101" e 2 "Sala concerti" nell'edificio 1, più l'aula 3 "Sala prove" che
// richiede approvazione; regole per ruolo senza scadenza di cancellazione.
const Seed = `
INSERT INTO courses (id, code, name, "isActive", "createdAt", "updatedAt")
VALUES (1, 'PIA', 'Pianoforte', true, now(), now());

INSERT INTO users (id, email, "passwordHash", "firstName", "lastName", role, status, "isActive",
                   "courseId", matricola, "emailNotifications", "notifyOnConfirmation",
                   "notifyOnCancellation", "createdAt", "updatedAt")
VALUES (1, 'admin@test.local', 'x', 'Admin', 'E2E', 'admin', 'approved', true, NULL, NULL, true, true, true, now(), now()),
       (2, 'studente@test.local', 'x', 'Stud', 'Ente', 'studente', 'approved', true, 1, 'STU001', true, true, true, now(), now()),
       (3, 'docente@test.local', 'x', 'Doc', 'Approved', 'docente', 'approved', true, 1, NULL, true, true, true, now(), now()),
       (4, 'pending@test.local', 'x', 'Doc', 'Pending', 'docente', 'pending', true, NULL, NULL, true, true, true, now(), now());
SELECT setval('users_id_seq', 10);

INSERT INTO institutes (id, name, city, "createdAt", "updatedAt")
VALUES (1, 'Conservatorio E2E', 'Roma', now(), now());

INSERT INTO buildings (id, "instituteId", name, floors, "createdAt", "updatedAt")
VALUES (1, 1, 'Edificio A', '["Piano terra","Primo piano"]', now(), now());

INSERT INTO rooms (id, "buildingId", name, floor, capacity, type, "isBookable", "requireCheckIn", "requiresApproval", "qrToken", "createdAt", "updatedAt")
VALUES (1, 1, 'Aula 101', 'Piano terra', 5, 'studio', true, true, false, 'segreto-qr-101', now(), now()),
       (2, 1, 'Sala concerti', 'Primo piano', 100, 'aula_concerti', true, false, false, NULL, now(), now()),
       (3, 1, 'Sala prove', 'Primo piano', 10, 'sala_prove', true, false, true, NULL, now(), now());
SELECT setval('rooms_id_seq', 10);

INSERT INTO booking_rules (role, "cancellationDeadlineHours", "createdAt", "updatedAt")
VALUES ('admin', 0, now(), now()), ('studente', 0, now(), now()), ('docente', 0, now(), now());
`

// Users sono gli utenti del Seed come li vede l'autenticazione.
var Users = map[string]auth.User{
	auth.RoleAdmin:    {ID: 1, Email: "admin@test.local", Role: auth.RoleAdmin, Status: auth.StatusApproved, IsActive: true},
	auth.RoleStudente: {ID: 2, Email: "studente@test.local", Role: auth.RoleStudente, Status: auth.StatusApproved, IsActive: true, Matricola: "STU001", CourseID: ptr(int64(1))},
	auth.RoleDocente:  {ID: 3, Email: "docente@test.local", Role: auth.RoleDocente, Status: auth.StatusApproved, IsActive: true, CourseID: ptr(int64(1))},
}

func ptr[T any](v T) *T { return &v }

// Messaggio e codice del conflitto del validatore della 1.x.
const (
	MsgConflict  = "Aula già prenotata in questa fascia oraria"
	CodeConflict = "BOOKING_CONFLICT"
)

// Validator è un booking.Validator finto:
//
//   - con CheckConflicts rifiuta, come la 1.x, una prenotazione confermata
//     della stessa aula sovrapposta (esclusa IgnoreBookingID), interrogando
//     la transazione ricevuta: è il controllo che la SERIALIZABLE deve
//     rendere affidabile sotto concorrenza;
//   - senza CheckConflicts lascia passare tutto, così l'unica difesa resta il
//     vincolo EXCLUDE;
//   - Hook (se presente) gira a ogni chiamata, numerata da 1: restituendo un
//     errore si iniettano guasti (es. 40001) o motivi di rifiuto.
type Validator struct {
	CheckConflicts bool
	Hook           func(call int, req booking.Request) ([]booking.Issue, error)
	calls          atomic.Int64
}

// Calls è il numero di chiamate.
func (v *Validator) Calls() int { return int(v.calls.Load()) }

// Validate implementa booking.Validator.
func (v *Validator) Validate(ctx context.Context, db tenantdb.DBTX, req booking.Request) (booking.Result, error) {
	n := int(v.calls.Add(1))
	var res booking.Result
	if v.Hook != nil {
		issues, err := v.Hook(n, req)
		if err != nil {
			return booking.Result{}, err
		}
		res.Issues = append(res.Issues, issues...)
	}
	if !req.End.After(req.Start) {
		res.Issues = append(res.Issues, booking.Issue{Message: "L'orario di fine deve essere successivo a quello di inizio"})
	}
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM rooms WHERE id = $1 AND "deletedAt" IS NULL)`, req.RoomID).Scan(&exists); err != nil {
		return booking.Result{}, err
	}
	if !exists {
		return booking.Result{Issues: []booking.Issue{{Message: "Aula non trovata"}}}, nil
	}
	if v.CheckConflicts {
		ignore := int64(0)
		if req.IgnoreBookingID != nil {
			ignore = *req.IgnoreBookingID
		}
		var busy bool
		err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bookings
			WHERE "roomId" = $1 AND status = 'confirmed' AND "deletedAt" IS NULL
			  AND id <> $2 AND "startTime" < $3 AND "endTime" > $4)`,
			req.RoomID, ignore, req.End, req.Start).Scan(&busy)
		if err != nil {
			return booking.Result{}, err
		}
		if busy {
			res.Issues = append(res.Issues, booking.Issue{Message: MsgConflict, Code: CodeConflict})
		}
	}
	return res, nil
}

// Mailer è un booking.Mailer che scrive una riga in mail_outbox con la
// connessione o transazione ricevuta: kind = tipo di notifica, "to" =
// "booking-<id>@test.local" (gli avvisi agli admin: "admins@test.local").
// Hook (se presente) gira dopo la scrittura: restituendo un errore la
// chiamata fallisce con la riga già scritta.
type Mailer struct {
	Hook  func(call int) error
	calls atomic.Int64
}

// Calls è il numero di chiamate.
func (m *Mailer) Calls() int { return int(m.calls.Load()) }

func (m *Mailer) write(ctx context.Context, db tenantdb.DBTX, kind, to string) error {
	n := int(m.calls.Add(1))
	_, err := db.Exec(ctx, `INSERT INTO mail_outbox (id, kind, "to", subject, "bodyHtml", "nextAttemptAt", "createdAt", "updatedAt")
		VALUES (gen_random_uuid(), $1, $2, $1, '<p>test</p>', now(), now(), now())`, kind, to)
	if err != nil {
		return err
	}
	if m.Hook != nil {
		return m.Hook(n)
	}
	return nil
}

// BookingEmail implementa booking.Mailer.
func (m *Mailer) BookingEmail(ctx context.Context, db tenantdb.DBTX, bookingID int64, kind booking.MailKind) error {
	return m.write(ctx, db, string(kind), fmt.Sprintf("booking-%d@test.local", bookingID))
}

// AdminsPending implementa booking.Mailer.
func (m *Mailer) AdminsPending(ctx context.Context, db tenantdb.DBTX, bookingIDs []int64) error {
	return m.write(ctx, db, "booking_pending_admin", "admins@test.local")
}

// Suggester è un booking.Suggester finto: restituisce Fixed, oppure, con
// Delay, aspetta Delay (o la fine del contesto) prima di rispondere.
type Suggester struct {
	Fixed []booking.Suggestion
	Delay time.Duration

	mu       sync.Mutex
	finished []time.Time
}

// Alternatives implementa booking.Suggester.
func (s *Suggester) Alternatives(ctx context.Context, db tenantdb.DBTX, req booking.Request) ([]booking.Suggestion, error) {
	defer func() {
		s.mu.Lock()
		s.finished = append(s.finished, time.Now())
		s.mu.Unlock()
	}()
	if s.Delay > 0 {
		// Una query vera, per verificare che la connessione resti valida.
		if _, err := db.Exec(ctx, "SELECT pg_sleep($1)", s.Delay.Seconds()); err != nil {
			return nil, err
		}
	}
	return s.Fixed, nil
}

// Finished restituisce gli istanti di fine delle chiamate.
func (s *Suggester) Finished() []time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]time.Time(nil), s.finished...)
}

// Notifier registra gli avvisi della lista d'attesa.
type Notifier struct {
	mu    sync.Mutex
	Calls []NotifierCall
}

// NotifierCall è un avviso.
type NotifierCall struct {
	EntryID   int64
	ExpiresAt time.Time
}

// WaitlistClaim implementa waitlist.Notifier.
func (n *Notifier) WaitlistClaim(_ context.Context, _ tenantdb.DBTX, entryID int64, expiresAt time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.Calls = append(n.Calls, NotifierCall{entryID, expiresAt})
	return nil
}
