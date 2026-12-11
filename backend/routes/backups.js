'use strict';

const express = require('express');
const path = require('path');
const fs = require('fs');
const os = require('os');
const multer = require('multer');
const { authenticate, requireRole } = require('../middleware/auth');
const {
  performBackup,
  listBackups,
  deleteBackup,
  BACKUP_DIR,
  FILENAME_REGEX,
} = require('../scripts/backup');
const backupScheduler = require('../services/backupScheduler');
const { inspectArchive } = require('../services/backupRestore');
const logger = require('../lib/logger').child({ scope: 'backups.route' });
const { domainError, httpError } = require('../lib/domainError');
const { getConfig } = require('../lib/config');

const router = express.Router();

// Multer per upload backup esterni: salva in temp e poi rinomina.
if (!fs.existsSync(BACKUP_DIR)) fs.mkdirSync(BACKUP_DIR, { recursive: true });
// Codici dei controlli d'archivio restituiti tali e quali all'upload; ogni
// altro errore (tar illeggibile, gzip troncato…) diventa BACKUP_INVALID_ARCHIVE.
const UPLOAD_REJECT_CODES = new Set([
  'BACKUP_UNSAFE_SQL',
  'BACKUP_UNSAFE_SYMLINK',
  'BACKUP_UNSAFE_HARDLINK',
  'BACKUP_UNSAFE_PATH',
  'BACKUP_BAD_MANIFEST',
]);

const uploadStorage = multer.diskStorage({
  destination: (_req, _file, cb) => cb(null, os.tmpdir()),
  filename: (_req, file, cb) => {
    const safe = path.basename(file.originalname);
    cb(null, `cadenza-upload-${Date.now()}-${safe}`);
  },
});
const backupUpload = multer({
  storage: uploadStorage,
  limits: { fileSize: 200 * 1024 * 1024 },
  fileFilter: (_req, file, cb) => {
    if (!file.originalname.endsWith('.tar.gz')) {
      return cb(new Error('Estensione non valida (atteso .tar.gz)'));
    }
    cb(null, true);
  },
});

// =====================================================
// LIST + STATUS scheduler
// =====================================================

router.get('/', authenticate, requireRole('admin'), async (req, res) => {
  const items = listBackups();
  res.json({
    backups: items,
    backupDir: BACKUP_DIR,
    scheduler: backupScheduler.getStatus(),
  });
});

router.get('/scheduler-status', authenticate, requireRole('admin'), (_req, res) => {
  res.json(backupScheduler.getStatus());
});

// =====================================================
// SETTINGS — modifica config dello scheduler da UI
// La sorgente vincente è BackupSettings (singleton id=1); env restano
// fallback per BACKUP_DIR (non modificabile da UI: errore di path
// renderebbe il backup inutilizzabile) e per il primo bootstrap.
// =====================================================

const SETTINGS_FIELDS = [
  ['autoEnabled', 'boolean'],
  ['scheduledHour', 'int', 0, 23],
  ['scheduledMinute', 'int', 0, 59],
  ['keepDaily', 'int', 1, 365],
  ['keepWeekly', 'int', 1, 104],
  ['keepMonthly', 'int', 1, 60],
  ['autoRestartEnabled', 'boolean'],
];

router.put('/settings', authenticate, requireRole('admin'), async (req, res, next) => {
  try {
    const updates = {};
    for (const [field, type, min, max] of SETTINGS_FIELDS) {
      if (!(field in (req.body || {}))) continue;
      const v = req.body[field];
      if (type === 'boolean') {
        if (typeof v !== 'boolean') {
          throw domainError('INVALID_FIELD', `${field} deve essere booleano`);
        }
        updates[field] = v;
      } else if (type === 'int') {
        const n = Number(v);
        if (!Number.isFinite(n) || n < min || n > max || !Number.isInteger(n)) {
          throw domainError('INVALID_FIELD', `${field} deve essere un intero tra ${min} e ${max}`);
        }
        updates[field] = n;
      }
    }

    if (Object.keys(updates).length === 0) {
      throw domainError('NO_UPDATES', 'Nessun campo da aggiornare');
    }

    const { BackupSettings } = require('../models');
    // La prima PUT crea la riga partendo dalla configurazione in vigore
    // (env), non dai default del modello: salvare un campo non deve
    // cambiare gli altri (es. riaccendere il backup con BACKUP_AUTO_ENABLED=false).
    const [row] = await BackupSettings.findOrCreate({
      where: { id: 1 },
      defaults: { id: 1, ...backupScheduler.envSettings() },
    });
    await row.update(updates);

    // Riprogramma il prossimo tick con i nuovi valori (autoEnabled / hour / minute).
    await backupScheduler.reschedule();

    res.json({ ok: true, scheduler: backupScheduler.getStatus() });
  } catch (err) {
    next(err);
  }
});

