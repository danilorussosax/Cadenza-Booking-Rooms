-- Gestione degli utenti da parte dell'admin (internal/api/usersapi):
-- backend/routes/users.js e backend/routes/usersOverview.js della 1.x.
--
-- users, courses, contract_types e bookings sono paranoid nella 1.x: le
-- righe con "deletedAt" non esistono per l'applicazione, salvo dove la 1.x
-- chiede paranoid: false (import CSV, tipi di contratto dell'override).
-- monte_ore_proposals e password_reset_tokens non sono paranoid.

-- ---------------------------------------------------------------------------
-- Letture
-- ---------------------------------------------------------------------------

-- name: UsersAdminList :many
-- GET /api/users: filtri ?role, ?active, ?status (NULL = nessun filtro; più
-- valori dello stesso parametro valgono come IN, come Sequelize con un
-- array). Ordine per cognome, poi id: la 1.x ordina solo per cognome e a
-- parità l'ordine dipende dal piano di esecuzione.
SELECT * FROM users
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('roles')::text[] IS NULL OR role::text = ANY(sqlc.narg('roles')::text[]))
  AND (sqlc.narg('is_active')::bool IS NULL OR "isActive" = sqlc.narg('is_active')::bool)
  AND (sqlc.narg('statuses')::text[] IS NULL OR status::text = ANY(sqlc.narg('statuses')::text[]))
ORDER BY "lastName" ASC, id ASC
LIMIT sqlc.arg('lim')::int OFFSET sqlc.arg('off')::int;

-- name: UsersAdminCount :one
-- X-Total-Count di GET /api/users: stessi filtri di UsersAdminList.
SELECT count(*)::int AS n FROM users
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('roles')::text[] IS NULL OR role::text = ANY(sqlc.narg('roles')::text[]))
  AND (sqlc.narg('is_active')::bool IS NULL OR "isActive" = sqlc.narg('is_active')::bool)
  AND (sqlc.narg('statuses')::text[] IS NULL OR status::text = ANY(sqlc.narg('statuses')::text[]));

-- name: UsersAdminCoursesByIDs :many
-- Include "course" degli utenti: corsi non cancellati fra quelli indicati.
SELECT * FROM courses
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: UsersAdminPendingCount :one
-- GET /api/users/pending/count: docenti in attesa di approvazione.
SELECT count(*)::int AS n FROM users
WHERE status = 'pending' AND role = 'docente' AND "deletedAt" IS NULL;

-- name: UsersAdminExport :many
-- GET /api/users/export.csv: utenti con il codice del corso (corso
-- cancellato → nessun codice), per cognome e nome.
SELECT u.email, u."lastName", u."firstName", u.role, u.matricola, u.status, u."isActive",
       c.code AS course_code
FROM users u
LEFT JOIN courses c ON c.id = u."courseId" AND c."deletedAt" IS NULL
WHERE u."deletedAt" IS NULL
ORDER BY u."lastName" ASC, u."firstName" ASC, u.id ASC;

-- name: UsersAdminByIDForUpdate :one
-- User.findByPk dentro una transazione di modifica: la riga resta bloccata
-- fino al commit, così due modifiche concorrenti non si sovrascrivono.
SELECT * FROM users WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: UsersAdminByIDs :many
-- User.findAll({ where: { id: ids } }) dell'invio dei link in blocco.
SELECT * FROM users
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL
ORDER BY id;

-- name: UsersAdminMatricolaTaken :one
-- POST /api/users: User.findOne({ where: { matricola } }).
SELECT EXISTS (
  SELECT 1 FROM users WHERE matricola = @matricola AND "deletedAt" IS NULL
) AS taken;

-- name: UsersAdminLockAdminChanges :exec
-- Mette in fila, fino al commit, le operazioni che possono togliere un admin
-- (lock advisory di transazione, per database). Due richieste che tolgono
-- ciascuna un admin diverso non possono più passare entrambe lasciando
-- l'istituto senza admin: la seconda conta gli admin dopo il commit della
-- prima. Chi lo prende ha già bloccato le righe degli utenti che modifica,
-- quindi l'ordine dei lock è sempre righe → advisory e non ci sono stalli.
-- Stessa chiave di services/adminLockout.js della 1.23.2 (che però prende il
-- lock prima delle righe): 1.x e 2.0 non vanno fatte scrivere insieme sullo
-- stesso database, il passaggio di un istituto è un taglio netto.
SELECT pg_advisory_xact_lock(hashtext('cadenza:admin-lockout'));

-- name: UsersAdminCountOtherActiveAdmins :one
-- checkAdminLockout: admin attivi e approvati diversi dall'utente indicato.
SELECT count(*)::int AS n FROM users
WHERE role = 'admin' AND "isActive" = true AND status = 'approved'
  AND id <> @id AND "deletedAt" IS NULL;

