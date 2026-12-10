-- Notifiche email delle prenotazioni (internal/mail): letture del contesto dei
-- modelli e scrittura in mail_outbox, come services/emailService.js della 1.x.
--
-- Le tabelle paranoid della 1.x (bookings, users, rooms, buildings,
-- institutes) escludono le righe con "deletedAt" valorizzato, anche dentro gli
-- include facoltativi di Sequelize (filtro nella clausola ON della LEFT JOIN).

-- name: MailBookingForEmail :one
-- loadFull di services/bookingLifecycle.js: la prenotazione con proprietario
-- (solo i campi caricati dalla 1.x: niente matricola) e aula con edificio.
-- Proprietario, aula ed edificio cancellati valgono NULL, come nella 1.x.
SELECT
  b.id, b."startTime", b."endTime", b.purpose, b.type,
  b."cancelReason", b."recurrenceId",
  u.id AS user_id, u."firstName" AS user_first_name, u."lastName" AS user_last_name,
  u.email AS user_email, u."emailNotifications" AS user_email_notifications,
  u."notifyOnConfirmation" AS user_notify_on_confirmation,
  u."notifyOnCancellation" AS user_notify_on_cancellation,
  r.id AS room_id, r.name AS room_name, r.floor AS room_floor,
  r.capacity AS room_capacity, r."requireCheckIn" AS room_require_check_in,
  bd.id AS building_id, bd.name AS building_name,
  bd."checkInDefault" AS building_check_in_default
FROM bookings b
LEFT JOIN users u ON u.id = b."userId" AND u."deletedAt" IS NULL
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bd ON bd.id = r."buildingId" AND bd."deletedAt" IS NULL
WHERE b.id = @id AND b."deletedAt" IS NULL;

-- name: MailInstitute :one
-- Institute.findOne({ order: [['id', 'ASC']] }) di buildBookingContext.
SELECT name, copyright, timezone
FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id ASC
LIMIT 1;

-- name: MailTemplateByKind :one
-- getTemplate della 1.x: il modello personalizzato dall'admin, se c'è.
SELECT subject, "bodyHtml", "isEnabled"
FROM mail_templates
WHERE kind = @kind
LIMIT 1;

-- name: MailSettingsRow :one
-- MailSettings.findByPk(1) di loadConfig: replyTo e soglia anti-flapping.
SELECT "isEnabled", host, "replyTo", "throttlePerRecipientPerHour"
FROM mail_settings
WHERE id = 1;

-- name: MailActiveAdmins :many
-- notifyAdminsOfPendingBooking di services/bookingPolicy.js: admin attivi.
-- La 1.x non ordina; qui per id, l'ordine di inserimento.
SELECT id, "firstName", "lastName", email, "emailNotifications"
FROM users
WHERE role = 'admin' AND "isActive" = true AND "deletedAt" IS NULL
ORDER BY id ASC;

-- name: MailRecipientBounced :one
-- Filtro bounce di enqueueMail: il destinatario è un utente con hard-bounce.
SELECT EXISTS (
  SELECT 1 FROM users
  WHERE email = @recipient AND "emailBouncedAt" IS NOT NULL AND "deletedAt" IS NULL
) AS bounced;

-- name: MailRecipientRecentCount :one
-- Filtro throttle di enqueueMail: mail in coda più quelle inviate dopo @since
-- (un'ora fa) allo stesso destinatario.
SELECT count(*)::int AS n
FROM mail_outbox
WHERE "to" = @recipient
  AND (status = 'pending' OR (status = 'sent' AND "sentAt" >= @since));

-- name: MailEnqueue :execrows
-- MailOutbox.create di enqueueMail: riga "pending", 0 tentativi su 5, invio
-- immediato. Una chiave di idempotenza già presente non scrive nulla (0 righe)
-- e, a differenza dell'errore di unicità, non interrompe la transazione.
INSERT INTO mail_outbox (
  id, kind, "to", subject, "bodyHtml", "replyTo", priority, "idempotencyKey",
  status, attempts, "maxAttempts", "nextAttemptAt", "createdAt", "updatedAt"
) VALUES (
  gen_random_uuid(), @kind, @recipient, @subject, @body_html, @reply_to, @priority,
  @idempotency_key, 'pending', 0, 5, @now, @now, @now
)
ON CONFLICT ("idempotencyKey") DO NOTHING;
