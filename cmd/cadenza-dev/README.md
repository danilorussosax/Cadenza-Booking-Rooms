# cadenza-dev

Strumenti di sviluppo del backend Go. Mai contro la produzione: con `CADENZA_ENV=production` il comando si rifiuta di partire.

## bootstrap

Prepara in un colpo, e in modo idempotente:

1. il database del registro (`PLATFORM_DATABASE_URL`), creato se manca, con le migrazioni `migrations/platform`;
2. l'istituto `e2e` con host `e2e.<TENANT_BASE_DOMAIN>` (in sviluppo `e2e.localhost`), portato fino allo stato `active`;
3. il suo database `cadenza_<uuid>`, con le migrazioni `migrations/tenant` e `db_secret_ref = dsn-template:<database>`;
4. il seed equivalente a `e2e/fixtures/seed-e2e.js`: stessi utenti ed email (password `Password1!`, bcrypt), consensi, corso, istituto, edificio, aule (Aula 101 = id 1 con lo stesso `qrToken`), strumento, regole, prenotazione del docente, tipo di contratto e impostazioni Monte Ore.

Rieseguirlo non dà errori e riporta gli utenti del seed allo stato iniziale (password, ruolo, 2FA, blocchi). Unica differenza dal seed Node: la «Sala concerti» ha `type = 'aula_concerti'`, perché `'concerto'` non è un valore dell'enum PostgreSQL.

```bash
export PLATFORM_DATABASE_URL='postgres://postgres@127.0.0.1:5432/cadenza_platform?sslmode=disable'
export TENANT_DSN_TEMPLATE='postgres://postgres@127.0.0.1:5432/{db}?sslmode=disable'
export BCRYPT_COST=4   # facoltativo: hash più veloci in sviluppo

go run ./cmd/cadenza-dev bootstrap
```

Per creare i database serve una connessione con `CREATE DATABASE`: di default è `PLATFORM_DATABASE_URL` sul database `postgres`; altrimenti `-admin-url` o `BOOTSTRAP_ADMIN_DATABASE_URL`. Altre opzioni: `-slug` (default `e2e`).

`TENANT_DSN_TEMPLATE` è l'archivio dei segreti **provvisorio** (`TENANT_SECRET_STORE=dsn-template`), solo per sviluppo e pilota: tutti gli istituti usano le stesse credenziali e cambia solo il database al posto di `{db}`.

## Core e test di contratto

```bash
go run ./cmd/core          # stesse variabili; ascolta su CORE_ADDR (default :3100)

CONTRACT_BASE_URL=http://e2e.localhost:3100 npm --prefix e2e run test:contract
```

Su macOS Node risolve `*.localhost` sul loopback; con curl: `curl -H 'Host: e2e.localhost' http://127.0.0.1:3100/api/...`.
