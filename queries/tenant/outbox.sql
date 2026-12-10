-- Worker di invio delle mail (internal/outbox): prelievo e aggiornamento delle
-- righe di mail_outbox come services/mailOutboxScheduler.js della 1.x, più la
-- pulizia delle righe inviate di services/retentionScheduler.js.
--
-- Il "lease" di una riga è quello della 1.x: dentro un'unica istruzione si
-- bloccano le righe dovute con FOR UPDATE SKIP LOCKED e si sposta
-- "nextAttemptAt" avanti di qualche minuto, così né un'altra istanza Go né un
-- worker 1.x sullo stesso database la riprendono finché il lease non scade.
-- Il nuovo "nextAttemptAt" fa anche da gettone: gli aggiornamenti successivi
-- valgono solo se la riga è ancora pending con quel valore, cioè se nessun
-- altro l'ha ripresa dopo la scadenza del lease.

-- name: OutboxClaim :many
-- claimBatch + MailOutbox.update({ nextAttemptAt: now + 5 min }) della 1.x:
-- fino a @batch righe pending dovute, per priorità e poi per scadenza.
-- previous_attempt_at è la scadenza originale, da ripristinare se la riga
-- torna disponibile senza tentativi (arresto del worker).
WITH due AS (
  SELECT o.id, o."nextAttemptAt"
  FROM mail_outbox o
  WHERE o.status = 'pending' AND o."nextAttemptAt" <= @now
  ORDER BY o.priority ASC, o."nextAttemptAt" ASC
  LIMIT sqlc.arg(batch)::int
  FOR UPDATE SKIP LOCKED
)
UPDATE mail_outbox m
SET "nextAttemptAt" = @lease_until, "updatedAt" = @now
FROM due
WHERE m.id = due.id
RETURNING m.id, m.kind, m."to", m.subject, m."bodyHtml", m."replyTo", m.priority,
  m.attempts, m."maxAttempts", due."nextAttemptAt" AS previous_attempt_at;

-- name: OutboxMarkSent :execrows
-- Invio riuscito: status 'sent', sentAt, lastError azzerato.
UPDATE mail_outbox
SET "updatedAt" = @now, status = 'sent', "sentAt" = @now, "lastError" = NULL
WHERE id = @id AND status = 'pending' AND "nextAttemptAt" = @lease_until;

-- name: OutboxMarkFailed :execrows
-- Invio fallito: tentativi, stato ('pending' per un nuovo tentativo, 'dead'
-- dopo maxAttempts o per hard bounce), prossima scadenza e ultimo errore.
UPDATE mail_outbox
SET attempts = @attempts, status = @status, "nextAttemptAt" = @next_attempt_at,
  "lastError" = @last_error, "updatedAt" = @now
WHERE id = @id AND status = 'pending' AND "nextAttemptAt" = @lease_until;

-- name: OutboxRelease :execrows
-- Riga prelevata ma non tentata (arresto ordinato): torna disponibile con la
-- scadenza originale, senza contare un tentativo.
UPDATE mail_outbox
SET "nextAttemptAt" = @previous_attempt_at, "updatedAt" = @now
WHERE id = @id AND status = 'pending' AND "nextAttemptAt" = @lease_until;

-- name: OutboxMarkUserBounced :execrows
-- Hard bounce: User.update({ emailBouncedAt, emailBouncedReason }) sugli
-- utenti non cancellati con quell'indirizzo e non già segnati.
UPDATE users
SET "updatedAt" = @now, "emailBouncedAt" = @now, "emailBouncedReason" = @reason
WHERE email = @email AND "emailBouncedAt" IS NULL AND "deletedAt" IS NULL;

-- name: OutboxPruneSent :execrows
-- pruneMailOutbox della 1.x: elimina le righe 'sent' più vecchie della
-- retention. Le righe 'dead' restano per l'ispezione dell'admin.
DELETE FROM mail_outbox
WHERE status = 'sent' AND "sentAt" < @cutoff;

-- name: OutboxMailSettings :one
-- MailSettings.findByPk(1) di readConfig: configurazione SMTP dell'istituto.
SELECT "isEnabled", host, port, secure, username, "passwordEncrypted",
  "fromAddress", "fromName", "replyTo"
FROM mail_settings
WHERE id = 1;
