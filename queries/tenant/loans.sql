-- Prestito strumenti (internal/loan, internal/api/loansapi): backend/routes/
-- {instruments,instrumentLoans}.js, services/{loanLifecycle,
-- loanQuotaValidator,instrumentImporter,instrumentLoanEmail}.js della 1.x.
-- instruments e instrument_loans sono paranoid: le righe con "deletedAt" non
-- esistono per l'applicazione (tranne dove la 1.x usa paranoid: false).

-- name: LoansModuleEnabled :one
-- requireModuleEnabled('instrumentLoans'): il flag del primo istituto
-- (senza istituti il modulo è attivo).
SELECT "moduleInstrumentLoansEnabled" FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;

-- name: LoansInstitute :one
-- Institute.findOne({ order: [['id', 'ASC']] }) del PDF e delle mail.
SELECT name, city, copyright, timezone, "logoUrl" FROM institutes WHERE "deletedAt" IS NULL ORDER BY id ASC LIMIT 1;

-- ---------------------------------------------------------------------------
-- Strumenti
-- ---------------------------------------------------------------------------

-- name: LoansInstrumentsList :many
-- GET /api/instruments: filtri facoltativi (NULL = nessun filtro). q è già
-- il motivo di LIKE ('%testo%', senza escape come Op.like della 1.x).
SELECT * FROM instruments
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('families')::text[] IS NULL OR family::text = ANY(sqlc.narg('families')::text[]))
  AND (sqlc.narg('loanable')::bool IS NULL OR "isLoanable" = sqlc.narg('loanable')::bool)
  AND (sqlc.narg('q')::text IS NULL
       OR name LIKE sqlc.narg('q')::text OR code LIKE sqlc.narg('q')::text
       OR brand LIKE sqlc.narg('q')::text OR model LIKE sqlc.narg('q')::text)
ORDER BY family ASC, name ASC, id ASC;

-- name: LoansInstrumentsExport :many
-- exportInstruments: tutti gli strumenti per famiglia e nome.
SELECT * FROM instruments WHERE "deletedAt" IS NULL ORDER BY family ASC, name ASC, id ASC;

-- name: LoansOccupyingByInstruments :many
-- I prestiti che occupano gli strumenti della lista. La 1.x non ordina e
-- tiene l'ultimo letto per strumento; PostgreSQL li legge dall'indice
-- ("instrumentId", status), quindi vince lo stato più avanti nell'ENUM
-- (overdue, poi active, poi requested): qui lo stesso ordine, esplicito.
SELECT "instrumentId", status, "toDate" FROM instrument_loans
WHERE "instrumentId" = ANY(@ids::int[])
  AND status IN ('requested', 'active', 'overdue')
  AND "deletedAt" IS NULL
ORDER BY "instrumentId", status, (ctid::text::point)[0], (ctid::text::point)[1];

-- name: LoansInstrumentByID :one
SELECT * FROM instruments WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LoansInstrumentForUpdate :one
SELECT * FROM instruments WHERE id = $1 AND "deletedAt" IS NULL FOR UPDATE;

-- name: LoansInstrumentsByIDs :many
SELECT * FROM instruments WHERE id = ANY(@ids::int[]) AND "deletedAt" IS NULL;

-- name: LoansInstrumentCodeTaken :one
-- Il controllo del codice prima della creazione (findOne paranoid).
SELECT EXISTS (SELECT 1 FROM instruments WHERE code = @code AND "deletedAt" IS NULL);