-- name: UsersAdminCountActiveAdmins :one
-- POST /api/users/bulk-delete: admin attivi e approvati, fra gli id
-- indicati (ids non NULL) o in tutto (ids NULL).
SELECT count(*)::int AS n FROM users
WHERE role = 'admin' AND "isActive" = true AND status = 'approved' AND "deletedAt" IS NULL
  AND (sqlc.narg('ids')::int[] IS NULL OR id = ANY(sqlc.narg('ids')::int[]));

-- name: UsersAdminLockUsers :exec
-- POST /api/users/bulk-delete: blocca, in ordine di id, gli utenti da
-- cancellare prima del lock advisory (vedi UsersAdminLockAdminChanges).
SELECT id FROM users
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL
ORDER BY id
FOR UPDATE;

-- ---------------------------------------------------------------------------
-- Scritture sull'utente
-- ---------------------------------------------------------------------------

-- name: UsersAdminInsert :one
-- POST /api/users: User.create con i default del modello per i campi non
-- indicati. createdAt e updatedAt coincidono, come in Sequelize.
INSERT INTO users (
  email, "passwordHash", "firstName", "lastName", role, status, matricola, "courseId",
  "isActive", "contractType", "monteOreAnnualHoursOverride", "monteOreBypassDayConstraint",
  "monteOreOverrideReason", "createdAt", "updatedAt"
) VALUES (
  @email, sqlc.narg('password_hash'), @first_name, @last_name, @role::enum_users_role,
  @status::enum_users_status, sqlc.narg('matricola'), sqlc.narg('course_id'), @is_active,
  sqlc.narg('contract_type'), sqlc.narg('hours_override'), @bypass_day_constraint,
  sqlc.narg('override_reason'), @now, @now
)
RETURNING *;

-- name: UsersAdminSave :one
-- user.save()/user.update() della 1.x: scrive tutti i campi modificabili
-- dalle rotte admin con i valori già calcolati. Chi chiama la usa solo se
-- almeno un campo cambia (Sequelize non scrive nulla, nemmeno updatedAt,
-- quando nessun valore cambia).
UPDATE users SET
  "firstName" = @first_name,
  "lastName" = @last_name,
  matricola = sqlc.narg('matricola'),
  "courseId" = sqlc.narg('course_id'),
  "isActive" = sqlc.narg('is_active'),
  role = @role::enum_users_role,
  status = @status::enum_users_status,
  "passwordHash" = sqlc.narg('password_hash'),
  "tokenVersion" = @token_version,
  "emailBouncedAt" = sqlc.narg('email_bounced_at'),
  "emailBouncedReason" = sqlc.narg('email_bounced_reason'),
  "contractType" = sqlc.narg('contract_type'),
  "monteOreAnnualHoursOverride" = sqlc.narg('hours_override'),
  "monteOreBypassDayConstraint" = @bypass_day_constraint,
  "monteOreOverrideReason" = sqlc.narg('override_reason'),
  "monteOreOverrideSetAt" = sqlc.narg('override_set_at'),
  "monteOreOverrideSetBy" = sqlc.narg('override_set_by'),
  "monteOreSubmissionAllowedUntil" = sqlc.narg('submission_allowed_until'),
  "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- name: UsersAdminBulkSetStatus :execrows
-- POST /api/users/bulk-approve: User.update({ status }, { where: { id, status:
-- 'pending' } }). Gli utenti cancellati non contano.
UPDATE users SET status = @status::enum_users_status, "updatedAt" = @now
WHERE id = ANY(sqlc.arg('ids')::int[]) AND status = 'pending' AND "deletedAt" IS NULL;

-- name: UsersAdminSetRoleStatus :one
-- POST /api/admin/users-overview/realign: target.save() con ruolo e stato.
UPDATE users SET role = @role::enum_users_role, status = @status::enum_users_status, "updatedAt" = @now
WHERE id = @id AND "deletedAt" IS NULL
RETURNING *;

-- ---------------------------------------------------------------------------
-- Cancellazione (services/removal.js, politica 'purge')
-- ---------------------------------------------------------------------------

-- name: UsersAdminProfilePhotos :many
-- Foto profilo degli utenti da cancellare, raccolte nella transazione.
SELECT "profilePhotoUrl" FROM users
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: UsersAdminPurgeBookings :execrows
-- Booking.destroy paranoid: solo deletedAt, updatedAt resta com'è.
UPDATE bookings SET "deletedAt" = @now
WHERE "userId" = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- name: UsersAdminDeleteProposals :execrows
-- MonteOreProposal.destroy (non paranoid): schedules, slot e variazioni
-- seguono con ON DELETE CASCADE.
DELETE FROM monte_ore_proposals WHERE "userId" = ANY(sqlc.arg('ids')::int[]);

-- name: UsersAdminSoftDelete :execrows
-- User.destroy paranoid: solo deletedAt.
UPDATE users SET "deletedAt" = @now
WHERE id = ANY(sqlc.arg('ids')::int[]) AND "deletedAt" IS NULL;

