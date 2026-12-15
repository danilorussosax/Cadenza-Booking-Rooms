// Package loan è il nucleo del prestito strumenti, senza HTTP: stati,
// transizioni, conflitti di periodo, quote e mail. Porta
// services/loanLifecycle.js e services/loanQuotaValidator.js della 1.x:
//
//   - Request apre una richiesta in una transazione SERIALIZABLE con retry:
//     conflitto di periodo sullo stesso strumento, quote dell'utente e
//     INSERT vedono la stessa istantanea, quindi di due richieste
//     concorrenti sullo stesso periodo ne passa una sola (l'altra, ritentata,
//     trova il conflitto: 409 LOAN_CONFLICT);
//   - Approve, Reject e Return sono UPDATE condizionati allo stato di
//     partenza (di due richieste concorrenti vince una sola), con la
//     diagnosi della 1.x quando nessuna riga cambia;
//   - Cancel è la cancellazione logica, condizionata allo stato per chi non
//     è admin.
//
// Le mail (loan_requested, loan_approved, loan_rejected, loan_returned)
// vanno in mail_outbox nella stessa transazione della transizione, in un
// SAVEPOINT: se l'accodamento fallisce la transizione resta valida (nella
// 1.x la mail è best-effort, dopo la risposta). Il Notifier predefinito è
// Mailer.
//
// Gli errori sono *apierror.Error con stati, codici e messaggi della 1.x.
package loan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/access"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/apierror"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/auth"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/tenancy"
)

// Stati del prestito (ENUM instrument_loans.status).
const (
	StatusRequested = "requested"
	StatusActive    = "active"
	StatusOverdue   = "overdue"
	StatusReturned  = "returned"
	StatusRejected  = "rejected"
)

// OccupyingStatuses sono gli stati in cui il prestito occupa lo strumento e
// conta per le quote contemporanee.
var OccupyingStatuses = []string{StatusRequested, StatusActive, StatusOverdue}

// IsOccupying dice se lo stato occupa lo strumento.
func IsOccupying(status string) bool { return slices.Contains(OccupyingStatuses, status) }

// Tipi di mail del prestito (mailTemplateDefaults.js).
const (
	MailRequested = "loan_requested"
	MailApproved  = "loan_approved"
	MailRejected  = "loan_rejected"
	MailReturned  = "loan_returned"
)

// Notifier accoda le mail del prestito sulla connessione o transazione
// ricevuta. Mailer è l'implementazione predefinita.
type Notifier interface {
	LoanEmail(ctx context.Context, db tenantdb.DBTX, loanID int32, kind string) error
}

// TxBeginner apre transazioni con livello di isolamento esplicito: lo
// soddisfano *pgxpool.Conn (la connessione del tenant della richiesta),
// *pgxpool.Pool e *pgx.Conn.
type TxBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Config configura il Service.
type Config struct {
	// Notifier accoda le mail; nil → nessuna mail.
	Notifier Notifier
	// Location è il fuso usato se il contesto non porta un tenant con il
	// suo fuso; nil → Europe/Rome (INSTITUTION_TZ predefinito della 1.x).
	Location *time.Location
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
	// Retry regola i tentativi delle transazioni SERIALIZABLE; zero →
	// DefaultRetry.
	Retry RetryPolicy
	// Logger riceve gli avvisi delle mail non accodate; nil → slog.Default().
	Logger *slog.Logger
}

// Service è il ciclo di vita del prestito. È sicuro per l'uso concorrente.
type Service struct {
	notifier Notifier
	loc      *time.Location
	now      func() time.Time
	retry    RetryPolicy
	log      *slog.Logger
}

var defaultLoc = func() *time.Location {
	l, err := time.LoadLocation(tenancy.DefaultTimeZone)
	if err != nil {
		panic("loan: fuso " + tenancy.DefaultTimeZone + " non disponibile: " + err.Error())
	}
	return l
}()

