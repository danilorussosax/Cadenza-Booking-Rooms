-- Utenti. I modelli della 1.x sono paranoid: le righe con "deletedAt" sono
-- cancellate logicamente e non esistono per l'applicazione.

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1 AND "deletedAt" IS NULL;

-- Ricerca per email, esatta come User.findOne({ where: { email } }) della
-- 1.x: chi chiama passa l'email già normalizzata (trim + minuscole).
-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1 AND "deletedAt" IS NULL;
