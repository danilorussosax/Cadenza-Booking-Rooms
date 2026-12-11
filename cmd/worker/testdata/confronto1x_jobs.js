'use strict';

/**
 * Lato 1.x del confronto dei job del worker (TestIntegrazioneConfronto1xJob):
 * carica gli scheduler della 1.x su PostgreSQL (DB_DIALECT=postgres, il
 * database del test) e, per ogni comando letto da stdin (una riga JSON),
 * esegue un passo come lo esegue lo scheduler in produzione:
 *
 *   {"op":"reminder.bookings","now":"ISO"} → reminderScheduler.tick()
 *   {"op":"reminder.ghost","now":"ISO"}    → reminderScheduler.tickGhostCancel()
 *   {"op":"reminder.loans","now":"ISO"}    → reminderScheduler.tickLoans()
 *   {"op":"reminder.waitlist","now":"ISO"} → reminderScheduler.tickWaitlist()
 *   {"op":"retention","now":"ISO"}         → il corpo di retentionScheduler.tick()
 *     per le parti portate nella 2.0: RateLimitBucket scaduti, pruneAuditLog,
 *     pruneMailOutbox. L'archivio del registro di audit (scritto dalla 1.x in
 *     backend/backups/audit) è letto, restituito e cancellato.
 *
 * L'orologio è fisso: Date senza argomenti e Date.now() valgono "now" del
 * comando (anche per Sequelize e dayjs), institutionTime.setClock idem.
 * nodemailer è sostituito: nessuna connessione SMTP; i tentativi di invio
 * sono contati e il test verifica che siano 0. Le risposte sono righe
 * "@@CONFRONTO {json}" su stdout.
 */

const RealDate = Date;
let fixedMs = null;
class FixedDate extends RealDate {
  constructor(...args) {
    if (args.length === 0 && fixedMs !== null) super(fixedMs);
    else super(...args);
  }

  static now() {
    return fixedMs !== null ? fixedMs : RealDate.now();
  }
}
global.Date = FixedDate;

const fs = require('node:fs');
const path = require('node:path');
const zlib = require('node:zlib');
const readline = require('node:readline');

const backend = path.resolve(process.argv[2] || path.join(__dirname, '..', '..', '..', 'backend'));
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));

const stats = { createTransport: 0, sendMail: 0 };
const nodemailer = fromBackend('nodemailer');
nodemailer.createTransport = () => {
  stats.createTransport++;
  return {
    sendMail: async () => {
      stats.sendMail++;
      throw new Error('confronto1x: invio SMTP vietato');
    },
    close() {},
  };
};

const reply = (obj) => process.stdout.write(`@@CONFRONTO ${JSON.stringify(obj)}\n`);

function listDir(dir) {
  try {
    return fs.readdirSync(dir);
  } catch {
    return null;
  }
}

async function main() {
  const institutionTime = require(path.join(backend, 'lib/institutionTime'));
  const emailService = require(path.join(backend, 'services/emailService'));
  // notifyNextOnSlot accoda la mail claim_waitlist senza attenderla
  // (fire-and-forget): si tengono le promesse per aspettarle prima di
  // rispondere. Va fatto prima di caricare i moduli che destrutturano
  // sendBookingEmail.
  if (require.cache[require.resolve(path.join(backend, 'services/waitlistService'))]) {
    throw new Error('waitlistService caricato prima di sendBookingEmail tracciata');
  }
  const pending = new Set();
  const originalSend = emailService.sendBookingEmail;
  emailService.sendBookingEmail = (...args) => {
    const p = originalSend.apply(emailService, args);
    pending.add(p);
    p.finally(() => pending.delete(p)).catch(() => {});
    return p;
  };
  const reminder = require(path.join(backend, 'services/reminderScheduler'));
  const retention = require(path.join(backend, 'services/retentionScheduler'));
  const { Op } = fromBackend('sequelize');
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  reply({ ready: true });

  const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of rl) {
    if (!line.trim()) continue;
    try {
      const cmd = JSON.parse(line);
      fixedMs = RealDate.parse(cmd.now);
      institutionTime.setClock(new Date(cmd.now));
      emailService.invalidateCache();
      let archive = null;
      switch (cmd.op) {
        case 'reminder.bookings':
          await reminder.tick();
          break;
        case 'reminder.ghost':
          await reminder.tickGhostCancel();
          break;
        case 'reminder.loans':
          await reminder.tickLoans();
          break;
        case 'reminder.waitlist':
          await reminder.tickWaitlist();
          break;
        case 'retention': {
          const dir = retention.AUDIT_ARCHIVE_DIR;
          const backupsDir = path.dirname(dir);
          const hadBackups = listDir(backupsDir) !== null;
          const before = new Set(listDir(dir) || []);
          await sequelize.models.RateLimitBucket.destroy({
            where: { resetAt: { [Op.lt]: new Date() } },
          });
          await retention.pruneAuditLog();
          await retention.pruneMailOutbox();
          const created = (listDir(dir) || []).filter((f) => !before.has(f));
          for (const f of created) {
            const full = path.join(dir, f);
            if (f.endsWith('.jsonl.gz')) {
              archive = archive || {};
              archive.lines = zlib.gunzipSync(fs.readFileSync(full)).toString('utf8');
            } else if (f.endsWith('.hmac')) {
              archive = archive || {};
              archive.sidecar = JSON.parse(fs.readFileSync(full, 'utf8'));
            }
            fs.rmSync(full);
          }
          if (!hadBackups) fs.rmSync(backupsDir, { recursive: true, force: true });
          else if (before.size === 0) fs.rmSync(dir, { recursive: true, force: true });
          break;
        }
        default:
          throw new Error(`comando sconosciuto: ${cmd.op}`);
      }
      while (pending.size > 0) await Promise.allSettled([...pending]);
      reply({ ok: true, archive, ...stats });
    } catch (err) {
      reply({ ok: false, error: String(err?.stack || err), ...stats });
    }
  }
  emailService.invalidateCache();
  await sequelize.close();
}

main().catch((err) => {
  reply({ ok: false, error: String(err?.stack || err), ...stats });
  process.exit(1);
});
