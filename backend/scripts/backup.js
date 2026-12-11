#!/usr/bin/env node
'use strict';

/**
 * Cadenza — backup script.
 *
 * Crea un archivio backups/backup-YYYY-MM-DD-HHmm.tar.gz contenente:
 *   - SQLite: snapshot atomico del DB (VACUUM INTO) + cartella uploads
 *   - Postgres: dump SQL via pg_dump + cartella uploads
 *
 * Usabile come modulo (`require('./backup').performBackup()`) o da CLI:
 *   $ node backend/scripts/backup.js
 *   $ npm run backup
 *
 * Variabili env opzionali:
 *   BACKUP_DIR      → dove salvare i file (default: project_root/backups)
 *   BACKUP_KEEP_DAILY   (default 30, 1–365)
 *   BACKUP_KEEP_WEEKLY  (default 12, 1–104)
 *   BACKUP_KEEP_MONTHLY (default 12, 1–60)
 * lette da lib/config.js: un valore non valido blocca l'avvio (ConfigError).
 *
 * La rotazione mantiene UN backup per giorno (ultimi 30), uno per
 * settimana ISO (ultime 12) e uno per mese (ultimi 12). Tutti gli altri
 * vengono eliminati al termine di ogni run. Le soglie effettive sono quelle
 * salvate dall'admin (BackupSettings) se presenti, altrimenti quelle env.
 */

require('dotenv').config({ quiet: true, path: require('path').join(__dirname, '..', '.env') });

const fs = require('fs');
const os = require('os');
const path = require('path');
const { spawn } = require('child_process');
const dayjs = require('dayjs');
const utc = require('dayjs/plugin/utc');
const timezone = require('dayjs/plugin/timezone');

dayjs.extend(utc);
dayjs.extend(timezone);

// Nomi-file backup in Europe/Rome: i tarball devono allinearsi all'orario
// locale italiano mostrato dall'admin in UI/log, non al TZ del processo.
const TS_TZ = 'Europe/Rome';

const PROJECT_ROOT = path.resolve(__dirname, '..', '..');

const BACKUP_DIR = process.env.BACKUP_DIR
  ? path.resolve(process.env.BACKUP_DIR)
  : path.join(PROJECT_ROOT, 'backups');
const UPLOADS_DIR = require('../services/storage').dir;

const { getConfig } = require('../lib/config');

// backup-YYYY-MM-DD-HHmm.tar.gz; più backup nello stesso minuto prendono il
// suffisso -2, -3… invece di sovrascriversi.
const FILENAME_REGEX =
  /^backup-(\d{4})-(\d{2})-(\d{2})-(\d{2})(\d{2})(?:-([1-9]\d{0,2}))?\.tar\.gz$/;

// ─────────────────────────────────────────────────────────────────────
// Util
// ─────────────────────────────────────────────────────────────────────

function pad(n) {
  return String(n).padStart(2, '0');
}

function timestamp(date = new Date()) {
  return dayjs(date).tz(TS_TZ).format('YYYY-MM-DD-HHmm');
}

function ensureDir(p) {
  if (!fs.existsSync(p)) fs.mkdirSync(p, { recursive: true });
}

function spawnPromise(cmd, args, opts = {}) {
  return new Promise((resolve, reject) => {
    const p = spawn(cmd, args, { stdio: 'inherit', ...opts });
    p.on('error', reject);
    p.on('exit', (code) => {
      if (code === 0) resolve();
      else reject(new Error(`${cmd} exited with code ${code}`));
    });
  });
}

function isoWeekKey(date) {
  // ISO week numbering: Monday = day 1
  const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()));
  const dayNum = d.getUTCDay() || 7;
  d.setUTCDate(d.getUTCDate() + 4 - dayNum);
  const yearStart = new Date(Date.UTC(d.getUTCFullYear(), 0, 1));
  const weekNo = Math.ceil(((d - yearStart) / 86400000 + 1) / 7);
  return `${d.getUTCFullYear()}-W${pad(weekNo)}`;
}

function parseFilenameDate(filename) {
  const m = FILENAME_REGEX.exec(filename);
  if (!m) return null;
  const [, y, mo, d, h, mi] = m;
  return new Date(`${y}-${mo}-${d}T${h}:${mi}:00`);
}

/** Progressivo nello stesso minuto (1 senza suffisso). */
function filenameSeq(filename) {
  return Number(FILENAME_REGEX.exec(filename)?.[6] ?? 1);
}

/** Dal più recente: data del nome, poi progressivo nello stesso minuto. */
function newestFirst(a, b) {
  return b.date - a.date || filenameSeq(b.name) - filenameSeq(a.name);
}

