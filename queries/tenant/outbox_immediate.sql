-- Invio immediato delle mail di sicurezza dal core (internal/outbox,
-- Immediate): sendSecurityEmail della 1.x prova l'SMTP subito e, se fallisce,
-- lascia la mail in coda. La riga appena accodata si preleva con lo stesso
-- lease del worker, così il worker non la spedisce una seconda volta.

-- name: OutboxClaimOne :one
-- Preleva una sola riga pending dovuta, se nessun altro l'ha già presa.
WITH due AS (
  SELECT o.id, o."nextAttemptAt"
  FROM mail_outbox o
  WHERE o.id = @id AND o.status = 'pending' AND o."nextAttemptAt" <= @now
  FOR UPDATE SKIP LOCKED
)
UPDATE mail_outbox m
SET "nextAttemptAt" = @lease_until, "updatedAt" = @now
FROM due
WHERE m.id = due.id
RETURNING m.id, m.kind, m."to", m.subject, m."bodyHtml", m."replyTo", m.priority,
  m.attempts, m."maxAttempts", due."nextAttemptAt" AS previous_attempt_at;

-- name: OutboxDeleteDelivered :execrows
-- Invio sincrono riuscito: come nella 1.x la mail di sicurezza consegnata
-- subito non lascia righe (né il codice 2FA o il link di reset a riposo).
DELETE FROM mail_outbox
WHERE id = @id AND status = 'pending' AND "nextAttemptAt" = @lease_until;
