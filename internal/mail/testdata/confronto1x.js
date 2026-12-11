'use strict';

/**
 * Lato 1.x del confronto di internal/mail (TestIntegrazioneConfronto1x…):
 * carica services/emailService.js della 1.x su PostgreSQL (DB_DIALECT=postgres,
 * il database del test) e, per ogni comando letto da stdin (una riga JSON),
 * fa scrivere alla 1.x le righe di mail_outbox come in produzione:
 *
 *   {"op":"booking","id":N,"kind":"confirmation","now":"ISO"}
 *     → loadFull(id) + sendBookingEmail({ user, booking, kind })
 *       (come approve/cancel di services/bookingLifecycle.js);
 *   {"op":"reminder","id":N,"now":"ISO"}
 *     → la prenotazione con utente intero + sendBookingEmail kind 'reminder'
 *       (come tick() di services/reminderScheduler.js);
 *   {"op":"admins","id":N,"now":"ISO"}
 *     → loadFull(id) + notifyAdminsOfPendingBooking(full)
 *       (come book/bookSeries/move).
 *
 * Nessun server, nessuno scheduler. nodemailer è sostituito prima del
 * caricamento di emailService: nessuna connessione SMTP è possibile; il numero
 * di tentativi di invio (sendMail) è riportato in ogni risposta e il test Go
 * verifica che sia 0. Le risposte sono righe "@@CONFRONTO {json}" su stdout
 * (il resto dell'output, ad esempio i log, è ignorato).
 */

const path = require('node:path');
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

async function main() {
  const institutionTime = require(path.join(backend, 'lib/institutionTime'));
  const emailService = require(path.join(backend, 'services/emailService'));
  const { loadFull } = require(path.join(backend, 'services/bookingLifecycle'));
  const { notifyAdminsOfPendingBooking } = require(path.join(backend, 'services/bookingPolicy'));
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  reply({ ready: true });

  const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of rl) {
    if (!line.trim()) continue;
    try {
      const cmd = JSON.parse(line);
      institutionTime.setClock(new Date(cmd.now));
      emailService.invalidateCache(); // mail_settings cambia fra un caso e l'altro
      const full = await loadFull(cmd.id);
      if (cmd.op === 'booking') {
        if (full)
          await emailService.sendBookingEmail({ user: full.user, booking: full, kind: cmd.kind });
      } else if (cmd.op === 'reminder') {
        // Come tick() di services/reminderScheduler.js per una prenotazione:
        // utente intero (con matricola) e aula con edificio; chi non ha
        // utente o ha spento email o promemoria non riceve nulla.
        const { Booking, User, Room, Building } = require(path.join(backend, 'models'));
        const bk = await Booking.findByPk(cmd.id, {
          include: [
            { model: User, as: 'user' },
            { model: Room, as: 'room', include: [{ model: Building, as: 'building' }] },
          ],
        });
        if (
          bk &&
          bk.user &&
          bk.user.emailNotifications !== false &&
          bk.user.notifyOnReminder !== false
        ) {
          await emailService.sendBookingEmail({ user: bk.user, booking: bk, kind: 'reminder' });
        }
      } else if (cmd.op === 'admins') {
        if (full) await notifyAdminsOfPendingBooking(full);
      } else {
        throw new Error(`comando sconosciuto: ${cmd.op}`);
      }
      reply({ ok: true, ...stats });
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