// ─────────────────────────────────────────────────────────────────────
// Backup engines
// ─────────────────────────────────────────────────────────────────────

async function backupSqlite(stagingDir) {
  // Lazy require — solo quando serve, evita di toccare il DB se non SQLite
  const { sequelize } = require('../models');
  const targetDb = path.join(stagingDir, 'conservatory.sqlite');
  // VACUUM INTO produce uno snapshot atomico anche se il DB è in uso
  await sequelize.query(`VACUUM INTO '${targetDb.replace(/'/g, "''")}'`);
}

const { resolvePgDump } = require('../lib/pgBin');

async function backupPostgres(stagingDir) {
  const host = process.env.DB_HOST || 'localhost';
  const port = process.env.DB_PORT || '5432';
  const user = process.env.DB_USER;
  const database = process.env.DB_NAME;
  const password = process.env.DB_PASSWORD;
  if (!user || !database) {
    throw new Error('DB_USER e DB_NAME devono essere definiti per il backup Postgres');
  }
  const sqlPath = path.join(stagingDir, 'database.sql');
  const pgDump = resolvePgDump();
  try {
    await spawnPromise(
      pgDump,
      [
        '-h',
        host,
        '-p',
        String(port),
        '-U',
        user,
        '-d',
        database,
        '--no-owner',
        '--no-acl',
        '--clean',
        '--if-exists',
        '-f',
        sqlPath,
      ],
      { env: { ...process.env, PGPASSWORD: password || '' } },
    );
  } catch (err) {
    if (err.code === 'ENOENT') {
      const e = new Error(
        `pg_dump non trovato. Imposta PG_DUMP_PATH nell'env per indicarne il path completo (es. /Library/PostgreSQL/18/bin/pg_dump), oppure aggiungi la directory bin di Postgres al PATH del processo Node.`,
      );
      e.cause = err;
      throw e;
    }
    throw err;
  }
}

// ─────────────────────────────────────────────────────────────────────
// Rotation
// ─────────────────────────────────────────────────────────────────────

function rotate(opts = {}) {
  // Soglie passate dal chiamante (config effettiva: DB > env); senza, il
  // baseline env validato da lib/config.js.
  const c = getConfig();
  const keepDaily = Number.isFinite(opts.keepDaily) ? opts.keepDaily : c.BACKUP_KEEP_DAILY;
  const keepWeekly = Number.isFinite(opts.keepWeekly) ? opts.keepWeekly : c.BACKUP_KEEP_WEEKLY;
  const keepMonthly = Number.isFinite(opts.keepMonthly) ? opts.keepMonthly : c.BACKUP_KEEP_MONTHLY;

  if (!fs.existsSync(BACKUP_DIR)) return { kept: [], deleted: [] };

  const all = fs
    .readdirSync(BACKUP_DIR)
    .filter((f) => FILENAME_REGEX.test(f))
    .map((name) => ({ name, date: parseFilenameDate(name) }))
    .filter((f) => f.date)
    .sort(newestFirst);

  const keep = new Set();
  const groupBy = (items, keyFn, max) => {
    const seen = new Map();
    for (const it of items) {
      const k = keyFn(it.date);
      if (!seen.has(k)) {
        seen.set(k, it);
        if (seen.size >= max) break;
      }
    }
    return [...seen.values()];
  };

  groupBy(all, (d) => d.toISOString().slice(0, 10), keepDaily).forEach((it) => keep.add(it.name));
  groupBy(all, isoWeekKey, keepWeekly).forEach((it) => keep.add(it.name));
  groupBy(all, (d) => d.toISOString().slice(0, 7), keepMonthly).forEach((it) => keep.add(it.name));

  const deleted = [];
  for (const it of all) {
    if (!keep.has(it.name)) {
      fs.unlinkSync(path.join(BACKUP_DIR, it.name));
      deleted.push(it.name);
    }
  }
  return { kept: [...keep], deleted };
}

// ─────────────────────────────────────────────────────────────────────
// Main
// ─────────────────────────────────────────────────────────────────────

// ─────────────────────────────────────────────────────────────────────
// Esclusività e scrittura atomica
// ─────────────────────────────────────────────────────────────────────

// Un solo backup alla volta: flag in processo (scheduler, POST /now, CLI
// nello stesso processo) e, su PostgreSQL, advisory lock di transazione che
// vale anche fra istanze PM2 e processi CLI. Chiave a due interi "CA" "BK",
// la stessa del backup della 2.0.
const PG_LOCK_CLASS = 0x4341;
const PG_LOCK_OBJ = 0x424b;
// Prefisso dei file in scrittura: nascosti, fuori da FILENAME_REGEX e dal
// glob backup-*.tar.gz, quindi mai elencati, ruotati o ripristinati.
const PARTIAL_PREFIX = '.partial-';
const STALE_PARTIAL_MS = 6 * 60 * 60 * 1000;

