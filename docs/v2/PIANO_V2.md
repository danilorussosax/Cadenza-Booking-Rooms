# Cadenza Cloud 2.0 — piano di sviluppo

Ramo: `rewrite/go-v2`. Fonte: _Cadenza Cloud 2.0 — Studio progettuale in 10 punti_ (10 dicembre 2026).

`main` resta la linea 1.x in produzione fino alla parità funzionale. Questo ramo contiene il nuovo backend Go e gli adattamenti al frontend. Si unisce a `main` solo al cutover (fase 6).

## Decisione di partenza

- **Backend**: un solo backend in Go, modulare, con quattro ruoli avviabili come processi separati (`core`, `worker`, `processor`, `gateway`) e un `control-plane` con credenziali proprie.
- **Frontend**: React/PWA invariato. Contratto API descritto con OpenAPI, client TypeScript generato.
- **Dati**: PostgreSQL con **un database per istituto** (`cadenza_<tenant>`) e un registro centrale `cadenza_platform`.
- **Code e job**: River su PostgreSQL, accodati nella stessa transazione del dominio. Redis/Valkey serve da cache, rate limiting, stato temporaneo e Pub/Sub, e non conserva dati durevoli.
- **Multi-tenant**: un sottodominio per istituto (`<slug>.cadenza.it`) e `admin.cadenza.it` per la console SaaS.
- **Pilota**: Monopoli come primo tenant. Si estende ad altri istituti solo dopo la validazione tecnica e normativa.

> Nota: il 1° dicembre 2026 la riscrittura in Go era stata scartata per il solo motivo del peso delle dipendenze npm. Lo studio 2.0 la ripropone con un altro obiettivo, il multi-tenant SaaS. La decisione finale resta legata ai criteri di successo (§ Criteri), misurati confrontando Node e Go sullo stesso hardware.

## Fotografia della 1.x (fase 0, in corso)

Rilevata su `main` @ `b79d48d`, versione 1.23.0.

| Voce                                  | Valore                                                                                                                                                 |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Endpoint HTTP registrati sotto `/api` | **323** (129 GET, 124 POST, 31 PUT, 6 PATCH, 33 DELETE): admin 201, autenticati 90, pubblici 32. Dettaglio in [`inventario-api.md`](inventario-api.md) |
| File di route                         | 43 in `backend/routes/` + sottocartelle `bookings/`, `monteOre/`, `structure/`                                                                         |
| Modelli Sequelize                     | 46 (17 paranoid)                                                                                                                                       |
| Servizi                               | ~70 in `backend/services/`, ~30 in `backend/lib/`                                                                                                      |
| Righe JS backend (esclusi test)       | ~51.700                                                                                                                                                |
| File di test backend                  | 164                                                                                                                                                    |
| Job schedulati (`services/jobs.js`)   | reminder, retention, mailOutbox, backup, excelExport, backupVerify (+ leader election, `SchedulerLease`)                                               |
| Moduli critici da preservare          | `bookingValidator`, `bookingLifecycle`, `monteOreBookingGenerator`, `monteOreWorkflowService`, `loanLifecycle`, `checkInPolicy`, `access`              |

## Struttura del codice prevista

```
cmd/{core,worker,processor,gateway,control-plane}/
internal/{tenancy,platform,auth,booking,monteore,inventory,jobs,cache,realtime,storage,audit,gdpr}/
queries/                 # SQL per sqlc
migrations/{platform,tenant}/   # Goose
frontend/                # invariato
control-panel/           # console SaaS
infrastructure/  loadtest/  docs/
```

Il Core è l'unico che scrive nel dominio. I worker eseguono job autorizzati e non ripetono le regole di dominio.

Stack: Go, Chi/net/http, pgx, sqlc, Goose, PgBouncer, River, go-redis (compatibile Valkey), SSE, Excelize, S3, OAuth2/JWT/bcrypt, slog, OpenTelemetry, Testcontainers, k6, Playwright.

## Fasi

Ogni fase si chiude con un risultato verificabile. Le caselle si spuntano nei commit che le completano.

