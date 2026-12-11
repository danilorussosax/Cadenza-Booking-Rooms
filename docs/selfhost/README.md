# Cadenza 2.0 self-hosted: installazione con Docker Compose

> 🇬🇧 [English version](README.en.md)

Cadenza 2.0 può girare in due modi a partire dallo stesso codice:

- **self-hosted**: il conservatorio lo installa sul proprio server. È la modalità descritta qui;
- **SaaS**: più istituti su un'unica piattaforma, gestiti da una console (in sviluppo).

In modalità self-hosted (`CADENZA_MODE=selfhost`, già impostata nell'immagine):

- c'è un solo istituto, raggiungibile dall'indirizzo di `PUBLIC_URL` (più gli eventuali alias). Gli altri host ricevono `404 TENANT_NOT_FOUND`;
- tutti i moduli (Monte Ore, prestito strumenti) sono inclusi. L'amministratore li accende e li spegne da _Impostazioni Server → Moduli_, come nella 1.x;
- non serve il control-plane. Il registro (`cadenza_platform`) e il database dell'istituto stanno sullo stesso PostgreSQL e li crea `cadenza setup`.

## Indice

1. [Requisiti](#1-requisiti)
2. [Installazione](#2-installazione)
3. [Aggiornamento](#3-aggiornamento)
4. [Backup e ripristino](#4-backup-e-ripristino)
5. [Migrazione dalla 1.x](#5-migrazione-dalla-1x)
6. [HTTPS: Caddy o un reverse proxy esistente](#6-https-caddy-o-un-reverse-proxy-esistente)
7. [PostgreSQL esterno](#7-postgresql-esterno)
8. [Risoluzione dei problemi](#8-risoluzione-dei-problemi)
9. [Riferimento](#9-riferimento)

## 1. Requisiti

| Voce     | Minimo                                                                                                                                 |
| -------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| Server   | Linux x86-64 o ARM64, 2 vCPU, **4 GB di RAM**, 20 GB di disco (più lo spazio dei backup)                                               |
| Software | Docker Engine 25 o successivo con il plugin Compose v2.20 o successivo (`docker compose version`)                                      |
| Rete     | un nome di dominio (es. `prenotazioni.conservatorio.it`) con il record DNS A/AAAA che punta al server; porte 80 e 443 aperte per HTTPS |
| Posta    | un server SMTP per i codici di accesso, il reset delle password e le notifiche                                                         |

Memoria a riposo, indicativa (la CI la misura a ogni build): PostgreSQL 100–250 MB, core 30–60 MB, worker 20–40 MB, Caddy 20–40 MB. I limiti dei container (`deploy/selfhost/docker-compose.yml`) restano sotto i 2 GB in tutto: PostgreSQL 1 GB, core 512 MB, worker 256 MB, Caddy 128 MB.

## 2. Installazione

```bash
# 1. Scarica Cadenza (con l'immagine pubblicata basta la cartella deploy/selfhost)
git clone https://github.com/danilorussosax/Cadenza-Booking-Rooms.git cadenza
cd cadenza/deploy/selfhost

# 2. Configurazione
cp .env.example .env
chmod 600 .env
openssl rand -hex 32   # → JWT_SECRET
openssl rand -hex 32   # → SETTINGS_ENCRYPTION_KEY
openssl rand -hex 24   # → POSTGRES_PASSWORD
nano .env              # CADENZA_VERSION, PUBLIC_URL, INSTITUTE_NAME, ADMIN_EMAIL, i tre segreti, SMTP_*

# 3. Immagine: scaricata già pronta da ghcr.io, senza compilare nulla…
docker compose pull
#    …oppure costruita dal sorgente (5–10 minuti la prima volta)
# docker compose build
```

L'immagine pubblicata è `ghcr.io/danilorussosax/cadenza`, per `linux/amd64` e `linux/arm64`. `CADENZA_VERSION` in `.env` sceglie il tag:

| Tag            | Contenuto                                                                    |
| -------------- | ---------------------------------------------------------------------------- |
| `2.0.1`        | una versione precisa, mai riscritta (consigliato: aggiorni quando decidi tu) |
| `2.0`          | l'ultima versione stabile 2.0.x: `docker compose pull` porta le correzioni   |
| `latest`       | l'ultima versione stabile                                                    |
| `2.0.0-beta.1` | una versione di prova (le pre-release non aggiornano mai `2.0` né `latest`)  |

`docker compose build` resta l'alternativa per chi vuole compilare dal sorgente (per esempio dal checkout di una versione, `git checkout v2.0.1`): l'immagine costruita prende lo stesso nome, `ghcr.io/danilorussosax/cadenza:<CADENZA_VERSION>`, quindi non eseguire poi `docker compose pull`, che la sostituirebbe con quella pubblicata.

```bash

# 4. Database, istituto e primo amministratore (una volta sola)
docker compose run --rm setup

# 5. Avvio
docker compose up -d
docker compose ps
```

Il setup chiede la password dell'amministratore se `ADMIN_PASSWORD` è vuota. Non viene mostrata a video e deve avere almeno 10 caratteri, una maiuscola e una cifra. Al termine stampa l'indirizzo dell'istituto.

Apri `PUBLIC_URL` nel browser e accedi con l'email e la password dell'amministratore. Al primo accesso Cadenza chiede di attivare l'autenticazione a due fattori: serve SMTP configurato, oppure fallo entro `TWO_FA_GRACE_DAYS` giorni (7 di default).

Puoi rieseguire `docker compose run --rm setup` quando vuoi: crea solo ciò che manca e non modifica né i dati né l'account esistente. Se hai perso la password dell'amministratore:

```bash
docker compose run --rm cli setup -reimposta-password   # usa ADMIN_PASSWORD, se vuota la chiede
```

Il setup carica anche i dati iniziali della 1.x: livelli dei corsi, regole di prenotazione e tipi di prenotazione e di contratto. Per partire senza, imposta `SETUP_DEFAULT_DATA=false`. Edifici, aule e corsi si inseriscono dall'interfaccia o con l'import da Excel.

## 3. Aggiornamento

```bash
cd cadenza/deploy/selfhost
docker compose exec core cadenza version     # versione in esecuzione

# 1. Un backup prima di cambiare versione (§ 4): Impostazioni Server → Servizi → Backup

# 2. Nuova versione in .env (es. 2.0.0 → 2.0.1), poi scarica e riavvia
sed -i 's/^CADENZA_VERSION=.*/CADENZA_VERSION=2.0.1/' .env
docker compose pull
docker compose up -d

# 3. Controllo
docker compose ps
docker compose exec core cadenza version     # deve dire 2.0.1
```

Le versioni disponibili sono nella pagina del pacchetto su GitHub (_Packages → cadenza_) e nelle note di rilascio. Con l'immagine costruita dal sorgente il passo 2 diventa `git fetch --tags && git checkout v2.0.1 && docker compose build && docker compose up -d`.

All'avvio il core porta allo schema della nuova versione sia il registro sia il database dell'istituto. Un lock nel database impedisce che due processi applichino le migrazioni insieme. Il worker parte solo quando il core risponde. Per tornare indietro si rimette la versione precedente, purché le migrazioni della nuova fossero solo additive (lo indicano le note di rilascio). In caso contrario si ripristina il backup fatto prima dell'aggiornamento.

Prima di ogni aggiornamento conviene un backup manuale (§ 4).

## 4. Backup e ripristino

**Cosa c'è in un backup.** Il worker fa un backup al giorno alle 02:30 (`BACKUP_TICK_HOUR`/`BACKUP_TICK_MINUTE`, nel fuso dell'istituto). Lo salva nel volume `backups`, cartella `/data/backups/<id istituto>/`, e tiene 30 giornalieri, 12 settimanali e 12 mensili (`BACKUP_KEEP_*`). Gli amministratori vedono i backup in _Impostazioni Server → Servizi → Backup_: da lì possono avviarne uno subito e scaricarlo.

Ogni backup (`backup-AAAA-MM-GG-HHmm.tar.gz`) è completo, nello stesso formato della 1.x:

| Voce             | Contenuto                                                               |
| ---------------- | ----------------------------------------------------------------------- |
| `database.sql`   | il database dell'istituto (`pg_dump`)                                   |
| `uploads/<file>` | i **file caricati** (loghi, foto delle aule e degli utenti, locandine)  |
| `manifest.json`  | data, versione di Cadenza, numero e dimensione totale dei file caricati |

La verifica d'integrità dopo ogni backup controlla anche i file caricati: devono esserci tutti quelli elencati nel manifest, con la stessa dimensione totale.

I file caricati fanno crescere ogni backup della loro dimensione (foto e loghi sono già compressi): con 300 MB di file e la rotazione di default (fino a 54 backup) servono circa 16 GB nel volume `backups`. Se lo spazio è poco, riduci `BACKUP_KEEP_*` oppure imposta `BACKUP_INCLUDE_UPLOADS=false`: i backup conterranno solo il database e i file andranno copiati a parte dal volume `uploads` (`docker compose cp core:/data/uploads ./copia/uploads`).

**Copia fuori dal server** (da pianificare con cron, per esempio ogni notte alle 04:00):

```bash
cd /percorso/cadenza/deploy/selfhost
docker compose cp core:/data/backups ./copia/backups
rsync -a ./copia/ backup@altro-server:/backup/cadenza/   # o rclone verso uno storage esterno
```

**Ripristino** di un backup della cartella dell'istituto o di un file esterno:

```bash
docker compose run --rm cli restore backup-2026-12-10-0230.tar.gz       # nome nella cartella dei backup
cp /percorso/backup.tar.gz import/
docker compose run --rm cli restore /import/backup.tar.gz               # file esterno
docker compose run --rm cli restore -verifica /import/backup.tar.gz     # controlla soltanto
```

Il ripristino avviene con il servizio attivo. Durante l'operazione l'istituto è sospeso (risponde 503) e Cadenza aspetta `RESTORE_DRAIN`, 35 s di default, perché core e worker smettano di usarlo. Poi salva uno snapshot del database e dei file caricati attuali in `/data/backups/<id>/snapshots/` (un backup completo, ripristinabile con `restore`), carica il dump in una sola transazione, sostituisce la cartella dei file caricati con quelli del backup, applica le migrazioni e riattiva l'istituto. Se il caricamento fallisce, database e file restano com'erano e l'istituto resta sospeso. In quel caso controlla l'errore e rilancia il ripristino.

I file del backup vengono estratti in una cartella temporanea accanto a quella dell'istituto prima di toccare qualsiasi cosa, con gli stessi controlli dell'archivio: niente link, niente percorsi fuori dalla cartella, solo file regolari. La cartella viene poi sostituita in un colpo solo. Un backup senza `uploads/` (fatto con `BACKUP_INCLUDE_UPLOADS=false`) lascia i file attuali come sono.

Per ricostruire tutto su un server nuovo: installa Cadenza (§ 2) con **lo stesso `SETTINGS_ENCRYPTION_KEY`**, esegui `setup`, poi `restore` del backup: database e file caricati tornano insieme. Solo con `BACKUP_INCLUDE_UPLOADS=false` i file vanno ricopiati a mano nel volume (`docker compose cp ./copia/uploads/. core:/data/uploads/<id istituto>/`).

## 5. Migrazione dalla 1.x

Servono il backup della 1.x (`backup-AAAA-MM-GG-HHmm.tar.gz`, creato dal pannello _Backup_ o da `npm --prefix backend run backup`) e il `SETTINGS_ENCRYPTION_KEY` della 1.x (`backend/.env`).

1. Installa la 2.0 (§ 2) con **`SETTINGS_ENCRYPTION_KEY` uguale a quello della 1.x**: altrimenti le password SMTP, OAuth e dei bot salvate nel database diventano illeggibili. Se usi anche lo stesso `JWT_SECRET`, gli utenti restano collegati.
2. Esegui il setup (`docker compose run --rm setup`).
3. Copia il backup e, se non contiene `uploads/`, anche la cartella dei file caricati della 1.x (`backend/uploads`):

   ```bash
   cp /percorso/backup-2026-12-10-0230.tar.gz import/
   cp -r /percorso/cadenza-1x/backend/uploads import/uploads     # solo se serve
   docker compose run --rm cli import-1x -verifica /import/backup-2026-12-10-0230.tar.gz
   docker compose run --rm cli import-1x /import/backup-2026-12-10-0230.tar.gz
   # oppure, con la cartella dei file:
   docker compose run --rm cli import-1x /import/backup-2026-12-10-0230.tar.gz -uploads /import/uploads
   ```

L'import usa lo stesso ripristino del § 4. Prima di caricarlo controlla il dump: rifiuta i meta-comandi di `psql` e le istruzioni fuori dallo schema. Poi registra lo schema della 1.x come migrazione `00001` e applica quelle successive. I file caricati (`uploads/` del backup, oppure la cartella indicata con `-uploads`) finiscono nella cartella dell'istituto con lo stesso nome, quindi i loro indirizzi (`/storage/<file>`) non cambiano. Quelli del backup sostituiscono la cartella dell'istituto; con `-uploads` i file si aggiungono a quelli presenti. Le sottocartelle e i nomi non ammessi vengono scartati e contati nel riepilogo.

Dopo l'import valgono gli utenti e le password della 1.x. L'amministratore creato dal setup sparisce, a meno che non esistesse anche nella 1.x. Infine punta il DNS al nuovo server e spegni la 1.x: le due versioni non devono scrivere insieme.

## 6. HTTPS: Caddy o un reverse proxy esistente

### Caddy (consigliato)

Con `caddy` in `COMPOSE_PROFILES` (default di `.env.example`) e `PUBLIC_URL=https://…`, Caddy ottiene e rinnova da solo il certificato Let's Encrypt e reindirizza http → https. Configurazione: `deploy/selfhost/Caddyfile`. Servono il DNS già puntato al server e le porte 80/443 libere.

### Un reverse proxy già presente (nginx, Apache)

Togli `caddy` da `COMPOSE_PROFILES`. Il core ascolta su `127.0.0.1:${CORE_PORT}` (3100 di default). Esempio per nginx con certbot:

```nginx
server {
    listen 443 ssl http2;
    server_name prenotazioni.conservatorio.it;

    ssl_certificate     /etc/letsencrypt/live/prenotazioni.conservatorio.it/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/prenotazioni.conservatorio.it/privkey.pem;

    client_max_body_size 210m;   # import e backup caricati dall'interfaccia

    location / {
        proxy_pass http://127.0.0.1:3100;
        proxy_set_header Host $host;                 # obbligatorio: l'istituto si riconosce dall'host
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;
        proxy_buffering off;                         # eventi in tempo reale
    }
}

server {
    listen 80;
    server_name prenotazioni.conservatorio.it;
    return 301 https://$host$request_uri;
}
```

Gli header di sicurezza (CSP, HSTS, X-Frame-Options, …) li mette Cadenza: non duplicarli nel proxy. La cache degli asset è già impostata (un anno per `/assets/*`, nessuna cache per `index.html`).

## 7. PostgreSQL esterno

1. Crea un ruolo con il diritto di creare database: `CREATE ROLE cadenza LOGIN PASSWORD '…' CREATEDB;`. Serve la versione 16 o successiva; la 18 è consigliata, perché i backup usano `pg_dump` 18.
2. In `.env` togli `postgres` da `COMPOSE_PROFILES` e imposta:

   ```bash
   POSTGRES_HOST=db.conservatorio.it
   POSTGRES_PORT=5432
   POSTGRES_USER=cadenza
   POSTGRES_PASSWORD=…
   POSTGRES_SSLMODE=require
   ```

3. Prosegui con `docker compose run --rm setup` e `docker compose up -d`. Il setup crea `cadenza_platform` e il database dell'istituto `cadenza_<id>`: per questo il ruolo deve avere `CREATEDB`.

## 8. Risoluzione dei problemi

| Sintomo                                                               | Causa e rimedio                                                                                                                                                                                  |
| --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `{"code":"TENANT_NOT_FOUND"}` aprendo il sito                         | L'host della richiesta non è quello di `PUBLIC_URL` (o di `PUBLIC_HOST_ALIASES`). Con un proxy, controlla `proxy_set_header Host $host`. Un indirizzo IP non apre mai l'istituto: serve il nome. |
| `TENANT_NOT_FOUND` subito dopo l'installazione                        | Il setup non è stato eseguito: `docker compose run --rm setup`. Nei log del core compare «nessun istituto configurato».                                                                          |
| Il core non parte: `config: JWT_SECRET …` o `SETTINGS_ENCRYPTION_KEY` | Mancano i segreti in `.env` (obbligatori in produzione).                                                                                                                                         |
| Il core non parte: `PUBLIC_URL …`                                     | Serve `https://nome.dominio` senza percorso. In prova locale va bene `http://cadenza.localhost:3100`, ma non `localhost` da solo.                                                                |
| `403` su ogni modifica (salvataggi, prenotazioni)                     | L'origine del browser non coincide con `PUBLIC_URL`. In produzione serve https senza porta esplicita. Per altre origini (es. un'app) usa `ORIGIN_GUARD_EXTRA_ORIGINS`.                           |
| Le mail non partono                                                   | Configura `SMTP_*` in `.env` o la posta in _Impostazioni Server → Servizi → Servizio Posta_. I log del worker (`docker compose logs worker`) mostrano gli errori SMTP; la coda riprova da sola.  |
| `backup … pg_dump non trovato` o versione diversa                     | Il server PostgreSQL esterno è più recente di `pg_dump` 18: usa un server 18 o precedente.                                                                                                       |
| Certificato non emesso da Caddy                                       | DNS non ancora propagato o porte 80/443 chiuse: `docker compose logs caddy`.                                                                                                                     |
| Memoria                                                               | `docker stats`. I limiti si cambiano in `.env` (`*_MEMORY_LIMIT`, `*_GOMEMLIMIT`).                                                                                                               |

Comandi utili:

```bash
docker compose logs -f core worker             # log
docker compose exec core cadenza version       # versione in esecuzione
docker compose run --rm cli help               # comandi disponibili
docker compose exec postgres psql -U cadenza -d cadenza_platform -c 'select slug, canonical_host, status, schema_version from institutes'
```

## 9. Riferimento

| Servizio    | Immagine             | Ruolo                                                                             |
| ----------- | -------------------- | --------------------------------------------------------------------------------- |
| `postgres`  | `postgres:18-alpine` | database (profilo `postgres`)                                                     |
| `core`      | Cadenza              | API, interfaccia web, migrazioni all'avvio; healthcheck su `/api/health`          |
| `worker`    | Cadenza              | mail, promemoria, retention, backup pianificati                                   |
| `processor` | Cadenza              | export Excel pianificato (profilo `excel`)                                        |
| `setup`     | Cadenza              | `cadenza setup`, una tantum                                                       |
| `cli`       | Cadenza              | `import-1x`, `restore`, `version`, con la cartella `import/` montata in `/import` |
| `caddy`     | `caddy:2-alpine`     | HTTPS automatico (profilo `caddy`)                                                |

Volumi: `pgdata` (database), `uploads` (file caricati), `backups`, `exports` (Excel), `audit` (archivio del registro di audit), `caddy_data` (certificati).

L'immagine (`deploy/selfhost/Dockerfile`) contiene i binari Go statici `cadenza`, `cadenza-core`, `cadenza-worker` e `cadenza-processor`, la build del frontend, i manuali e `pg_dump`/`psql` 18. Gira con l'utente non root `cadenza` (uid 10001) ed è costruita per `linux/amd64` e `linux/arm64`; le versioni rilasciate sono pubblicate su `ghcr.io/danilorussosax/cadenza` (workflow `.github/workflows/selfhost-image.yml`).

Le variabili sono descritte in `deploy/selfhost/.env.example`. Il comportamento segue la regola della 1.x: un valore assente prende il default, un valore non valido blocca l'avvio con un messaggio.