let backupInProgress = false;

function isBackupInProgress() {
  return backupInProgress;
}

function busyError() {
  return Object.assign(new Error('Un altro backup è già in corso'), {
    code: 'BACKUP_IN_PROGRESS',
    status: 409,
  });
}

/**
 * Su PostgreSQL apre una transazione che tiene l'advisory lock del backup
 * fino a `release()`. Il lock di transazione (non di sessione) funziona anche
 * dietro PgBouncer in transaction pooling.
 */
async function acquireDbLock(dialect) {
  if (dialect !== 'postgres') return async () => {};
  const { sequelize } = require('../models');
  const t = await sequelize.transaction();
  try {
    const [rows] = await sequelize.query(
      `SELECT pg_try_advisory_xact_lock(${PG_LOCK_CLASS}, ${PG_LOCK_OBJ}) AS locked`,
      { transaction: t },
    );
    if (!rows[0]?.locked) throw busyError();
  } catch (err) {
    await t.rollback().catch(() => {});
    throw err;
  }
  return () => t.commit().catch(() => {});
}

/** Rimuove i file parziali lasciati da un backup interrotto (crash). */
function removeStalePartials(dir) {
  for (const f of fs.readdirSync(dir)) {
    if (!f.startsWith(PARTIAL_PREFIX)) continue;
    const fp = path.join(dir, f);
    try {
      if (Date.now() - fs.statSync(fp).mtimeMs > STALE_PARTIAL_MS) fs.unlinkSync(fp);
    } catch {
      /* già rimosso */
    }
  }
}

/**
 * Pubblica il file completo con un nome che non sovrascrive nulla:
 * backup-<ts>.tar.gz, poi backup-<ts>-2.tar.gz, -3… `link` fallisce se il
 * nome esiste (atomico); dove gli hard link non sono disponibili si ripiega
 * su controllo + rename, comunque sotto il lock del backup.
 */
function publishUnique(tmpPath, dir, stamp) {
  for (let n = 1; n < 1000; n += 1) {
    const name = n === 1 ? `backup-${stamp}.tar.gz` : `backup-${stamp}-${n}.tar.gz`;
    const target = path.join(dir, name);
    try {
      fs.linkSync(tmpPath, target);
      fs.unlinkSync(tmpPath);
      return { name, target };
    } catch (err) {
      if (err.code === 'EEXIST') continue;
      if (!['EPERM', 'ENOTSUP', 'EXDEV', 'ENOSYS'].includes(err.code)) throw err;
      if (fs.existsSync(target)) continue;
      fs.renameSync(tmpPath, target);
      return { name, target };
    }
  }
  throw new Error(`Troppi backup con il timestamp ${stamp}`);
}

async function performBackup(opts = {}) {
  // Il flag si prende prima di qualunque await: due chiamate ravvicinate
  // non possono passare entrambe.
  if (backupInProgress) throw busyError();
  backupInProgress = true;
  const dialect = (process.env.DB_DIALECT || 'sqlite').toLowerCase();
  let releaseDbLock = async () => {};
  try {
    releaseDbLock = await acquireDbLock(dialect);
    return await runBackup(opts, dialect);
  } finally {
    await releaseDbLock();
    backupInProgress = false;
  }
}

async function retentionFor(opts) {
  const given = ['keepDaily', 'keepWeekly', 'keepMonthly'].every((k) => Number.isFinite(opts[k]));
  // Require pigro: backupScheduler importa questo modulo.
  const cfg = given ? opts : await require('../services/backupScheduler').loadEffectiveConfig();
  return { keepDaily: cfg.keepDaily, keepWeekly: cfg.keepWeekly, keepMonthly: cfg.keepMonthly };
}