**Stato all'11 dicembre 2026:** il core Go serve tutti i 323 endpoint della 1.x (33/33 contratti contro Go); worker (mail, job periodici, backup), processor (export Excel) e control-plane (provisioning, moduli) sono collegati e avviabili. Restano console web, DNS/ACME, branding per host, archivio dei segreti per istituto, migrazione e passaggio (fasi 5–6).

### Fase 0 — Analisi e baseline

- [x] Inventario completo rotte → middleware → servizi → modelli ([`inventario-api.md`](inventario-api.md), generato da `scripts/v2/inventory-api.cjs`, verificato in CI con `--check`)
- [x] Prima tranche di test di contratto (`e2e/contract/`, 33 test: auth, ruoli, sonde, struttura, prenotazioni con concorrenza, Monte Ore). `npm --prefix e2e run test:contract`; contro un altro backend: `CONTRACT_BASE_URL=http://host:porta`
- [ ] Estendere i contratti: ricorrenze, waitlist, check-in, prestiti, quote, approvazioni, import, export
- [ ] Baseline k6 sulla 1.x: p95/p99, RSS, query per richiesta (base: `loadtest/`)
- [ ] Snapshot dello schema Postgres di produzione e dataset anonimizzato per i test
- [ ] Profilo del validatore prenotazioni (10–15 query a chiamata): ridurre i round trip _prima_ di confrontare Node e Go

### Fase 1 — Fondazioni

- [x] Toolchain Go, `go.mod`, layout `cmd/` + `internal/`, job CI `v2` (gofmt, vet, test con race detector, build)
- [x] Ciclo di vita comune dei processi (`internal/service`: slog JSON, SIGTERM, shutdown graduale) e `GET /api/health` del core conforme al contratto 1.x
- [ ] `golangci-lint` con configurazione condivisa
- [x] Registro `cadenza_platform` (UUID, slug, stato, moduli, piano, riferimento al segreto DB, shard, versione schema): `internal/platform`, `migrations/platform` (Goose), test d'integrazione su Postgres in CI
- [x] Tenant resolver: host canonico → tenant; host sconosciuti rifiutati, nessun fallback (`internal/tenancy`, adattatore `platform.TenancyRegistry`, cache con singleflight), montato in `cmd/core`
- [x] Contesto per richiesta: tenant, connessione al DB dell'istituto (`reqctx`, rilasciata anche dopo un panic) e identità (`internal/httpx`)
- [x] Pool aperti su richiesta, minimo zero, chiusura per inattività, tetto per processo e per tenant (`platform.PoolManager`)
- [x] Migrazioni Goose `platform` e `tenant`: la `tenant/00001` è lo schema della 1.x estratto da PostgreSQL (45 tabelle, 32 enum, vincolo EXCLUDE), verificato riga per riga con un giro completo; `platform.MigrateTenant` la applica
- [x] sqlc sullo schema dei tenant (`internal/store/tenantdb`), controllo `sqlc diff` in CI
- [x] `cmd/cadenza-dev bootstrap`: istituto di sviluppo `e2e.localhost` con lo stesso seed degli E2E
- [ ] `StepRunner` concreto del provisioning (CREATE ROLE/DATABASE) e archivio dei segreti per istituto (oggi `dsn-template`, provvisorio)
- [ ] Test di isolamento cross-tenant e di provisioning (Testcontainers)

### Fase 2 — Core amministrativo

- [ ] Auth e utenti: compatibilità con gli hash bcrypt esistenti, JWT (`tokenVersion`), OAuth Google/Microsoft
- [ ] Corsi, sedi, edifici, aule, regole, inventario
- [x] Busta d'errore e catalogo dei 224 codici della 1.x (`internal/apierror`), con controllo di parità sul backend Node e sulle traduzioni; 404/405 in JSON
- [x] `internal/auth`: JWT HS256 e bcrypt compatibili con la 1.x (verificati contro jsonwebtoken e bcryptjs con fixture generate dalle librerie Node), middleware di autenticazione, ruoli, approvazione, profilo e 2FA admin; il token pre-2FA non vale come sessione

