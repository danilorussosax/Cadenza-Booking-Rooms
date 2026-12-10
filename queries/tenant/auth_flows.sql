-- Flussi di autenticazione oltre al login (internal/api/authapi):
-- registrazione, 2FA, cambio e reset della password, token iCal, foto del
-- profilo. Replicano backend/routes/auth.js, services/authSecurity.js e
-- services/twoFaFlow.js della 1.x. Prefisso "AuthFlow" per non collidere con
-- le query di auth.sql e delle altre aree. Gli utenti con "deletedAt"
-- (paranoid nella 1.x) non esistono per l'applicazione.

-- name: AuthFlowCreateUser :one
-- POST /register → User.create: gli altri campi prendono i default dello
-- schema, gli stessi del modello Sequelize.
INSERT INTO users (
  email, "passwordHash", "firstName", "lastName", matricola, "courseId",
  role, status, "createdAt", "updatedAt"
) VALUES (
  @email, @password_hash, @first_name, @last_name, @matricola, @course_id,
  @role, @status, @now, @now
)
RETURNING *;

-- name: AuthFlowUserForUpdate :one
-- mutateUser: User.findByPk con lock FOR UPDATE nella transazione.
SELECT * FROM users
WHERE id = @id AND "deletedAt" IS NULL
FOR UPDATE;

-- name: AuthFlowChangePassword :one
-- POST /change-password: nuova password, revoca dei JWT emessi
-- (tokenVersion + 1) e della sfida 2FA in corso.
UPDATE users SET
  "passwordHash" = @password_hash,
  "tokenVersion" = "tokenVersion" + 1,
  "twoFaChallenge" = NULL,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AuthFlowSaveTwoFA :one
-- verifyFactor / manageFactor: scrive lo stato 2FA calcolato (sfida,
-- codici di recupero, attivazione). I JSON arrivano già serializzati come
-- JSON.stringify; NULL azzera la colonna.
UPDATE users SET
  "twoFaChallenge" = sqlc.narg(challenge)::json,
  "twoFaRecoveryCodes" = sqlc.narg(recovery_codes)::json,
  "twoFaEnabled" = @enabled,
  "twoFaActivatedAt" = sqlc.narg(activated_at)::pg_catalog.timestamptz,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AuthFlowSetIcalToken :one
-- GET/POST /ical-token: salva solo l'hash SHA-256 del token. Con
-- only_if_missing la scrittura avviene solo se l'utente non ha ancora un
-- token (GET: il token esistente non è recuperabile).
UPDATE users SET
  "icalTokenHash" = @token_hash,
  "updatedAt" = @now
WHERE id = @id
  AND "deletedAt" IS NULL
  AND (NOT @only_if_missing::boolean OR "icalTokenHash" IS NULL)
RETURNING id;

-- name: AuthFlowSetProfilePhoto :one
-- POST/DELETE /me/photo: URL della foto (NULL la toglie).
UPDATE users SET
  "profilePhotoUrl" = @photo_url,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: AuthFlowRecentResetTokens :one
-- forgot-password: token creati per l'utente da @since (un'ora fa), di
-- qualunque scopo, come PasswordResetToken.count della 1.x.
SELECT count(*)::int AS n
FROM password_reset_tokens
WHERE "userId" = @user_id AND "createdAt" >= @since;

-- name: AuthFlowInsertResetToken :exec
-- forgot-password: PasswordResetToken.create con purpose 'reset' (default).
INSERT INTO password_reset_tokens (
  "userId", "tokenHash", "expiresAt", "usedAt", "requestIp", "requestUserAgent", purpose, "createdAt"
) VALUES (
  @user_id, @token_hash, @expires_at, NULL, @request_ip, @request_user_agent, 'reset', @now
);

-- name: AuthFlowResetTokenByHash :one
-- GET /reset-password/:token/validate: PasswordResetToken.findOne.
SELECT * FROM password_reset_tokens
WHERE "tokenHash" = @token_hash;

-- name: AuthFlowResetTokenForUpdate :one
-- resetPassword: il token con lock FOR UPDATE (un solo uso anche con due
-- richieste concorrenti).
SELECT * FROM password_reset_tokens
WHERE "tokenHash" = @token_hash
FOR UPDATE;

-- name: AuthFlowResetPassword :exec
-- resetPassword: nuova password, revoca dei JWT e della sfida 2FA, sblocco
-- dell'account (l'utente ha dimostrato di possedere la casella).
UPDATE users SET
  "passwordHash" = @password_hash,
  "tokenVersion" = "tokenVersion" + 1,
  "twoFaChallenge" = NULL,
  "failedLoginAttempts" = 0,
  "lockedUntil" = NULL,
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL;

-- name: AuthFlowMarkResetTokenUsed :exec
-- resetPassword: il token diventa monouso.
UPDATE password_reset_tokens SET "usedAt" = @now WHERE id = @id;