// =====================================================
// CREATE — backup immediato
// =====================================================

router.post('/now', authenticate, requireRole('admin'), async (req, res) => {
  try {
    const result = await performBackup();
    res.status(201).json(result);
  } catch (err) {
    if (err.code === 'BACKUP_IN_PROGRESS') {
      return res.status(409).json({ error: err.message, code: 'BACKUP_IN_PROGRESS' });
    }
    logger.error({ err }, '[backup endpoint] errore');
    res.status(500).json({ error: err.message || 'Errore esecuzione backup' });
  }
});

// =====================================================
// UPLOAD — caricamento backup esterno (per restore da copia esterna)
// =====================================================

router.post(
  '/upload',
  authenticate,
  requireRole('admin'),
  backupUpload.single('file'),
  async (req, res) => {
    try {
      if (!req.file) return res.status(400).json({ error: 'Nessun file caricato' });
      const original = path.basename(req.file.originalname);
      if (!FILENAME_REGEX.test(original)) {
        try {
          fs.unlinkSync(req.file.path);
        } catch {
          /* noop */
        }
        return res.status(400).json({
          error: 'Nome file non valido. Atteso pattern backup-YYYY-MM-DD-HHmm.tar.gz',
          code: 'INVALID_FILENAME',
        });
      }
      const target = path.resolve(BACKUP_DIR, original);
      // Difesa-in-profondità: `original` è già passato da path.basename + regex,
      // ma asseriamo il containment esplicito così un refactor a monte non può
      // reintrodurre un path traversal verso fuori da BACKUP_DIR.
      if (!target.startsWith(path.resolve(BACKUP_DIR) + path.sep)) {
        try {
          fs.unlinkSync(req.file.path);
        } catch {
          /* noop */
        }
        return res.status(400).json({ error: 'Percorso non valido', code: 'INVALID_FILENAME' });
      }
      if (fs.existsSync(target)) {
        try {
          fs.unlinkSync(req.file.path);
        } catch {
          /* noop */
        }
        return res.status(409).json({
          error: 'Esiste già un backup con questo nome. Rimuovilo prima di ricaricare.',
          code: 'FILE_EXISTS',
        });
      }
      // Stesse verifiche del ripristino: un archivio che il ripristino
      // rifiuterebbe (meta-comandi psql nel dump, link, path fuori cartella,
      // manifest non valido) non entra nella cartella dei backup.
      try {
        await inspectArchive(req.file.path);
      } catch (err) {
        try {
          fs.unlinkSync(req.file.path);
        } catch {
          /* noop */
        }
        logger.warn({ err: err.message, code: err.code }, '[backup upload] archivio rifiutato');
        const code = UPLOAD_REJECT_CODES.has(err.code) ? err.code : 'BACKUP_INVALID_ARCHIVE';
        return res.status(400).json({
          error:
            code === 'BACKUP_INVALID_ARCHIVE'
              ? 'Archivio non valido o illeggibile: atteso un backup di Cadenza.'
              : err.message,
          code,
        });
      }
      fs.renameSync(req.file.path, target);
      const stat = fs.statSync(target);
      res.status(201).json({
        file: original,
        sizeBytes: stat.size,
        message: 'Backup caricato. Ora puoi ripristinarlo dal pulsante "Ripristina".',
      });
    } catch (err) {
      try {
        fs.unlinkSync(req.file?.path);
      } catch {
        /* noop */
      }
      logger.error({ err }, '[backup upload] errore');
      res.status(500).json({ error: err.message });
    }
  },
);

