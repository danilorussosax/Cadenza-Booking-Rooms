'use strict';

/**
 * Lato 1.x del confronto di internal/outbox (TestIntegrazioneConfronto1xWorker):
 * carica services/mailOutboxScheduler.js della 1.x su PostgreSQL (il database
 * del test) e, per ogni comando letto da stdin (una riga JSON), esegue un tick
 * del worker 1.x, come farebbe il job ogni 15 secondi:
 *
 *   {"op":"tick","delayMs":N}  → mailOutboxScheduler.tick()
 *
 * nodemailer è sostituito prima del caricamento di emailService: nessuna
 * connessione SMTP è possibile. Il finto trasporto decide l'esito dal
 * destinatario, come fakeSender del test Go (helpers_test.go):
 *   temp…    → 451 (temporaneo)        hard…  → 550 (hard bounce)
 *   ambiguo… → 554 (ambiguo, ritenta)  nocode… → errore senza codice
 *   lungo…   → messaggio di 1500 caratteri; altrimenti invio riuscito.
 * Ogni risposta è una riga "@@CONFRONTO {json}" su stdout con gli invii
 * tentati dal comando precedente (il resto dell'output è ignorato).
 */

const path = require('node:path');
const readline = require('node:readline');

const backend = path.resolve(process.argv[2] || path.join(__dirname, '..', '..', '..', 'backend'));
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));

let sends = [];
let delayMs = 0;

function smtpError(code, message) {
  const err = new Error(message);
  err.responseCode = code;
  err.response = message;
  return err;
}

const nodemailer = fromBackend('nodemailer');
nodemailer.createTransport = () => ({
  async verify() {
    return true;
  },
  async sendMail(opts) {
    sends.push({
      from: opts.from || '',
      to: opts.to || '',
      replyTo: opts.replyTo || '',
      subject: opts.subject || '',
      html: opts.html || '',
    });
    if (delayMs > 0) await new Promise((r) => setTimeout(r, delayMs));
    const to = String(opts.to);
    if (to.startsWith('temp')) throw smtpError(451, '451 4.3.0 Errore temporaneo del server');
    if (to.startsWith('hard')) throw smtpError(550, '550 5.1.1 Utente sconosciuto');
    if (to.startsWith('ambiguo')) throw smtpError(554, '554 5.0.0 Transazione fallita');
    if (to.startsWith('nocode')) throw new Error('Connection timeout');
    if (to.startsWith('lungo')) throw new Error('é'.repeat(1500));
    return { messageId: 'finto' };
  },
  close() {},
});

const reply = (obj) => process.stdout.write(`@@CONFRONTO ${JSON.stringify(obj)}\n`);

async function main() {
  const emailService = require(path.join(backend, 'services/emailService'));
  const scheduler = require(path.join(backend, 'services/mailOutboxScheduler'));
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  reply({ ready: true });

  const rl = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
  for await (const line of rl) {
    if (!line.trim()) continue;
    try {
      const cmd = JSON.parse(line);
      if (cmd.op !== 'tick') throw new Error(`comando sconosciuto: ${cmd.op}`);
      delayMs = cmd.delayMs || 0;
      emailService.invalidateCache();
      await scheduler.tick();
      const st = scheduler.getStatus();
      reply({ ok: !st.lastError, error: st.lastError || '', sends });
    } catch (err) {
      reply({ ok: false, error: String(err?.stack || err), sends });
    }
    sends = [];
  }
  emailService.invalidateCache();
  await sequelize.close();
}

main().catch((err) => {
  reply({ ok: false, error: String(err?.stack || err) });
  process.exit(1);
});
