-- Ruoli e permessi configurabili (ADR-001). Il catalogo dei permessi è nel
-- codice (internal/access); qui si leggono e si scrivono ruoli e assegnazioni.

-- name: AccessPermsForUser :many
-- Permessi aggiuntivi di un utente: l'unione dei permessi dei suoi ruoli.
SELECT DISTINCT rp.perm
FROM access_user_roles ur
JOIN access_role_perms rp ON rp."roleId" = ur."roleId"
WHERE ur."userId" = $1
ORDER BY rp.perm;
