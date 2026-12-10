// Package waitlist porta la parte della lista d'attesa della 1.x che serve al
// ciclo di vita delle prenotazioni: quando uno slot si libera (annullo,
// rifiuto) il primo in coda viene avvisato e ha una finestra di tempo per
// confermare (notifyNextOnSlot di backend/services/waitlistService.js).
//
// Differenza voluta rispetto alla 1.x: la promozione gira nella stessa
// transazione dell'annullo invece che in una transazione propria dopo il
// commit. Così slot liberato, candidato avvisato e mail in outbox sono un
// unico fatto: se l'annullo fallisce o viene ritentato, nessuno resta avvisato
// per uno slot che non si è liberato.
package waitlist

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// DefaultClaimWindow è WAITLIST_CLAIM_MINUTES della 1.x (default 30).
const DefaultClaimWindow = 30 * time.Minute

// Slot è la fascia liberata (prenotazione annullata o voce scaduta).
type Slot struct {
	RoomID int64
	Start  time.Time
	End    time.Time
}

// Notifier accoda la mail "claim_waitlist" al candidato avvisato, nella
// transazione del chiamante (outbox). Nella 1.x è sendBookingEmail con
// kind 'claim_waitlist' ed extra { claimUrl: /waitlist/claim/<id>, expiresAt },
// inviata solo se la posta è attiva: l'implementazione rispetta le stesse
// condizioni e, se la posta è spenta, non scrive nulla.
type Notifier interface {
	WaitlistClaim(ctx context.Context, db tenantdb.DBTX, entryID int64, expiresAt time.Time) error
}

// Promoter avvisa il primo in coda. Il valore zero non è utilizzabile: usare New.
type Promoter struct {
	claimWindow time.Duration
	notifier    Notifier
	now         func() time.Time
}

// Config configura il Promoter.
type Config struct {
	// ClaimWindow è la finestra per confermare; 0 → DefaultClaimWindow.
	ClaimWindow time.Duration
	// Notifier accoda la mail al candidato; nil → nessuna mail (lo stato
	// della coda si aggiorna comunque, come nella 1.x con la posta spenta).
	Notifier Notifier
	// Now è l'orologio; nil → time.Now.
	Now func() time.Time
}

// New crea un Promoter.
func New(cfg Config) *Promoter {
	p := &Promoter{claimWindow: cfg.ClaimWindow, notifier: cfg.Notifier, now: cfg.Now}
	if p.claimWindow <= 0 {
		p.claimWindow = DefaultClaimWindow
	}
	if p.now == nil {
		p.now = time.Now
	}
	return p
}

// Promoted è la voce avvisata.
type Promoted struct {
	Entry tenantdb.BookingWaitlist
}

// NotifyNext avvisa il primo in coda per slot, dentro la transazione db
// (notifyNextOnSlot della 1.x). Restituisce nil, nil se nessuno è avvisabile.
//
// Regole, nell'ordine della 1.x:
//
//   - lock sull'aula (FOR UPDATE): due liberazioni dello stesso slot non
//     avvisano due persone;
//   - candidati: stessa aula, fascia sovrapposta allo slot, inizio nel
//     futuro, mai avvisati né chiusi, in ordine di posizione e di iscrizione;
//   - si salta chi non è attivo, chi trova lo slot già occupato da una
//     prenotazione confermata e chi si sovrappone a un altro avviso ancora
//     valido;
//   - il prescelto riceve notifiedAt = adesso ed expiresAt = adesso +
//     finestra, poi la mail tramite Notifier.
func (p *Promoter) NotifyNext(ctx context.Context, db tenantdb.DBTX, slot Slot) (*Promoted, error) {
	if slot.RoomID <= 0 || slot.Start.IsZero() || slot.End.IsZero() || slot.RoomID > maxInt32 {
		return nil, nil
	}
	q := tenantdb.New(db)
	roomID := int32(slot.RoomID)
	if err := q.WaitlistLockRoom(ctx, roomID); err != nil {
		return nil, fmt.Errorf("waitlist: lock aula: %w", err)
	}
	now := p.now()
	candidates, err := q.WaitlistCandidates(ctx, tenantdb.WaitlistCandidatesParams{
		RoomID:    roomID,
		StartTime: slot.Start,
		EndTime:   slot.End,
		Now:       now,
	})
	if err != nil {
		return nil, fmt.Errorf("waitlist: candidati: %w", err)
	}
	for _, c := range candidates {
		// candidate.user?.isActive della 1.x: utente assente o non attivo.
		if c.UserActive == nil || !*c.UserActive {
			continue
		}
		e := c.BookingWaitlist
		busy, err := q.WaitlistConfirmedOverlap(ctx, tenantdb.WaitlistConfirmedOverlapParams{
			RoomID: roomID, StartTime: e.StartTime, EndTime: e.EndTime,
		})
		if err != nil {
			return nil, fmt.Errorf("waitlist: slot occupato: %w", err)
		}
		if busy {
			continue
		}
		claimed, err := q.WaitlistPendingClaimOverlap(ctx, tenantdb.WaitlistPendingClaimOverlapParams{
			RoomID: roomID, StartTime: e.StartTime, EndTime: e.EndTime, Now: now,
		})
		if err != nil {
			return nil, fmt.Errorf("waitlist: avvisi in corso: %w", err)
		}
		if claimed {
			continue
		}
		updated, err := q.WaitlistMarkNotified(ctx, tenantdb.WaitlistMarkNotifiedParams{
			ID: e.ID, Now: now, ExpiresAt: now.Add(p.claimWindow),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("waitlist: avviso: %w", err)
		}
		if p.notifier != nil {
			if err := p.notifier.WaitlistClaim(ctx, db, int64(updated.ID), *updated.ExpiresAt); err != nil {
				return nil, fmt.Errorf("waitlist: mail al candidato: %w", err)
			}
		}
		return &Promoted{Entry: updated}, nil
	}
	return nil, nil
}

const maxInt32 = 1<<31 - 1