- [x] Prime API in Go, identiche alla 1.x: `POST /api/auth/login` (blocco, 2FA con riga in `mail_outbox`), `GET/PATCH /api/auth/me`, `POST /api/auth/logout`, aule, edifici, corsi, livelli, istituto pubblico (confronto automatico con il server Node: 50/50 risposte identiche)
- [x] Contratti contro Go in CI (`npm --prefix e2e run test:contract:go`): **26/33** passano, tutti quelli delle aree portate (mancano Monte Ore, quote e outbox)
- [ ] Rotte admin (audit log, quote, outbox, panoramica utenti), registrazione, OAuth, 2FA verify/resend, reset password

- [x] Middleware trasversali come `app.js`, montati nel core: header di sicurezza e CSP, limite del body, rate limit su PostgreSQL per istituto (stesse soglie e chiavi della 1.x), origin guard per istituto (un altro istituto dello stesso dominio è rifiutato), audit con la stessa catena di hash: una catena scritta in parte dalla 1.x e in parte dal Go è valida per entrambe (`internal/audit`, `internal/ratelimit`, `internal/secheaders`, `internal/httpx`)
- [x] Utenti (`internal/api/usersapi`, 18 rotte, 186/186 casi identici, stato del DB compreso) e registro di audit (`internal/api/auditapi`)
- [x] Strutture e corsi in scrittura (35 rotte in `structureapi`, 125 casi identici); esclusi per ora import/export Excel, immagini dei QR e foto delle aule (WEBP richiede una dipendenza nativa: da decidere)
- [x] File caricati per istituto (`internal/storage`, `UPLOADS_DIR`, una cartella per istituto servita da `/storage/`) e link delle mail per istituto (`internal/tenanturl`) collegati nel core

### Fase 3 — Prenotazioni e Monte Ore

- [x] Prenotazioni in Go, con parità verificata contro il codice Node sullo stesso database:
  - validazione e alternative (`internal/booking/validate`): 0 differenze su 9.650 validazioni e 1.508 alternative, anche in altri fusi e nelle notti del cambio d'ora; 9 query per validazione;
  - ciclo di vita (`internal/booking/lifecycle`, `internal/booking/waitlist`, `internal/api/bookingsapi`): creazione, modifica, annullo idempotente, approvazione e rifiuto in SERIALIZABLE con retry, mail e lista d'attesa nella stessa transazione; 32/32 casi identici; una sola prenotazione su 12-16 richieste parallele, anche col solo vincolo EXCLUDE;
  - letture (`internal/api/bookingsreadapi`): lista, dettaglio, disponibilità, utilizzo; 164/164 risposte identiche;
  - mail (`internal/mail`): righe di `mail_outbox` identiche in 74/74 casi.
- [x] Deciso (10/12): l'ordine dei messaggi di quota segue la posizione fisica delle righe (`ctid`), come la 1.x che non ordina
- [x] Worker di invio (`cmd/worker`, `internal/outbox`, go-mail): lease come la 1.x (coesiste con il worker 1.x, ogni riga inviata una volta), retry e backoff, hard bounce, equità fra istituti; 16/16 casi identici
- [x] Link nelle mail per istituto (`internal/tenanturl`: origine `<schema>://<slug>.<dominio>` nel contesto del core e dei job del worker); mail `claim_waitlist` (`waitlist.MailNotifier`) e promemoria; invio sincrono `deliver: 'security'` dal core (`outbox.Immediate`, ripiego sulla coda)
- [x] Nucleo del Monte Ore (`internal/monteore`, senza HTTP): anno accademico, calendario, slot, regole del piano, workflow con `ready`/`blockers`/`actions`, soglie, vincoli Z2/Z3, contratti, rivalidazione, generazione delle prenotazioni tramite `bookingadapter` (savepoint nella transazione del Monte Ore); 8.322 casi confrontati con i servizi Node, 0 differenze
- [x] Rotte del Monte Ore: docente (`monteoreapi`, 19 rotte, 207/207 casi identici) e admin (`monteoreadminapi`, 33 rotte, 234/234; mail `monte_ore_*` 135/135), con calendario a conferma d'impatto, sessioni d'esame, sospensioni, inbox delle variazioni. Le prenotazioni del piano si confrontano per contenuto: gli id dipendono dall'ordine di creazione e dai ritentativi
- [x] Import Excel del Monte Ore e template xlsx (`internal/api/importapi`, `internal/importer`)
- [x] Rotte prenotazioni: `pending`, `checkin-candidates`, `ical`, ricorrenze (settimana dal lunedì come la 1.x con la locale `it`), concerti con locandine, check-in, azioni admin (`bookingsextraapi`, `bookingtemplatesapi`, `waitlistapi`, `icalapi`)