// New crea il servizio.
func New(cfg Config) *Service {
	s := &Service{notifier: cfg.Notifier, loc: cfg.Location, now: cfg.Now, retry: cfg.Retry, log: cfg.Logger}
	if s.loc == nil {
		s.loc = defaultLoc
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.retry == (RetryPolicy{}) {
		s.retry = DefaultRetry
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// Location è il fuso dell'istituto della richiesta: quello del tenant nel
// contesto, altrimenti quello della configurazione.
func (s *Service) Location(ctx context.Context) *time.Location {
	if t, ok := tenancy.FromContext(ctx); ok && t.TimeZone() != nil {
		return t.TimeZone()
	}
	return s.loc
}

// Now è l'istante corrente al millisecondo (le Date di JavaScript).
func (s *Service) Now() time.Time { return s.now().UTC().Truncate(time.Millisecond) }

// Today è la data di oggi nel fuso dell'istituto, a mezzanotte UTC (il
// valore delle colonne DATE).
func (s *Service) Today(ctx context.Context) time.Time {
	return DateOf(s.now().In(s.Location(ctx)))
}

// DateOf è la data di calendario di t (nel suo fuso) a mezzanotte UTC.
func DateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// IsOverdue è isOverdue della 1.x: un prestito "active" oltre la fine del
// giorno di toDate (nel fuso dell'istituto) è scaduto anche se lo scheduler
// non lo ha ancora marcato.
func IsOverdue(status string, toDate, today time.Time) bool {
	return status == StatusActive && DateOf(toDate).Before(today)
}

// DisplayStatus è lo stato mostrato al client (annotateStatus).
func DisplayStatus(status string, toDate, today time.Time) string {
	if IsOverdue(status, toDate, today) {
		return StatusOverdue
	}
	return status
}

// ---------------------------------------------------------------------------
// Errori
// ---------------------------------------------------------------------------

func notFound(msg string) error {
	return apierror.New(apierror.CodeNotFound, msg, apierror.WithStatus(http.StatusNotFound))
}

// MsgLoanNotFound e MsgInstrumentNotFound sono i 404 della 1.x.
const (
	MsgLoanNotFound       = "Prestito non trovato"
	MsgInstrumentNotFound = "Strumento non trovato"
)

func invalidDate(msg string) error { return apierror.New(apierror.CodeLoanInvalidDate, msg) }

func invalidState(msg string, status int) error {
	return apierror.New(apierror.CodeLoanInvalidState, msg, apierror.WithStatus(status))
}

// ---------------------------------------------------------------------------
// Richiesta
// ---------------------------------------------------------------------------

// RequestInput è una richiesta di prestito già passata dai validatori
// della rotta (instrumentId intero, date ISO 8601, note stringa o null).
type RequestInput struct {
	User         auth.User
	InstrumentID int64
	From, To     string
	// Notes: nil o "" → nessuna nota (notes || null).
	Notes *string
}

// Request apre una richiesta di prestito "requested" e restituisce il suo
// id. Le verifiche e il loro ordine sono quelli di request() della 1.x:
// date, strumento (esistenza, prestabilità, condizione), abilitazione per
// corso, poi nella transazione conflitto di periodo e quote.
func (s *Service) Request(ctx context.Context, db TxBeginner, in RequestInput) (int32, error) {
	loc := s.Location(ctx)
	start, okStart := ParseDate(in.From, loc)
	end, okEnd := ParseDate(in.To, loc)
	if !okStart || !okEnd {
		return 0, invalidDate("Date non valide")
	}
	if end.Before(start) {
		return 0, invalidDate("La data di restituzione deve essere successiva alla data di inizio")
	}
	today := s.Today(ctx)
	startOfDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if start.Before(startOfDay) {
		return 0, invalidDate("Non puoi richiedere un prestito nel passato")
	}

	dbtx, ok := db.(tenantdb.DBTX)
	if !ok {
		return 0, fmt.Errorf("loan: la connessione %T non esegue query", db)
	}
	if in.InstrumentID <= 0 || in.InstrumentID > math.MaxInt32 {
		return 0, notFound(MsgInstrumentNotFound)
	}
	instrumentID := int32(in.InstrumentID)
	instrument, err := tenantdb.New(dbtx).LoansInstrumentByID(ctx, instrumentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, notFound(MsgInstrumentNotFound)
	}
	if err != nil {
		return 0, err
	}
	if !instrument.IsLoanable {
		return 0, apierror.New(apierror.CodeInstrumentNotLoanable, "Strumento non disponibile per il prestito")
	}
	if c := string(instrument.Condition); c == "fuori_uso" || c == "da_riparare" {
		return 0, apierror.New(apierror.CodeInstrumentNotLoanable, "Strumento non disponibile (condizione)")
	}
	if !in.User.IsAdmin() {
		allowed := CourseIDs(instrument.AllowedCourseIds)
		if len(allowed) > 0 && (in.User.CourseID == nil || *in.User.CourseID == 0 || !slices.Contains(allowed, float64(*in.User.CourseID))) {
			return 0, apierror.New(apierror.CodeInstrumentNotAllowedForCourse,
				"Il tuo corso non è abilitato a richiedere il prestito di questo strumento",
				apierror.WithStatus(http.StatusForbidden))
		}
	}

	from, to := DateOf(start.In(loc)), DateOf(end.In(loc))
	var notes *string
	if in.Notes != nil && *in.Notes != "" {
		notes = in.Notes
	}
	var id int32
	err = s.runSerializable(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		conflict, err := q.LoansConflict(ctx, tenantdb.LoansConflictParams{InstrumentID: instrumentID, FromDate: from, ToDate: to})
		if err != nil {
			return err
		}
		if conflict {
			return apierror.New(apierror.CodeLoanConflict, "Lo strumento è già impegnato nel periodo richiesto",
				apierror.WithStatus(http.StatusConflict))
		}
		if !in.User.IsAdmin() {
			issues, err := CheckQuotas(ctx, q, QuotaRequest{
				UserID: int32(in.User.ID), Role: in.User.Role, InstrumentID: instrumentID,
				Family: string(instrument.Family), From: from, To: to, Today: today,
			})
			if err != nil {
				return err
			}
			if len(issues) > 0 {
				return QuotaError(issues)
			}
		}
		id, err = q.LoansInsert(ctx, tenantdb.LoansInsertParams{
			InstrumentID: instrumentID, UserID: int32(in.User.ID), FromDate: from, ToDate: to,
			Notes: notes, Now: s.Now(),
		})
		if err != nil {
			return err
		}
		return s.notify(ctx, tx, id, MailRequested)
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// ---------------------------------------------------------------------------
// Transizioni
// ---------------------------------------------------------------------------

// Approve porta una richiesta in "active" (approvedBy = actor).
func (s *Service) Approve(ctx context.Context, db TxBeginner, id int32, actor auth.User) error {
	return s.decide(ctx, db, id, actor, StatusActive, MailApproved, "Stato non valido per l'approvazione")
}

// Reject porta una richiesta in "rejected" (approvedBy = actor).
func (s *Service) Reject(ctx context.Context, db TxBeginner, id int32, actor auth.User) error {
	return s.decide(ctx, db, id, actor, StatusRejected, MailRejected, "Stato non valido per il rifiuto")
}

func (s *Service) decide(ctx context.Context, db TxBeginner, id int32, actor auth.User, status, kind, msg string) error {
	return s.runTx(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		n, err := q.LoansDecide(ctx, tenantdb.LoansDecideParams{Status: status, ApprovedBy: int32(actor.ID), Now: s.Now(), ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := q.LoansByID(ctx, id); errors.Is(err, pgx.ErrNoRows) {
				return notFound(MsgLoanNotFound)
			} else if err != nil {
				return err
			}
			return invalidState(msg, http.StatusBadRequest)
		}
		return s.notify(ctx, tx, id, kind)
	})
}

// Return registra la restituzione di un prestito "active" o "overdue". Il
// controllo di proprietà resta alla rotta.
func (s *Service) Return(ctx context.Context, db TxBeginner, id int32) error {
	return s.runTx(ctx, db, func(ctx context.Context, tx pgx.Tx) error {
		q := tenantdb.New(tx)
		n, err := q.LoansReturn(ctx, tenantdb.LoansReturnParams{Now: s.Now(), ID: id})
		if err != nil {
			return err
		}
		if n == 0 {
			cur, err := q.LoansByID(ctx, id)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err == nil && string(cur.Status) == StatusReturned {
				return apierror.New(apierror.CodeLoanAlreadyReturned, "Prestito già restituito")
			}
			return invalidState("Stato non valido per la restituzione", http.StatusBadRequest)
		}
		return s.notify(ctx, tx, id, MailReturned)
	})
}

// Cancel cancella (logicamente) un prestito: l'admin in qualsiasi stato,
// gli altri solo la propria richiesta ancora "requested". status è lo
// stato letto dalla rotta prima del controllo di proprietà.
func (s *Service) Cancel(ctx context.Context, db tenantdb.DBTX, id int32, status string, actor auth.User) error {
	admin := access.Can(actor, access.LoansManage)
	if !admin && status != StatusRequested {
		return invalidState("Puoi cancellare solo richieste ancora in attesa", http.StatusBadRequest)
	}
	n, err := tenantdb.New(db).LoansCancel(ctx, tenantdb.LoansCancelParams{
		Now: s.Now(), ID: id, AnyState: admin, UserID: int32(actor.ID),
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return invalidState("Lo stato del prestito è cambiato", http.StatusConflict)
	}
	return nil
}

// notify accoda la mail in un SAVEPOINT: un errore annulla solo la mail.
// Gli errori di serializzazione e la cancellazione del contesto risalgono,
// perché la transazione va ritentata o abbandonata.
func (s *Service) notify(ctx context.Context, tx pgx.Tx, id int32, kind string) error {
	if s.notifier == nil {
		return nil
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err := s.notifier.LoanEmail(ctx, sp, id, kind); err != nil {
		_ = sp.Rollback(context.WithoutCancel(ctx))
		if IsRetryable(err) || ctx.Err() != nil {
			return err
		}
		s.log.WarnContext(ctx, "loan: mail del prestito non accodata", "kind", kind, "loan", id, "err", err)
		return nil
	}
	return sp.Commit(ctx)
}

// CourseIDs legge allowedCourseIds (colonna json): i soli numeri della
// lista, come li confronta includes() della 1.x (una stringa "3" non è il
// corso 3). Un valore che non è una lista vale lista vuota.
func CourseIDs(raw []byte) []float64 {
	return jsonNumbers(raw)
}
