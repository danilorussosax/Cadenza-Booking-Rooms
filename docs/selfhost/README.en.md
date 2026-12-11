# Cadenza 2.0 self-hosted: installing with Docker Compose

> 🇮🇹 [Versione italiana](README.md)

Cadenza 2.0 can run in two ways from the same code:

- **self-hosted**: the conservatory installs it on its own server. This guide covers this mode;
- **SaaS**: many institutes on one platform, managed from a console (in development).

In self-hosted mode (`CADENZA_MODE=selfhost`, already set in the image):

- there is a single institute, reachable at the address in `PUBLIC_URL` and at any aliases. Other hosts get `404 TENANT_NOT_FOUND`;
- every module (Monte Ore, instrument loans) is included. The administrator turns them on and off in _Server settings → Modules_, as in 1.x;
- no control plane is needed. The registry (`cadenza_platform`) and the institute database live on the same PostgreSQL server, and `cadenza setup` creates both.

## Contents

1. [Requirements](#1-requirements)
2. [Installation](#2-installation)
3. [Upgrading](#3-upgrading)
4. [Backup and restore](#4-backup-and-restore)
5. [Migrating from 1.x](#5-migrating-from-1x)
6. [HTTPS: Caddy or an existing reverse proxy](#6-https-caddy-or-an-existing-reverse-proxy)
7. [External PostgreSQL](#7-external-postgresql)
8. [Troubleshooting](#8-troubleshooting)
9. [Reference](#9-reference)

## 1. Requirements

| Item     | Minimum                                                                                                                            |
| -------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Server   | Linux x86-64 or ARM64, 2 vCPU, **4 GB RAM**, 20 GB disk (plus room for backups)                                                    |
| Software | Docker Engine 25 or later with the Compose plugin v2.20 or later (`docker compose version`)                                        |
| Network  | a domain name (e.g. `bookings.conservatory.edu`) with an A/AAAA DNS record pointing to the server; ports 80 and 443 open for HTTPS |
| Mail     | an SMTP server for sign-in codes, password resets and notifications                                                                |

Idle memory, as a guide (CI measures it on every build): PostgreSQL 100–250 MB, core 30–60 MB, worker 20–40 MB, Caddy 20–40 MB. The container limits in `deploy/selfhost/docker-compose.yml` stay below 2 GB in total: PostgreSQL 1 GB, core 512 MB, worker 256 MB, Caddy 128 MB.

## 2. Installation

```bash
# 1. Get Cadenza (with the published image, deploy/selfhost is all you need)
git clone https://github.com/danilorussosax/Cadenza-Booking-Rooms.git cadenza
cd cadenza/deploy/selfhost

# 2. Configuration
cp .env.example .env
chmod 600 .env
openssl rand -hex 32   # → JWT_SECRET
openssl rand -hex 32   # → SETTINGS_ENCRYPTION_KEY
openssl rand -hex 24   # → POSTGRES_PASSWORD
nano .env              # CADENZA_VERSION, PUBLIC_URL, INSTITUTE_NAME, ADMIN_EMAIL, the three secrets, SMTP_*

# 3. Image: pulled ready-made from ghcr.io, nothing to compile…
docker compose pull
#    …or built from source (5–10 minutes the first time)
# docker compose build
```

The published image is `ghcr.io/danilorussosax/cadenza`, for `linux/amd64` and `linux/arm64`. `CADENZA_VERSION` in `.env` selects the tag:

| Tag            | Content                                                                       |
| -------------- | ----------------------------------------------------------------------------- |
| `2.0.1`        | one exact version, never rewritten (recommended: you upgrade when you decide) |
| `2.0`          | the latest stable 2.0.x: `docker compose pull` brings the fixes               |
| `latest`       | the latest stable version                                                     |
| `2.0.0-beta.1` | a test release (pre-releases never move `2.0` or `latest`)                    |

`docker compose build` remains the option for building from source (for example from a version checkout, `git checkout v2.0.1`): the built image gets the same name, `ghcr.io/danilorussosax/cadenza:<CADENZA_VERSION>`, so do not run `docker compose pull` afterwards, as it would replace it with the published one.

```bash

# 4. Database, institute and first administrator (once)
docker compose run --rm setup

# 5. Start
docker compose up -d
docker compose ps
```

If `ADMIN_PASSWORD` is empty, setup asks for the administrator password. It is not echoed and must have at least 10 characters, one uppercase letter and one digit. When setup finishes it prints the institute address.

Open `PUBLIC_URL` in a browser and sign in with the administrator email and password. On first sign-in Cadenza asks the administrator to turn on two-factor authentication. This needs SMTP, or must happen within `TWO_FA_GRACE_DAYS` days (7 by default).

You can run `docker compose run --rm setup` again at any time. It only creates what is missing and never changes existing data or the existing account. If the administrator password is lost:

```bash
docker compose run --rm cli setup -reimposta-password   # uses ADMIN_PASSWORD, asks for it if empty
```

Setup also loads the 1.x starter data: course levels, booking rules, booking types and contract types. Set `SETUP_DEFAULT_DATA=false` to start without it. Buildings, rooms and courses are added from the web interface or with the Excel import.

## 3. Upgrading

```bash
cd cadenza/deploy/selfhost
docker compose exec core cadenza version     # running version

# 1. A backup before changing version (§ 4): Server settings → Services → Backups

# 2. New version in .env (e.g. 2.0.0 → 2.0.1), then pull and restart
sed -i 's/^CADENZA_VERSION=.*/CADENZA_VERSION=2.0.1/' .env
docker compose pull
docker compose up -d

# 3. Check
docker compose ps
docker compose exec core cadenza version     # must say 2.0.1
```

Available versions are listed on the package page on GitHub (_Packages → cadenza_) and in the release notes. With an image built from source, step 2 becomes `git fetch --tags && git checkout v2.0.1 && docker compose build && docker compose up -d`.

On startup the core brings both the registry and the institute database up to the new schema. A database lock stops two processes from applying migrations at the same time. The worker starts only once the core answers. To roll back, set the previous version again, as long as the new version's migrations were additive only (the release notes say so). Otherwise restore the backup taken before the upgrade.

Take a manual backup before every upgrade (§ 4).

## 4. Backup and restore

**What a backup contains.** The worker takes a daily backup at 02:30 (`BACKUP_TICK_HOUR`/`BACKUP_TICK_MINUTE`, institute time zone). It writes it to the `backups` volume under `/data/backups/<institute id>/` and keeps 30 daily, 12 weekly and 12 monthly copies (`BACKUP_KEEP_*`). Administrators see the backups in _Server settings → Services → Backups_, where they can also start one and download it.

Every backup (`backup-YYYY-MM-DD-HHmm.tar.gz`) is complete, in the same format as 1.x:

| Entry            | Content                                                            |
| ---------------- | ------------------------------------------------------------------ |
| `database.sql`   | the institute database (`pg_dump`)                                 |
| `uploads/<file>` | the **uploaded files** (logos, room and user photos, posters)      |
| `manifest.json`  | date, Cadenza version, number and total size of the uploaded files |

The integrity check after every backup also covers the uploaded files: all those listed in the manifest must be there, with the same total size.

Uploaded files make every backup larger by their size (photos and logos are already compressed): with 300 MB of files and the default rotation (up to 54 backups) the `backups` volume needs about 16 GB. If space is tight, lower `BACKUP_KEEP_*` or set `BACKUP_INCLUDE_UPLOADS=false`: backups will hold only the database and the files must be copied separately from the `uploads` volume (`docker compose cp core:/data/uploads ./copy/uploads`).

**Off-server copy** (schedule it with cron, for example every night at 04:00):

```bash
cd /path/to/cadenza/deploy/selfhost
docker compose cp core:/data/backups ./copy/backups
rsync -a ./copy/ backup@other-server:/backup/cadenza/   # or rclone to external storage
```

**Restore** a backup from the institute folder or an external file:

```bash
docker compose run --rm cli restore backup-2026-12-10-0230.tar.gz       # name in the backup folder
cp /path/to/backup.tar.gz import/
docker compose run --rm cli restore /import/backup.tar.gz               # external file
docker compose run --rm cli restore -verifica /import/backup.tar.gz     # check only
```

The restore runs while the service is up. During the restore the institute is suspended (it answers 503) and Cadenza waits `RESTORE_DRAIN`, 35 s by default, for the core and the worker to stop using it. It then saves a snapshot of the current database and uploaded files in `/data/backups/<id>/snapshots/` (a complete backup, restorable with `restore`), loads the dump in a single transaction, replaces the uploaded files folder with the backup's files, applies migrations and reactivates the institute. If loading fails, database and files stay as they were and the institute stays suspended. Check the error and run the restore again.

The backup's files are extracted into a temporary folder next to the institute folder before anything is touched, with the same checks as the archive: no links, no paths outside the folder, regular files only. The folder is then swapped in one step. A backup without `uploads/` (taken with `BACKUP_INCLUDE_UPLOADS=false`) leaves the current files as they are.

To rebuild on a new server: install Cadenza (§ 2) with **the same `SETTINGS_ENCRYPTION_KEY`**, run `setup`, then `restore` the backup: database and uploaded files come back together. Only with `BACKUP_INCLUDE_UPLOADS=false` must the files be copied back into the volume by hand (`docker compose cp ./copy/uploads/. core:/data/uploads/<institute id>/`).

## 5. Migrating from 1.x

You need the 1.x backup (`backup-YYYY-MM-DD-HHmm.tar.gz`, from the _Backup_ panel or `npm --prefix backend run backup`) and the 1.x `SETTINGS_ENCRYPTION_KEY` (`backend/.env`).

1. Install 2.0 (§ 2) with **the same `SETTINGS_ENCRYPTION_KEY` as 1.x**. Otherwise the SMTP, OAuth and bot passwords stored in the database become unreadable. If you also reuse the same `JWT_SECRET`, users stay signed in.
2. Run setup (`docker compose run --rm setup`).
3. Copy the backup and, if it does not contain `uploads/`, the 1.x uploads folder (`backend/uploads`) too:

   ```bash
   cp /path/backup-2026-12-10-0230.tar.gz import/
   cp -r /path/cadenza-1x/backend/uploads import/uploads     # only if needed
   docker compose run --rm cli import-1x -verifica /import/backup-2026-12-10-0230.tar.gz
   docker compose run --rm cli import-1x /import/backup-2026-12-10-0230.tar.gz
   # or, with the uploads folder:
   docker compose run --rm cli import-1x /import/backup-2026-12-10-0230.tar.gz -uploads /import/uploads
   ```

The import uses the same restore as § 4. Before loading the dump it checks it and rejects `psql` meta-commands and statements outside the schema. It then records the 1.x schema as migration `00001` and applies the later ones. Uploaded files (the backup's `uploads/`, or the folder given with `-uploads`) keep their names in the institute folder, so their addresses (`/storage/<file>`) do not change. Files from the backup replace the institute folder; with `-uploads` they are added to the existing ones. Subfolders and names that are not allowed are discarded and counted in the summary.

After the import, the 1.x users and passwords apply. The administrator created by setup is gone, unless it also existed in 1.x. Finally, point DNS to the new server and switch 1.x off: the two versions must never write at the same time.

## 6. HTTPS: Caddy or an existing reverse proxy

### Caddy (recommended)

With `caddy` in `COMPOSE_PROFILES` (the `.env.example` default) and `PUBLIC_URL=https://…`, Caddy obtains and renews the Let's Encrypt certificate on its own and redirects http → https. The configuration is in `deploy/selfhost/Caddyfile`. DNS must already point to the server and ports 80/443 must be free.

### An existing reverse proxy (nginx, Apache)

Remove `caddy` from `COMPOSE_PROFILES`. The core listens on `127.0.0.1:${CORE_PORT}` (3100 by default). Example for nginx with certbot:

```nginx
server {
    listen 443 ssl http2;
    server_name bookings.conservatory.edu;

    ssl_certificate     /etc/letsencrypt/live/bookings.conservatory.edu/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/bookings.conservatory.edu/privkey.pem;

    client_max_body_size 210m;   # imports and backups uploaded from the UI

    location / {
        proxy_pass http://127.0.0.1:3100;
        proxy_set_header Host $host;                 # required: the institute is resolved from the host
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;
        proxy_buffering off;                         # real-time events
    }
}

server {
    listen 80;
    server_name bookings.conservatory.edu;
    return 301 https://$host$request_uri;
}
```

Cadenza sets the security headers itself (CSP, HSTS, X-Frame-Options, …), so do not repeat them in the proxy. Asset caching is already set: one year for `/assets/*`, no caching for `index.html`.

## 7. External PostgreSQL

1. Create a role that can create databases: `CREATE ROLE cadenza LOGIN PASSWORD '…' CREATEDB;`. You need version 16 or later; 18 is recommended because backups use `pg_dump` 18.
2. In `.env`, remove `postgres` from `COMPOSE_PROFILES` and set:

   ```bash
   POSTGRES_HOST=db.conservatory.edu
   POSTGRES_PORT=5432
   POSTGRES_USER=cadenza
   POSTGRES_PASSWORD=…
   POSTGRES_SSLMODE=require
   ```

3. Continue with `docker compose run --rm setup` and `docker compose up -d`. Setup creates `cadenza_platform` and the institute database `cadenza_<id>`, which is why the role needs `CREATEDB`.

## 8. Troubleshooting

| Symptom                                                                      | Cause and fix                                                                                                                                                                              |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `{"code":"TENANT_NOT_FOUND"}` when opening the site                          | The request host is not the one in `PUBLIC_URL` (or `PUBLIC_HOST_ALIASES`). Behind a proxy, check `proxy_set_header Host $host`. An IP address never opens the institute: use the name.    |
| `TENANT_NOT_FOUND` right after installing                                    | Setup has not run: `docker compose run --rm setup`. The core log says "nessun istituto configurato".                                                                                       |
| The core does not start: `config: JWT_SECRET …` or `SETTINGS_ENCRYPTION_KEY` | The secrets are missing from `.env` (required in production).                                                                                                                              |
| The core does not start: `PUBLIC_URL …`                                      | Use `https://name.domain` with no path. For a local test `http://cadenza.localhost:3100` works, but a bare `localhost` does not.                                                           |
| `403` on every change (saving, booking)                                      | The browser origin does not match `PUBLIC_URL`. Production needs https with no explicit port. For other origins (e.g. an app) use `ORIGIN_GUARD_EXTRA_ORIGINS`.                            |
| Mail is not sent                                                             | Set `SMTP_*` in `.env` or the mail settings in _Server settings → Services → Mail service_. The worker log (`docker compose logs worker`) shows SMTP errors; the queue retries on its own. |
| `backup … pg_dump not found` or version mismatch                             | The external PostgreSQL server is newer than `pg_dump` 18: use server version 18 or earlier.                                                                                               |
| Caddy does not get a certificate                                             | DNS not propagated yet or ports 80/443 closed: `docker compose logs caddy`.                                                                                                                |
| Memory                                                                       | `docker stats`. Change the limits in `.env` (`*_MEMORY_LIMIT`, `*_GOMEMLIMIT`).                                                                                                            |

Useful commands:

```bash
docker compose logs -f core worker             # logs
docker compose exec core cadenza version       # running version
docker compose run --rm cli help               # available commands
docker compose exec postgres psql -U cadenza -d cadenza_platform -c 'select slug, canonical_host, status, schema_version from institutes'
```

## 9. Reference

| Service     | Image                | Role                                                                              |
| ----------- | -------------------- | --------------------------------------------------------------------------------- |
| `postgres`  | `postgres:18-alpine` | database (`postgres` profile)                                                     |
| `core`      | Cadenza              | API, web interface, migrations on startup; health check on `/api/health`          |
| `worker`    | Cadenza              | mail, reminders, retention, scheduled backups                                     |
| `processor` | Cadenza              | scheduled Excel export (`excel` profile)                                          |
| `setup`     | Cadenza              | `cadenza setup`, one-off                                                          |
| `cli`       | Cadenza              | `import-1x`, `restore`, `version`, with the `import/` folder mounted at `/import` |
| `caddy`     | `caddy:2-alpine`     | automatic HTTPS (`caddy` profile)                                                 |

Volumes: `pgdata` (database), `uploads` (uploaded files), `backups`, `exports` (Excel), `audit` (audit log archive), `caddy_data` (certificates).

The image (`deploy/selfhost/Dockerfile`) contains the static Go binaries `cadenza`, `cadenza-core`, `cadenza-worker` and `cadenza-processor`, the frontend build, the manuals and `pg_dump`/`psql` 18. It runs as the non-root user `cadenza` (uid 10001) and is built for `linux/amd64` and `linux/arm64`; released versions are published to `ghcr.io/danilorussosax/cadenza` (workflow `.github/workflows/selfhost-image.yml`).

All variables are described in `deploy/selfhost/.env.example` (comments in Italian). They follow the 1.x rule: a missing value takes the default, an invalid value stops startup with a message.