// =====================================================
// DOWNLOAD
// =====================================================

router.get('/:filename/download', authenticate, requireRole('admin'), async (req, res) => {
  const filename = req.params.filename;
  if (!FILENAME_REGEX.test(filename)) {
    throw httpError(400, 'Nome file non valido');
  }
  const fp = path.join(BACKUP_DIR, filename);
  if (!fs.existsSync(fp)) throw httpError(404, 'Backup non trovato');
  res.download(fp, filename);
});

// =====================================================
// DELETE
// =====================================================

router.delete('/:filename', authenticate, requireRole('admin'), async (req, res) => {
  try {
    deleteBackup(req.params.filename);
    res.json({ ok: true });
  } catch (err) {
    res.status(400).json({ error: err.message });
  }
});

// =====================================================
// RESTORE
//
// Il ripristino live non è sicuro con pool aperti o più worker. Usare la CLI offline.
router.post('/:filename/restore', authenticate, requireRole('admin'), async (req, res) => {
  try {
    const filename = req.params.filename;
    if (!FILENAME_REGEX.test(filename)) {
      return res.status(400).json({ error: 'Nome file non valido' });
    }
    if (req.body?.confirm !== 'RESTORE') {
      return res.status(400).json({
        error: 'Conferma richiesta: il body deve contenere {"confirm":"RESTORE"}',
        code: 'CONFIRMATION_REQUIRED',
      });
    }
    const archivePath = path.join(BACKUP_DIR, filename);
    if (!fs.existsSync(archivePath)) {
      return res.status(404).json({ error: 'Backup non trovato' });
    }

    return res.status(409).json({
      code: 'RESTORE_OFFLINE_REQUIRED',
      error:
        'Il ripristino richiede manutenzione: arrestare tutte le istanze e usare backend/scripts/restore.js con --offline.',
    });
  } catch (err) {
    logger.error({ err }, '[restore endpoint] errore');
    res.status(500).json({ error: err.message, code: err.code });
  }
});

// =====================================================
// RESTART — graceful shutdown (richiede process manager: systemd / pm2)
// Risponde 202 e termina dopo 1 secondo. Il process manager riavvia.
// Senza process manager il server resta giù: per sicurezza accettiamo
// solo se AUTO_RESTART_ENABLED=true nelle env.
// =====================================================

router.post('/restart', authenticate, requireRole('admin'), (_req, res) => {
  if (!getConfig().AUTO_RESTART_ENABLED) {
    return res.status(503).json({
      error:
        'Riavvio automatico disabilitato. Imposta AUTO_RESTART_ENABLED=true e usa systemd/pm2.',
      code: 'AUTO_RESTART_DISABLED',
    });
  }
  res.status(202).json({
    message: 'Riavvio programmato tra 1 secondo. Attendi qualche istante e ricarica la pagina.',
  });
  setTimeout(() => {
    // P1-7: invece di `process.exit(0)` (chiusura brutale che bypassa scheduler
    // e pool DB), inviamo SIGTERM al nostro stesso PID. server.js ha già un
    // signal handler che chiama `safeShutdown(0)` — quel path stoppa
    // retentionScheduler/reminderScheduler/backupScheduler, drena le
    // transazioni in volo e chiude il pool Sequelize prima di uscire.
    // Su Windows `process.kill('SIGTERM')` è equivalente all'exit forzato; la
    // feature di auto-restart richiede un process manager (systemd/pm2)
    // che gira solo su Linux/macOS, quindi non degradiamo niente.
    logger.info('[restart] graceful shutdown richiesto via API admin (SIGTERM)');
    try {
      process.kill(process.pid, 'SIGTERM');
    } catch (err) {
      // Ultimissimo fallback: se per qualche ragione SIGTERM non arriva
      // (es. handler removed via test), usciamo comunque per non lasciare
      // l'utente in attesa indefinita.
      logger.error({ err }, '[restart] SIGTERM fallito, exit forzato');
      process.exit(1);
    }
  }, 1000);
});

module.exports = router;