async function runBackup(opts, dialect) {
  ensureDir(BACKUP_DIR);

  const stagingDir = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-bkp-'));
  const explicitPath = opts.outputPath ? path.resolve(opts.outputPath) : null;
  const outputDir = explicitPath ? path.dirname(explicitPath) : BACKUP_DIR;
  ensureDir(outputDir);
  if (!explicitPath) removeStalePartials(outputDir);
  // Il tar si scrive su un file temporaneo nella stessa cartella e diventa
  // visibile col nome finale solo a scrittura completata: un crash o un
  // errore non lasciano mai un archivio troncato con un nome valido.
  const tmpPath = path.join(
    outputDir,
    `${PARTIAL_PREFIX}${process.pid}-${Date.now()}-${Math.random().toString(36).slice(2)}.tar.gz`,
  );

  try {
    // 1. dump del DB nello staging
    if (dialect === 'sqlite') {
      await backupSqlite(stagingDir);
    } else if (dialect === 'postgres') {
      await backupPostgres(stagingDir);
    } else {
      throw new Error(`Dialetto DB non supportato: ${dialect}`);
    }

    // 2. copia uploads (se esiste)
    if (fs.existsSync(UPLOADS_DIR)) {
      const target = path.join(stagingDir, 'uploads');
      fs.cpSync(UPLOADS_DIR, target, { recursive: true });
    }

    // 3. manifest
    fs.writeFileSync(
      path.join(stagingDir, 'manifest.json'),
      JSON.stringify(
        {
          version: 1,
          createdAt: new Date().toISOString(),
          dialect,
          contents: ['db', 'uploads', 'manifest'],
          appVersion: require('../package.json').version,
        },
        null,
        2,
      ),
    );

    // 4. tar.gz
    await spawnPromise('tar', ['-czf', tmpPath, '-C', stagingDir, '.']);
    let outputName;
    let outputPath;
    if (explicitPath) {
      fs.renameSync(tmpPath, explicitPath);
      outputName = path.basename(explicitPath);
      outputPath = explicitPath;
    } else {
      ({ name: outputName, target: outputPath } = publishUnique(tmpPath, outputDir, timestamp()));
    }

    // 5. rotazione con le soglie passate o, in loro assenza (POST /now, CLI),
    // con quelle effettive dello scheduler: salvate dall'admin, altrimenti env.
    const rot = opts.skipRotation
      ? { kept: [outputPath], deleted: [] }
      : rotate(await retentionFor(opts));

    const stats = fs.statSync(outputPath);
    const result = {
      file: outputName,
      path: outputPath,
      sizeBytes: stats.size,
      dialect,
      kept: rot.kept.length,
      deleted: rot.deleted,
    };
    return result;
  } finally {
    fs.rmSync(tmpPath, { force: true });
    try {
      fs.rmSync(stagingDir, { recursive: true, force: true });
    } catch {
      /* ignore */
    }
  }
}

function listBackups() {
  if (!fs.existsSync(BACKUP_DIR)) return [];
  return fs
    .readdirSync(BACKUP_DIR)
    .filter((f) => FILENAME_REGEX.test(f))
    .map((f) => {
      const stat = fs.statSync(path.join(BACKUP_DIR, f));
      return {
        file: f,
        sizeBytes: stat.size,
        createdAt: parseFilenameDate(f)?.toISOString() ?? stat.mtime.toISOString(),
        modifiedAt: stat.mtime.toISOString(),
      };
    })
    .sort(
      (a, b) =>
        (a.createdAt < b.createdAt ? 1 : a.createdAt > b.createdAt ? -1 : 0) ||
        filenameSeq(b.file) - filenameSeq(a.file),
    );
}

function deleteBackup(filename) {
  if (!FILENAME_REGEX.test(filename)) {
    throw new Error('Nome file non valido');
  }
  const fp = path.join(BACKUP_DIR, filename);
  if (!fs.existsSync(fp)) throw new Error('File non trovato');
  fs.unlinkSync(fp);
}

module.exports = {
  performBackup,
  listBackups,
  deleteBackup,
  rotate,
  isBackupInProgress,
  FILENAME_REGEX,
  BACKUP_DIR,
};

// ─────────────────────────────────────────────────────────────────────
// CLI
// ─────────────────────────────────────────────────────────────────────

if (require.main === module) {
  const startedAt = Date.now();
  console.log(`[backup] inizio · destinazione: ${BACKUP_DIR}`);
  performBackup()
    .then((res) => {
      const dur = ((Date.now() - startedAt) / 1000).toFixed(1);
      const sizeMb = (res.sizeBytes / 1024 / 1024).toFixed(2);
      console.log(`[backup] ✓ ${res.file} (${sizeMb} MB · ${dur}s)`);
      if (res.deleted.length) {
        console.log(`[backup] rimossi ${res.deleted.length} file obsoleti dalla rotazione`);
      }
    })
    .catch((err) => {
      console.error('[backup] ✗ errore:', err.message);
      process.exitCode = 1;
    })
    .finally(async () => {
      try {
        const { sequelize } = require('../models');
        await sequelize.close();
      } catch {
        /* ignore */
      }
    });
}