- [x] Transazioni SERIALIZABLE con retry e vincolo `EXCLUDE bookings_no_overlap` (`internal/booking/lifecycle`)
- [x] Waitlist, ricorrenze, quote, approvazioni, variazioni
- [x] Workflow Monte Ore (`ready`, `blockers`, `actions`) calcolato dal server
- [x] Test su fusi orari e cambio dell'ora legale (`INSTITUTION_TZ`): validazione confrontata con la 1.x in altri fusi e nelle notti del cambio d'ora (`internal/booking/validate`)

### Fase 4 — Worker e Processor

- [x] Worker delle mail (vedi fase 3)
- [x] Reminder, retention, backup e verifica, export Excel, report PDF: job periodici del worker per istituto con turni su `scheduler_leases` (`cmd/worker/jobs.go`), backup pianificati con rotazione e verifica (`internal/backup`, worker; rotte admin nel core, ripristino offline dal control-plane), export Excel nel processor, report CSV/PDF delle statistiche (`analyticsapi`)
- [x] Import Isidata/ESSE3 con anteprima e transazione; bot di messaggistica (Telegram, WhatsApp, Signal)
- [ ] River per tenant con dispatch equo (oggi scheduler proprio con turni nel database dell'istituto); audit con hash-chain fatto nel core (fase 2)

### Fase 5 — SaaS e pilota

- [ ] Console `admin.cadenza.it`: registro istituti, piani, moduli, provisioning, stato migrazioni, salute DB, backup (fatte le API del control-plane, `internal/api/controlapi`; manca l'interfaccia web)
- [x] Provisioning automatico (pending → provisioning → migrating → verifying → active → suspended/archived) con checkpoint e compensazioni (`internal/provisioning`, `cmd/control-plane`)
- [x] Entitlement server-side: i moduli non acquistati non sono raggiungibili via API (guardie di Monte Ore, import e prestiti con `tenancy.ModuleEnabledInContext`; `PUT /api/structure/module-settings` risponde 403 `MODULE_NOT_ENTITLED`)
- [x] Modalità self-hosted dallo stesso codice (`CADENZA_MODE=selfhost`): un istituto sull'host di `PUBLIC_URL` (`tenancy.SingleHostDomain`), tutti i moduli (`tenancy.FullEntitlement`), registro e database sullo stesso PostgreSQL, migrazioni all'avvio del core (`internal/selfhost`), interfaccia web servita dal core (`internal/web`), comando `cadenza` (`setup`, `import-1x`, `restore`), immagine Docker unica e compose (`deploy/selfhost`, guida in `docs/selfhost`), job CI con i 33 contratti contro il container
- [ ] Pubblicazione dell'immagine self-hosted in un registro (tag di rilascio, multi-arch amd64/arm64)
- [ ] Wildcard DNS + certificato ACME DNS-01; manifest PWA e branding per host
- [ ] Test end-to-end sul tenant pilota; prova di restore e di incidente

### Fase 6 — Cutover

- [ ] Freeze delle scritture, drain dei job, backup verificato
- [ ] Solo migrazioni additive; switch, smoke test, osservazione
- [ ] Rollback: rilascio Node.js e schema compatibile conservati; mai due scheduler o due backend che scrivono insieme

## Risultati della fase 0

Difetti della 1.x emersi dall'inventario e dalle prove dei contratti (10 dicembre 2026). **Corretti su `main`** con i commit `f93a65b` (1) e `0bb4d52` (2, 3), coperti da test di integrazione; la 2.0 non deve replicarli.

| #   | Difetto                                                                                                                                                            | Dove                                                                            | Effetto                                                                                                                       |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| 1   | Una seconda `DELETE /api/bookings/:id` su una prenotazione già annullata risponde 200, riscrive `cancelledAt`/`cancelReason` e **rimanda l'email di annullamento** | `services/bookingLifecycle.js` `cancel()`: la mail non controlla `wasCancelled` | Doppio clic o retry del client → email duplicate                                                                              |
| 2   | `GET /api/monte-ore/me` non controlla il ruolo e **crea** una `MonteOreProposal` per chiunque sia approvato, studenti e admin compresi                             | `routes/monteOre/teacherProposals.js:63`                                        | Righe spurie nel Monte Ore; una GET con effetti collaterali. Ora 403 per gli studenti (docenti e admin ammessi, come il menu) |
| 3   | `authenticate` e `requireRole('admin')` eseguiti due volte su 15 rotte admin del Monte Ore (`router.use('/:id', …)` più la rotta)                                  | `routes/monteOre/adminProposals.js:127`                                         | Una `User.findByPk` in più per richiesta                                                                                      |

Altri difetti della 1.x emersi durante la fase 1 (agenti auth e apierror):

| #   | Difetto                                                                                                                                                                                                                        | Stato                                                                                                                                                   |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 4   | Il token temporaneo dopo la password (`tfa:'pre'`) era accettato come sessione da `authenticate` e dall'export iCal: la sola password aggirava il 2FA                                                                          | **Corretto su `main`** (`7af5cb8`)                                                                                                                      |
| 5   | L'eccezione al blocco "admin senza 2FA" confronta `req.path` relativo al router: `/me` vale anche per `/api/monte-ore/me` e simili, non solo `/api/auth/me`                                                                    | **Corretto su `main`** (`1cce368`)                                                                                                                      |
| 6   | 25 codici d'errore arrivano al frontend senza traduzione (`RECURRENCE_*`, `TWO_FA_*`, `LOAN_QUOTA_EXCEEDED_*`, …) e 18 chiavi `errors.code.*` dei locale non sono più emesse                                                   | **Corretto su `main`** (`afccb2b`): 25 codici tradotti, scanner Node esteso (192 → 222 codici). Le 18 chiavi inutilizzate restano: innocue, da ripulire |
| 7   | Gli errori 500 non previsti restituiscono `err.message` anche in produzione                                                                                                                                                    | **Corretto su `main`** (`1cce368`)                                                                                                                      |
| 8   | `Room.qrToken` (segreto del QR di check-in) restituito a ogni utente loggato da `/api/structure/rooms` e dalle aule annidate: check-in possibile senza essere in aula                                                          | **Corretto su `main`** (`19e883b`)                                                                                                                      |
| 9   | L'avviso agli admin per una prenotazione da approvare arrivava a un solo admin a caso (chiave di idempotenza uguale per tutti)                                                                                                 | **Corretto su `main`** (`077eb8d`)                                                                                                                      |
| 10  | Nello stesso avviso il «richiedente» era l'admin destinatario invece di chi ha prenotato                                                                                                                                       | **Corretto su `main`** (`077eb8d`)                                                                                                                      |
| 11  | Una password che comincia con `$2` viene salvata in chiaro (l'hook di User la crede già cifrata): registrazione, cambio e reset password, creazione da admin                                                                   | Da correggere                                                                                                                                           |
| 12  | L'ultimo admin può essere tolto da due richieste concorrenti, o dal riallineamento dei gruppi M365                                                                                                                             | Da correggere                                                                                                                                           |
| 13  | Un admin `pending` o `rejected` usa tutte le API admin (`requireRole` non guarda lo stato)                                                                                                                                     | Da decidere                                                                                                                                             |
| 14  | Catena di audit scritta senza lock: scritture concorrenti producono falsi `chain_gap` alla verifica                                                                                                                            | Da correggere                                                                                                                                           |
| 15  | Se l'archivio del rate limit fallisce, tutte le `/api` rispondono 500                                                                                                                                                          | Da correggere                                                                                                                                           |
| 16  | Le prenotazioni non sono mai registrate nell'audit (`/api/bookings` manca dall'elenco)                                                                                                                                         | Da decidere                                                                                                                                             |
| 17  | `POST /api/courses` accetta qualsiasi campo (anche `id`, `deletedAt`); logo salvato anche per istituti inesistenti; formati e tipi non validi danno 500 invece di 400; link di primo accesso valido anche se la mail non parte | Da correggere (minori)                                                                                                                                  |

Da correggere anche: il seed E2E della 1.x crea la «Sala concerti» con `type: 'concerto'`, che non è un valore dell'enum PostgreSQL (SQLite non lo controlla); il seed Go usa `aula_concerti`.

Privacy (ereditata dalla 1.x, replicata nella 2.0): la lista `GET /api/bookings` mostra a ogni utente loggato le prenotazioni altrui con email e matricola. Deciso il 10/12: per ora resta così.

Incoerenze da decidere nella 2.0 (il contratto oggi fissa il comportamento della 1.x):

- **Forma degli errori**: la lettura di una prenotazione altrui dà `403 FORBIDDEN`, la cancellazione `403` senza `code`. Gli errori di `express-validator` hanno `details` ma non `code`. Una rotta `/api` sconosciuta risponde con la pagina HTML di Express invece che in JSON.
- **Conflitto di prenotazione**: `400 BOOKING_CONFLICT`, non `409`. Il frontend dipende dal `code`, quindi lo stato si può cambiare solo insieme al client.
- **Esposizione dei campi utente**: `/api/auth/login` e `/api/auth/me` restituiscono il modello quasi intero (`icalTokenHash`, `failedLoginAttempts`, `lockedUntil`, `tokenVersion`, campi di sync esterni). I segreti veri sono già esclusi (`toSafeJSON`). In Go servono DTO espliciti.
- **Integrità sotto concorrenza**: verificata. 12 richieste parallele sullo stesso slot danno una sola `201` e 11 `BOOKING_CONFLICT`.

## Schema dei tenant

`migrations/tenant/00001_schema_v1.sql` non si scrive a mano: lo genera `scripts/v2/schema-tenant-da-1x.sh` dallo schema che la 1.x crea davvero su PostgreSQL (cluster temporaneo, due avvii del backend Node, `pg_dump --schema-only`). Finché `main` evolve, si rigenera dopo ogni modifica ai modelli della 1.x. Le modifiche proprie della 2.0 vanno in migrazioni successive (`00002_…`).

Al cutover il database 1.x esistente non riceve la `00001`: si verifica che il suo schema coincida (stesso `pg_dump`) e la si registra come già applicata in `goose_db_version`. Va confrontato anche con lo schema reale di produzione (voce della fase 0), che può avere colonne residue di vecchie versioni.

## Criteri di successo

| Metrica       | Obiettivo                                                                        |
| ------------- | -------------------------------------------------------------------------------- |
| Compatibilità | 100% contratti API critici e test E2E, nessuna regressione nota                  |
| Integrità     | 0 sovrapposizioni non consentite in test concorrenti; rollback atomico Monte Ore |
| Isolamento    | 0 accessi cross-tenant nei test negativi (API, file, Redis, job, SSE)            |
| Latenza       | p95 letture calendario ≤ 200 ms; scritture p95 ≤ 500 ms (escluse batch)          |
| Risorse       | −30% RSS backend a parità di carico; cache hit ≥ 80% sulle letture eleggibili    |
| Resilienza    | RPO/RTO verificati, Redis offline, retry SMTP, failover DB, rollback migrazione  |

## Decisioni aperte

1. ~~**Toolchain**~~: risolta. Go 1.27.5 installato via Homebrew sul Mac di sviluppo; la versione va fissata in `go.mod` (`go 1.27`).
2. ~~**Posizione del modulo Go**~~: risolta. `go.mod` nella root; la direttiva `ignore` esclude `backend/`, `frontend/`, `e2e/` e `node_modules/` da `./...`.
3. **Sessioni**: cookie host-only con CSRF esplicito, oppure Bearer mantenuto con origin guard.
4. **Dominio**: `cadenza.it` è un esempio dello studio; la produzione attuale è `aule.prenotazioneaule.it`.
5. **Infrastruttura pilota**: una VM 4 vCPU / 8 GB / 200 GB, separata dal VPS attuale che ospita anche altre applicazioni.
