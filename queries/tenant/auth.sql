-- Autenticazione (login, profilo, logout): le query di internal/api/authapi.
-- Replicano backend/services/authSession.js, authSecurity.js e
-- backend/routes/auth.js della 1.x. Prefisso "Auth" per non collidere con le
-- query delle altre aree. Gli utenti con "deletedAt" (paranoid nella 1.x)
-- non esistono per l'applicazione.

-- name: AuthUserByEmail :one
-- User.findOne({ where: { email } }): confronto esatto, case-sensitive come
-- in Postgres; chi chiama normalizza l'email.
SELECT * FROM users
WHERE email = @email AND "deletedAt" IS NULL
LIMIT 1;

-- name: AuthRecordFailedLogin :one
-- recordFailedAttempt: incrementa il contatore SOLO se l'email appartiene a
-- un utente con password locale (altrimenti chiunque potrebbe bloccare un
-- account solo OAuth). Raggiunta la soglia imposta "lockedUntil", altrimenti
-- lo lascia com'è. Un solo UPDATE atomico al posto di lettura + scrittura.
UPDATE users SET
  "failedLoginAttempts" = "failedLoginAttempts" + 1,
  "lockedUntil" = CASE
    WHEN "failedLoginAttempts" + 1 >= @max_failed::integer THEN @locked_until::pg_catalog.timestamptz
    ELSE "lockedUntil"
  END,
  "updatedAt" = @now
WHERE email = @email
  AND "deletedAt" IS NULL
  AND COALESCE("passwordHash", '') <> ''
RETURNING "failedLoginAttempts", "lockedUntil";

-- name: AuthClearFailedLogins :exec
-- clearFailedAttempts: azzera contatore e blocco solo se c'è qualcosa da
-- azzerare (come la 1.x, che altrimenti non scrive).
UPDATE users SET
  "failedLoginAttempts" = 0,
  "lockedUntil" = NULL,
  "updatedAt" = @now
WHERE id = @id
  AND "deletedAt" IS NULL
  AND ("failedLoginAttempts" > 0 OR "lockedUntil" IS NOT NULL);

-- name: AuthStartSession :one
-- startSession: aggiorna "lastLogin" (e "updatedAt", come save() di
-- Sequelize) e restituisce la riga aggiornata da serializzare.
UPDATE users SET
  "updatedAt" = @now,
  "lastLogin" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AuthSetTwoFAChallenge :one
-- issueAndSend → mutateUser: salva la sfida 2FA solo se l'utente è ancora
-- attivo e con la stessa tokenVersion (altrimenti nessuna riga).
UPDATE users SET
  "twoFaChallenge" = @challenge::json,
  "updatedAt" = @now
WHERE id = @id
  AND "deletedAt" IS NULL
  AND "isActive" IS TRUE
  AND "tokenVersion" = @token_version
RETURNING id;

-- name: AuthLogout :one
-- POST /logout → mutateUser: incrementa tokenVersion (revoca tutti i JWT
-- emessi) e scarta la sfida 2FA in corso. Nessuna riga = utente disattivato
-- o sessione già revocata (TOKEN_REVOKED).
UPDATE users SET
  "tokenVersion" = "tokenVersion" + 1,
  "twoFaChallenge" = NULL,
  "updatedAt" = @now
WHERE id = @id
  AND "deletedAt" IS NULL
  AND "isActive" IS TRUE
  AND "tokenVersion" = @token_version
RETURNING "tokenVersion";

-- name: AuthCourseByID :one
-- Course.findByPk (paranoid): il corso cancellato logicamente non esiste.
SELECT * FROM courses
WHERE id = @id AND "deletedAt" IS NULL;

-- name: AuthMatricolaTaken :one
-- PATCH /me: User.findOne({ where: { matricola } }).
SELECT EXISTS (
  SELECT 1 FROM users WHERE matricola = @matricola AND "deletedAt" IS NULL
) AS taken;

-- name: AuthUpdateProfile :one
-- PATCH /me: scrive i campi modificabili dall'utente, lo stato calcolato e il
-- ruolo (cambia solo per lo studente pending che si dichiara docente).
UPDATE users SET
  matricola = @matricola,
  "courseId" = @course_id,
  "firstName" = @first_name,
  "lastName" = @last_name,
  "emailNotifications" = @email_notifications,
  "notifyOnConfirmation" = @notify_on_confirmation,
  "notifyOnReminder" = @notify_on_reminder,
  "notifyOnCancellation" = @notify_on_cancellation,
  status = @status,
  role = @role,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AuthEnqueueMail :one
-- enqueueMail della 1.x (services/emailService.js): una riga "pending" di
-- mail_outbox che il worker invierà. Stessi default di MailOutbox.create.
INSERT INTO mail_outbox (
  id, kind, "to", subject, "bodyHtml", "replyTo", priority, "idempotencyKey",
  status, attempts, "maxAttempts", "nextAttemptAt", "createdAt", "updatedAt"
) VALUES (
  gen_random_uuid(), @kind, @recipient, @subject, @body_html, @reply_to, @priority, NULL,
  'pending', 0, 5, @now, @now, @now
)
RETURNING id;