-- name: LoansInstrumentInsert :one
INSERT INTO instruments (
  code, name, family, brand, model, "serialNumber", condition, "isLoanable",
  "allowedCourseIds", notes, "createdAt", "updatedAt"
) VALUES (
  sqlc.narg('code')::text, sqlc.arg('name')::text, sqlc.arg('family')::text::enum_instruments_family,
  sqlc.narg('brand')::text, sqlc.narg('model')::text, sqlc.narg('serial_number')::text,
  sqlc.arg('condition')::text::enum_instruments_condition, sqlc.arg('is_loanable')::bool,
  sqlc.arg('allowed_course_ids')::json, sqlc.narg('notes')::text,
  sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING *;

-- name: LoansInstrumentUpdate :one
-- Scrive tutti i campi modificabili (quelli invariati con il loro valore) e
-- toglie la cancellazione logica (restore dell'import).
UPDATE instruments SET
  code = sqlc.narg('code')::text,
  name = sqlc.arg('name')::text,
  family = sqlc.arg('family')::text::enum_instruments_family,
  brand = sqlc.narg('brand')::text,
  model = sqlc.narg('model')::text,
  "serialNumber" = sqlc.narg('serial_number')::text,
  condition = sqlc.arg('condition')::text::enum_instruments_condition,
  "isLoanable" = sqlc.arg('is_loanable')::bool,
  "allowedCourseIds" = sqlc.arg('allowed_course_ids')::json,
  notes = sqlc.narg('notes')::text,
  "photoUrl" = sqlc.narg('photo_url')::text,
  "deletedAt" = NULL,
  "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: LoansInstrumentSoftDelete :exec
-- instrument.destroy() (paranoid, sull'istanza: aggiorna anche updatedAt).
UPDATE instruments SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz WHERE id = @id AND "deletedAt" IS NULL;

-- name: LoansInstrumentsPhotos :many
-- Le foto degli strumenti di bulk-delete. ids come Number() della 1.x
-- (anche decimali: nessuna corrispondenza).
SELECT id, "photoUrl" FROM instruments
WHERE id::float8 = ANY(@ids::float8[]) AND "deletedAt" IS NULL;

-- name: LoansLoansSoftDeleteByInstruments :execrows
-- InstrumentLoan.destroy({ where }) paranoid: solo "deletedAt".
UPDATE instrument_loans SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE "instrumentId"::float8 = ANY(@ids::float8[]) AND "deletedAt" IS NULL;

-- name: LoansInstrumentsSoftDelete :execrows
UPDATE instruments SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id::float8 = ANY(@ids::float8[]) AND "deletedAt" IS NULL;

-- name: LoansInstrumentsSetLoanable :execrows
-- Instrument.update({ isLoanable }, { where }): conta le righe trovate.
UPDATE instruments SET "isLoanable" = @is_loanable, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id::float8 = ANY(@ids::float8[]) AND "deletedAt" IS NULL;

-- name: LoansInstrumentByCodeAny :one
-- Import: corrispondenza sul codice, anche fra gli strumenti cancellati.
SELECT * FROM instruments WHERE code = @code LIMIT 1;

-- name: LoansInstrumentByIdentityAny :one
-- Import: corrispondenza su nome, marca, modello e numero di serie (NULL =
-- NULL), anche fra gli strumenti cancellati.
SELECT * FROM instruments
WHERE name = @name
  AND brand IS NOT DISTINCT FROM sqlc.narg('brand')::text
  AND model IS NOT DISTINCT FROM sqlc.narg('model')::text
  AND "serialNumber" IS NOT DISTINCT FROM sqlc.narg('serial_number')::text
LIMIT 1;

-- ---------------------------------------------------------------------------
-- Prestiti: letture
-- ---------------------------------------------------------------------------

-- name: LoansByID :one
SELECT * FROM instrument_loans WHERE id = $1 AND "deletedAt" IS NULL;

-- name: LoansByUser :many
-- GET /api/loans/mine.
SELECT * FROM instrument_loans WHERE "userId" = $1 AND "deletedAt" IS NULL
ORDER BY "fromDate" DESC, id DESC;

-- name: LoansByInstrument :many
-- Storico nel dettaglio dello strumento: gli ultimi 20 per data d'inizio.
SELECT * FROM instrument_loans WHERE "instrumentId" = $1 AND "deletedAt" IS NULL
ORDER BY "fromDate" DESC, id DESC
LIMIT 20;

-- name: LoansAdminList :many
-- GET /api/loans: filtri facoltativi e paginazione.
SELECT * FROM instrument_loans
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('status')::text IS NULL OR status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('user_id')::bigint IS NULL OR "userId" = sqlc.narg('user_id')::bigint)
  AND (sqlc.narg('instrument_id')::bigint IS NULL OR "instrumentId" = sqlc.narg('instrument_id')::bigint)
ORDER BY "fromDate" DESC, id DESC
LIMIT @lim OFFSET @off;

-- name: LoansAdminCount :one
SELECT count(*) FROM instrument_loans
WHERE "deletedAt" IS NULL
  AND (sqlc.narg('status')::text IS NULL OR status::text = sqlc.narg('status')::text)
  AND (sqlc.narg('user_id')::bigint IS NULL OR "userId" = sqlc.narg('user_id')::bigint)
  AND (sqlc.narg('instrument_id')::bigint IS NULL OR "instrumentId" = sqlc.narg('instrument_id')::bigint);

-- name: LoansOverdue :many
-- GET /api/loans/overdue: già marcati overdue, o attivi oltre toDate.
SELECT * FROM instrument_loans
WHERE "deletedAt" IS NULL
  AND (status = 'overdue' OR (status = 'active' AND "toDate" < @today::date))
ORDER BY "toDate" ASC, id ASC;

-- name: LoansExpiring :many
-- GET /api/loans/expiring: attivi in scadenza fra oggi e il limite.
SELECT * FROM instrument_loans
WHERE "deletedAt" IS NULL AND status = 'active'
  AND "toDate" BETWEEN @today::date AND @until::date
ORDER BY "toDate" ASC, id ASC;

-- name: LoansUsersPublic :many
-- userPublicAttrs degli utenti dei prestiti (paranoid).
SELECT id, "firstName", "lastName", email, matricola, role FROM users
WHERE id = ANY(@ids::int[]) AND "deletedAt" IS NULL;

-- ---------------------------------------------------------------------------
-- Prestiti: ciclo di vita (internal/loan)
-- ---------------------------------------------------------------------------

-- name: LoansConflict :one
-- Un prestito che occupa lo strumento in un periodo che si sovrappone.
SELECT EXISTS (
  SELECT 1 FROM instrument_loans
  WHERE "instrumentId" = @instrument_id
    AND status IN ('requested', 'active', 'overdue')
    AND "fromDate" <= @to_date::date AND "toDate" >= @from_date::date
    AND "deletedAt" IS NULL
);

-- name: LoansInsert :one
INSERT INTO instrument_loans (
  "instrumentId", "userId", "fromDate", "toDate", status, notes, "createdAt", "updatedAt"
) VALUES (
  @instrument_id, @user_id, @from_date::date, @to_date::date, 'requested', sqlc.narg('notes')::text,
  sqlc.arg('now')::pg_catalog.timestamptz, sqlc.arg('now')::pg_catalog.timestamptz
)
RETURNING id;

-- name: LoansQuotasForRole :many
-- Le quote attive del ruolo. Nessun ordine nella 1.x: l'ordine fisico,
-- ctid, che decide il primo errore (come le quote delle prenotazioni).
SELECT * FROM instrument_loan_quotas
WHERE role::text = @role::text AND "isActive" AND "deletedAt" IS NULL
ORDER BY (ctid::text::point)[0], (ctid::text::point)[1];

-- name: LoansFamilyInstrumentIDs :many
SELECT id FROM instruments WHERE family::text = @family::text AND "deletedAt" IS NULL;

-- name: LoansCountOccupying :one
-- maxConcurrent: i prestiti dell'utente che occupano strumenti dell'ambito
-- (ids NULL = tutti).
SELECT count(*) FROM instrument_loans
WHERE "userId" = @user_id
  AND (sqlc.narg('ids')::int[] IS NULL OR "instrumentId" = ANY(sqlc.narg('ids')::int[]))
  AND status IN ('requested', 'active', 'overdue')
  AND "deletedAt" IS NULL;

-- name: LoansRecentPeriods :many
-- maxDaysPerYear: i periodi dei prestiti non rifiutati dell'ambito che
-- finiscono da un anno a questa parte.
SELECT "fromDate", "toDate" FROM instrument_loans
WHERE "userId" = @user_id
  AND (sqlc.narg('ids')::int[] IS NULL OR "instrumentId" = ANY(sqlc.narg('ids')::int[]))
  AND status <> 'rejected'
  AND "toDate" >= @year_ago::date
  AND "deletedAt" IS NULL;

-- name: LoansDecide :execrows
-- approve/reject: solo da "requested", in un solo UPDATE condizionato.
UPDATE instrument_loans
SET status = sqlc.arg('status')::text::enum_instrument_loans_status,
    "approvedBy" = sqlc.arg('approved_by')::int, "approvedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = @id AND status = 'requested' AND "deletedAt" IS NULL;

-- name: LoansReturn :execrows
-- Restituzione: solo da "active" o "overdue".
UPDATE instrument_loans
SET status = 'returned', "returnedAt" = sqlc.arg('now')::pg_catalog.timestamptz, "updatedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = @id AND status IN ('active', 'overdue') AND "deletedAt" IS NULL;

-- name: LoansCancel :execrows
-- Cancellazione logica (destroy statico: solo "deletedAt"). Chi non è
-- admin cancella solo la propria richiesta ancora in attesa.
UPDATE instrument_loans SET "deletedAt" = sqlc.arg('now')::pg_catalog.timestamptz
WHERE id = @id AND "deletedAt" IS NULL
  AND (@any_state::bool OR ("userId" = @user_id AND status = 'requested'));

-- name: LoansMailUser :one
-- Il destinatario delle mail del prestito.
SELECT id, email, "firstName", "lastName", matricola, "emailNotifications" FROM users
WHERE id = $1 AND "deletedAt" IS NULL;
