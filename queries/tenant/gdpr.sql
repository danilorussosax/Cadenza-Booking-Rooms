-- Diritti GDPR dell'utente (backend/routes/gdpr.js della 1.x): consensi,
-- export dei dati personali (art. 20) e richiesta di cancellazione
-- (art. 17, services/removal.js removeUser con prepare di anonimizzazione).
-- Prefisso "Gdpr" per non collidere con le query delle altre aree.

-- name: GdprUser :one
-- User.findByPk (paranoid): il profilo dell'export.
SELECT * FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- name: GdprBookings :many
-- Booking.findAll({ where: { userId }, include room(id, name, floor) →
-- building(id, name), order: startTime DESC }). Aula ed edificio sono
-- paranoid: cancellati → include null (LEFT JOIN con deletedAt IS NULL).
SELECT b.id, b."startTime", b."endTime", b.type, b.purpose,
       b.status, b."createdAt",
       r.id AS room_id, r.name AS room_name, r.floor AS room_floor,
       bu.id AS building_id, bu.name AS building_name
FROM bookings b
LEFT JOIN rooms r ON r.id = b."roomId" AND r."deletedAt" IS NULL
LEFT JOIN buildings bu ON bu.id = r."buildingId" AND bu."deletedAt" IS NULL
WHERE b."userId" = $1 AND b."deletedAt" IS NULL
ORDER BY b."startTime" DESC;

-- name: GdprLoans :many
-- InstrumentLoan.findAll({ where: { userId }, include instrument(id, name,
-- family), order: createdAt DESC }). fromDate/toDate sono DATEONLY: testo.
SELECT l.id, l."fromDate"::text AS from_date, l."toDate"::text AS to_date,
       l.status::text AS status, l."createdAt",
       i.id AS instrument_id, i.name AS instrument_name, i.family AS instrument_family
FROM instrument_loans l
LEFT JOIN instruments i ON i.id = l."instrumentId" AND i."deletedAt" IS NULL
WHERE l."userId" = $1 AND l."deletedAt" IS NULL
ORDER BY l."createdAt" DESC;

-- name: GdprConsents :many
-- UserConsent.findAll({ where: { userId }, order: createdAt DESC }).
SELECT "consentType"::text AS consent_type, granted, "policyVersion", "createdAt"
FROM user_consents
WHERE "userId" = $1
ORDER BY "createdAt" DESC;

-- name: GdprAuditTrail :many
-- AuditLog.findAll({ where: { actorId }, order: createdAt DESC, limit: 500 }).
SELECT action, "targetType", "targetId", "statusCode", "createdAt"
FROM audit_log
WHERE "actorId" = $1
ORDER BY "createdAt" DESC
LIMIT 500;

-- name: GdprInsertConsent :one
-- UserConsent.create: storia append-only, createdAt = updatedAt.
INSERT INTO user_consents ("userId", "consentType", granted, "policyVersion", ip, "userAgent", "createdAt", "updatedAt")
VALUES (@user_id, sqlc.arg('consent_type')::"enum_user_consents_consentType", @granted, @policy_version, @ip, @user_agent, @now, @now)
RETURNING "consentType"::text AS consent_type, granted, "policyVersion", "createdAt";

-- name: GdprLockUser :one
-- User.count({ where: { id } }) di removeUser, con la riga bloccata: due
-- richieste di cancellazione concorrenti non anonimizzano due volte (la
-- seconda, dopo il commit della prima, non trova più l'utente).
SELECT "profilePhotoUrl" FROM users
WHERE id = $1 AND "deletedAt" IS NULL
FOR UPDATE;

-- name: GdprAnonymize :exec
-- prepare() della 1.x (user.update): identità sostituita, credenziali e
-- notifiche spente. L'email cambia, quindi il beforeUpdate azzera anche il
-- rimbalzo (emailBouncedAt/Reason).
UPDATE users SET
  email = @email,
  "firstName" = 'Utente',
  "lastName" = 'anonimizzato',
  "passwordHash" = NULL,
  matricola = NULL,
  "googleId" = NULL,
  "microsoftId" = NULL,
  "profilePhotoUrl" = NULL,
  "icalTokenHash" = NULL,
  "isActive" = false,
  "emailNotifications" = false,
  "notifyOnConfirmation" = false,
  "notifyOnReminder" = false,
  "notifyOnCancellation" = false,
  "emailBouncedAt" = NULL,
  "emailBouncedReason" = NULL,
  "updatedAt" = @now
WHERE id = @id;

-- name: GdprFutureBookings :many
-- disposeBookings 'cancel': le prenotazioni future ancora attive.
SELECT id FROM bookings
WHERE "userId" = @user_id
  AND "startTime" > @now
  AND status IN ('confirmed', 'pending_approval')
  AND "deletedAt" IS NULL
ORDER BY id;

-- name: GdprDeleteProposals :execrows
-- MonteOreProposal.destroy (non paranoid): schedules, slot e variazioni
-- seguono con ON DELETE CASCADE.
DELETE FROM monte_ore_proposals WHERE "userId" = $1;

-- name: GdprSoftDeleteUser :execrows
-- User.destroy paranoid: solo deletedAt.
UPDATE users SET "deletedAt" = @now WHERE id = @id AND "deletedAt" IS NULL;
