package loan

// Lavoro pianificato sui prestiti (tickLoans di services/reminderScheduler.js
// della 1.x): promemoria due giorni prima della scadenza e segnalazione dei
// prestiti scaduti. Il worker lo chiama a ogni giro del job "reminder" per
// ciascun istituto; qui c'è solo la logica, senza pianificazione.

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Kind delle mail del job.
const (
	MailReminder = "loan_reminder"
	MailOverdue  = "loan_overdue"
)

// ReminderDaysAhead è LOAN_REMINDER_DAYS_AHEAD della 1.x: il promemoria
// parte per i prestiti che scadono fra domani e fra due giorni.
const ReminderDaysAhead = 2

// JobsResult riassume un giro di RunJobs.
type JobsResult struct {
	Reminded int // promemoria segnati (con o senza mail)
	Overdue  int // prestiti passati a "overdue"
}

// RunJobs esegue tickLoans della 1.x con "oggi" nel fuso dell'istituto
// (Today):
//
//   - promemoria: prestiti "active" con toDate fra domani e oggi +
//     ReminderDaysAhead, senza reminderSentAt → reminderSentAt e mail
//     loan_reminder (chi non ha più l'utente è solo segnato);
//   - scaduti: prestiti "active" con toDate prima di oggi, mai segnalati →
//     status "overdue", overdueNotifiedAt e mail loan_overdue.
//
// Ogni prestito è una transazione: marcatura e mail insieme, così un errore
// di accodamento lascia il prestito da riprovare al giro successivo (nella
// 1.x lo scaduto restava segnato senza mail). Un errore su un prestito non
// ferma gli altri ed è restituito alla fine. Il chiamante salta il giro se la
// posta dell'istituto è spenta, come la 1.x (emailEnabled).
func (s *Service) RunJobs(ctx context.Context, db interface {
	TxBeginner
	tenantdb.DBTX
}) (JobsResult, error) {
	var res JobsResult
	today := s.Today(ctx)
	q := tenantdb.New(db)
	due, err := q.LoanJobsReminderDue(ctx, tenantdb.LoanJobsReminderDueParams{
		FromDate: today.AddDate(0, 0, 1), ToDate: today.AddDate(0, 0, ReminderDaysAhead),
	})
	if err != nil {
		return res, err
	}
	var firstErr error
	keep := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for _, d := range due {
		var marked bool
		err := runOnce(ctx, db, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			at := s.Now()
			n, err := tenantdb.New(tx).LoanJobsMarkReminderSent(ctx, tenantdb.LoanJobsMarkReminderSentParams{At: &at, ID: d.ID})
			if err != nil || n == 0 {
				return err
			}
			marked = true
			if d.HasUser && s.notifier != nil {
				return s.notifier.LoanEmail(ctx, tx, d.ID, MailReminder)
			}
			return nil
		})
		keep(err)
		if err == nil && marked {
			res.Reminded++
		}
	}

	over, err := q.LoanJobsOverdueDue(ctx, today)
	if err != nil {
		return res, errors.Join(firstErr, err)
	}
	for _, d := range over {
		var marked bool
		err := runOnce(ctx, db, pgx.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			at := s.Now()
			n, err := tenantdb.New(tx).LoanJobsMarkOverdue(ctx, tenantdb.LoanJobsMarkOverdueParams{At: &at, ID: d.ID})
			if err != nil || n == 0 {
				return err
			}
			marked = true
			if d.HasUser && s.notifier != nil {
				return s.notifier.LoanEmail(ctx, tx, d.ID, MailOverdue)
			}
			return nil
		})
		keep(err)
		if err == nil && marked {
			res.Overdue++
		}
	}
	return res, firstErr
}