-- ---------------------------------------------------------------------------
-- Contratto del docente (services/teacherContractService.js)
-- ---------------------------------------------------------------------------

-- name: UsersAdminContractType :one
-- ContractType.findOne({ where: { code } }) (paranoid).
SELECT code, "requiresIndividualHours" FROM contract_types
WHERE code = @code AND "deletedAt" IS NULL
LIMIT 1;

-- name: UsersAdminContractTypeExists :one
-- ContractType.findOne({ where: { code }, paranoid: false }) dell'override
-- Monte Ore: valgono anche i tipi cancellati o disattivati.
SELECT EXISTS (SELECT 1 FROM contract_types WHERE code = @code) AS found;

-- name: UsersAdminActiveContractCodes :many
-- Codici dei tipi attivi per il messaggio d'errore dell'override. Come la
-- 1.x non ordina: l'ordine è quello fisico delle righe (scansione).
SELECT code FROM contract_types
WHERE "isActive" = true AND "deletedAt" IS NULL;

-- name: UsersAdminFlagProposals :exec
-- flagChangedPlans: le proposte inviate, approvate o generate del docente
-- vanno rivalidate.
UPDATE monte_ore_proposals SET
  "requiresRevalidation" = true,
  "revalidationReason" = 'Il contratto del docente è cambiato: il revisore deve rivalidare il piano.',
  "updatedAt" = @now
WHERE "userId" = @user_id AND status IN ('submitted', 'approved', 'generated');

-- ---------------------------------------------------------------------------
-- Link di primo accesso (services/auth/sendSetupLink.js)
-- ---------------------------------------------------------------------------

-- name: UsersAdminSetupLinkTTLDays :one
-- Institute.findOne({ order: [['id', 'ASC']] }).initialSetupLinkTtlDays.
SELECT "initialSetupLinkTtlDays" FROM institutes
WHERE "deletedAt" IS NULL
ORDER BY id ASC
LIMIT 1;

-- name: UsersAdminInvalidateResetTokens :exec
-- Un solo link valido alla volta: i token ancora attivi dello stesso scopo
-- diventano usati.
UPDATE password_reset_tokens SET "usedAt" = @now
WHERE "userId" = @user_id AND purpose = @purpose AND "usedAt" IS NULL AND "expiresAt" > @now;

-- name: UsersAdminInsertResetToken :exec
INSERT INTO password_reset_tokens (
  "userId", "tokenHash", "expiresAt", purpose, "requestIp", "requestUserAgent", "createdAt"
) VALUES (
  @user_id, @token_hash, @expires_at, @purpose, sqlc.narg('request_ip'),
  sqlc.narg('request_user_agent'), @now
);

-- ---------------------------------------------------------------------------
-- Import CSV/XLSX (services/users/csvImport.js)
-- ---------------------------------------------------------------------------

-- name: UsersAdminCourseCodes :many
-- Course.findAll({ attributes: ['id', 'code'] }) per la ricerca per codice.
SELECT id, code FROM courses WHERE "deletedAt" IS NULL ORDER BY id;

-- name: UsersAdminByEmailAnyState :one
-- User.findOne({ where: { email }, paranoid: false }).
SELECT * FROM users WHERE email = @email LIMIT 1;

-- name: UsersAdminImportUpdate :exec
-- existing.restore() + existing.update(...) dell'import: un utente
-- cancellato torna attivo con i dati del file. updatedAt cambia solo se
-- qualcosa cambia (changed = false → nessuna scrittura, come Sequelize).
UPDATE users SET
  "deletedAt" = NULL,
  "firstName" = @first_name,
  "lastName" = @last_name,
  role = @role::enum_users_role,
  matricola = sqlc.narg('matricola'),
  "courseId" = sqlc.narg('course_id'),
  status = @status::enum_users_status,
  "isActive" = @is_active,
  "updatedAt" = @now
WHERE id = @id;

-- ---------------------------------------------------------------------------
-- Panoramica gruppi M365 (routes/usersOverview.js)
-- ---------------------------------------------------------------------------

-- name: UsersAdminOAuthGroups :one
-- OAuthSettings.findOne({ where: { id: 1 } }): i nomi dei gruppi.
SELECT "groupStudenti", "groupDocenti", "groupAmministrazione", "groupDirezione"
FROM oauth_settings WHERE id = 1;

-- name: UsersAdminGroupRoleMaps :many
-- GroupRoleMap.findAll({ order: [['priority', 'ASC']] }).
SELECT "groupDisplayName", role::text AS role, priority FROM group_role_maps
ORDER BY priority ASC, id ASC;

-- name: UsersAdminOverview :many
-- GET /api/admin/users-overview: per cognome e nome.
SELECT id, email, "firstName", "lastName", role::text AS role, status::text AS status,
       "m365Groups", "isActive"
FROM users
WHERE "deletedAt" IS NULL
ORDER BY "lastName" ASC, "firstName" ASC, id ASC;
