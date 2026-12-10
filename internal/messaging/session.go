package messaging

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/danilorussosax/Cadenza-Booking-Rooms/internal/store/tenantdb"
)

// Sessione della chat (services/messaging/state.js della 1.x): stato e slot
// del wizard in chat_sessions, con scadenza dopo SessionTTL di inattività.

type chatSession struct {
	id        int32
	userID    *int32
	state     string
	slots     *Slots
	expiresAt *time.Time
	deletedAt *time.Time
}

func sessionFromRow(r tenantdb.ChatSession) *chatSession {
	s := &chatSession{id: r.ID, userID: r.UserId, expiresAt: r.ExpiresAt, deletedAt: r.DeletedAt}
	if r.State != nil {
		s.state = *r.State
	}
	if len(bytes.TrimSpace(r.Slots)) > 0 && !bytes.Equal(bytes.TrimSpace(r.Slots), []byte("null")) {
		var sl Slots
		if json.Unmarshal(r.Slots, &sl) == nil {
			s.slots = &sl
		}
	}
	return s
}

func (s *chatSession) save(ctx context.Context, q *tenantdb.Queries, now time.Time) error {
	var state *string
	if s.state != "" {
		state = &s.state
	}
	var slots []byte
	if s.slots != nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false) // JSON.stringify non sostituisce < > &
		if err := enc.Encode(s.slots); err != nil {
			return err
		}
		slots = bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	}
	return q.MessagingSessionSave(ctx, tenantdb.MessagingSessionSaveParams{
		UserID: s.userID, State: state, Slots: slots, ExpiresAt: s.expiresAt,
		DeletedAt: s.deletedAt, Now: now, ID: s.id,
	})
}

// loadSession è loadOrCreate della 1.x: anche una sessione cancellata
// logicamente (revoca del collegamento) si riprende e riparte vuota; una
// sessione scaduta si svuota.
func loadSession(ctx context.Context, q *tenantdb.Queries, channel, externalID string, userID int32, now time.Time) (*chatSession, error) {
	row, err := q.MessagingSessionByChat(ctx, tenantdb.MessagingSessionByChatParams{Channel: channel, ExternalId: externalID})
	if errors.Is(err, pgx.ErrNoRows) {
		uid := userID
		row, err = q.MessagingSessionInsert(ctx, tenantdb.MessagingSessionInsertParams{
			Channel: channel, ExternalID: externalID, UserID: &uid, Now: now,
		})
		if err != nil {
			return nil, err
		}
		return sessionFromRow(row), nil
	}
	if err != nil {
		return nil, err
	}
	s := sessionFromRow(row)
	if s.deletedAt != nil {
		uid := userID
		*s = chatSession{id: s.id, userID: &uid}
		return s, s.save(ctx, q, now)
	}
	changed := false
	if s.userID == nil && userID != 0 {
		uid := userID
		s.userID, changed = &uid, true
	}
	if s.expiresAt != nil && s.expiresAt.Before(now) {
		s.state, s.slots, s.expiresAt, changed = "", nil, nil, true
	}
	if changed {
		return s, s.save(ctx, q, now)
	}
	return s, nil
}

// persist è persist della 1.x: nuovo stato e slot; dentro il wizard la
// scadenza si sposta di ttl, fuori si azzera.
func (s *chatSession) persist(ctx context.Context, q *tenantdb.Queries, p *sessionPatch, ttl time.Duration, now time.Time) error {
	wasEmpty := s.state == "" && s.slots == nil && s.expiresAt == nil
	s.state, s.slots = p.State, p.Slots
	if s.state != "" {
		exp := now.Add(ttl)
		s.expiresAt = &exp
	} else {
		s.expiresAt = nil
	}
	if wasEmpty && s.state == "" && s.slots == nil {
		return nil // Sequelize non scrive una riga senza modifiche
	}
	return s.save(ctx, q, now)
}

func (s *chatSession) currentSlots() Slots {
	if s.slots == nil {
		return Slots{}
	}
	return *s.slots
}
