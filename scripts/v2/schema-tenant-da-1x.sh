#!/usr/bin/env bash
# Rigenera migrations/tenant/00001_schema_v1.sql dallo schema che la 1.x crea
# davvero su PostgreSQL (Sequelize sync + lib/preSyncMigrations.js).
#
# Procedura: cluster Postgres usa e getta in una cartella temporanea, due avvii
# del backend Node su un database vuoto (il primo crea le tabelle, il secondo
# applica le pre-sync come il vincolo EXCLUDE), un terzo per verificare che lo
# schema sia stabile, poi pg_dump --schema-only. Nessun dato e nessuna
# credenziale reale: il cluster usa auth=trust su 127.0.0.1 e viene rimosso.
#
# Uso (dalla root):  PG_BIN=/Library/PostgreSQL/18/bin bash scripts/v2/schema-tenant-da-1x.sh
# Requisiti: initdb/pg_ctl/pg_dump/psql (PG_BIN o PATH), node, backend/node_modules.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT="$ROOT/migrations/tenant/00001_schema_v1.sql"
BIN="${PG_BIN:+$PG_BIN/}"
PORT="${PG_PORT:-55439}"
WORK="$(mktemp -d)"
DB=cadenza_v1

cleanup() {
  "${BIN}pg_ctl" -D "$WORK/data" -m immediate stop >/dev/null 2>&1 || true
  rm -rf "$WORK"
}
trap cleanup EXIT

"${BIN}initdb" -D "$WORK/data" -U postgres --auth=trust -E UTF8 --locale=C >/dev/null
"${BIN}pg_ctl" -D "$WORK/data" -o "-p $PORT -k $WORK -c listen_addresses=127.0.0.1" -l "$WORK/pg.log" -w start >/dev/null
"${BIN}psql" -h 127.0.0.1 -p "$PORT" -U postgres -qc "CREATE DATABASE $DB"

boot() {
  local log="$WORK/boot$1.log"
  # exec: il PID catturato è quello di node, non della subshell (niente orfani)
  (cd "$ROOT/backend" && exec env -i PATH="$PATH" HOME="$HOME" NODE_ENV=development PORT=$((PORT + 1)) \
    DB_DIALECT=postgres DB_HOST=127.0.0.1 DB_PORT="$PORT" DB_NAME="$DB" DB_USER=postgres \
    DB_PASSWORD=x DB_SSL=false DB_LOGGING=false DB_SEED=false DB_SYNC_MODE=safe \
    JWT_SECRET="solo-schema-$(date +%s)-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" SESSION_SECRET=solo-schema \
    node server.js >"$log" 2>&1) &
  local pid=$!
  for _ in $(seq 1 60); do grep -q "In ascolto" "$log" && break; sleep 1; done
  grep -q "In ascolto" "$log" || { echo "avvio $1 fallito:"; tail -20 "$log"; exit 1; }
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
}
dump() {
  "${BIN}pg_dump" -h 127.0.0.1 -p "$PORT" -U postgres --schema-only --no-owner --no-privileges "$DB" |
    grep -v '^\\\(un\)\?restrict'
}

boot 1
boot 2
dump >"$WORK/a.sql"
boot 3
dump >"$WORK/b.sql"
diff -q "$WORK/a.sql" "$WORK/b.sql" >/dev/null || { echo "schema non stabile tra due avvii"; diff "$WORK/a.sql" "$WORK/b.sql" | head; exit 1; }

SHA="$(git -C "$ROOT" rev-parse --short HEAD)"
node - "$WORK/a.sql" "$OUT" "$SHA" <<'NODE'
const fs = require('fs');
const [src, out, sha] = process.argv.slice(2);
const body = fs.readFileSync(src, 'utf8').split('\n')
  .filter((l) => !/^SET |^SELECT pg_catalog\.set_config|^-- Dumped|^-- PostgreSQL database dump/.test(l))
  .join('\n').replace(/\n{3,}/g, '\n\n').trim();
const header = `-- Schema di base del database di un istituto (cadenza_<id>), identico a quello
-- che la 1.x crea su PostgreSQL: Sequelize sync + lib/preSyncMigrations.js
-- (vincolo EXCLUDE bookings_no_overlap, colonne e indici aggiunti a mano).
--
-- Generato da scripts/v2/schema-tenant-da-1x.sh su ${sha}: due avvii del
-- backend Node su un database vuoto (il primo crea le tabelle, il secondo
-- applica le pre-sync), poi pg_dump --schema-only --no-owner --no-privileges.
-- Un terzo avvio non cambia lo schema. Non modificare a mano.
--
-- Per un database 1.x esistente (cutover) questa migrazione NON va eseguita:
-- si registra come già applicata nella tabella di Goose dopo aver verificato
-- che lo schema coincida.

-- +goose Up
`;
const footer = `
-- +goose Down
-- Lo schema di base non si smonta: per tornare indietro si ricrea il database.
SELECT 1;
`;
fs.writeFileSync(out, header + body + '\n' + footer);
NODE
echo "scritto ${OUT#$ROOT/} ($(grep -c '^CREATE TABLE' "$OUT") tabelle) da $SHA"
