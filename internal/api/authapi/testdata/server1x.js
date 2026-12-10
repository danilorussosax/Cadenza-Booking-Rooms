'use strict';

/**
 * Lato 1.x del confronto di internal/api/authapi
 * (TestIntegrazioneConfronto1xAuthFlussi): avvia l'app Express della 1.x
 * (backend/app.js) su PostgreSQL, sul database del test già migrato e
 * popolato dal Go (DB_DIALECT=postgres, nessun sync, nessun seed).
 *
 * Per rendere confrontabili le risposte con quelle del Go, il processo ha:
 *   - un orologio spostabile: Date e Date.now valgono l'ora vera più uno
 *     scostamento (jsonwebtoken, dayjs e Sequelize lo vedono tutti);
 *   - codici e byte casuali in coda: crypto.randomInt (codici 2FA) e
 *     crypto.randomBytes (token di reset, iCal, codici di recupero)
 *     restituiscono i valori messi in coda, se la lunghezza combacia;
 *   - POST /__confronto { offsetMs, codes, bytes } per impostarli (le code
 *     sono sostituite).
 *
 * nodemailer è sostituito prima del caricamento dell'app: nessuna connessione
 * SMTP è possibile (le mail di sicurezza finiscono in mail_outbox).
 *
 * Uso: node server1x.js <cartella backend>   (PORT e DB_* nell'ambiente)
 */

const path = require('node:path');
const http = require('node:http');
const crypto = require('node:crypto');

const backend = path.resolve(
  process.argv[2] || path.join(__dirname, '..', '..', '..', '..', 'backend'),
);
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));

// --- orologio -----------------------------------------------------------------
const RealDate = Date;
let offset = 0;
class FakeDate extends RealDate {
  constructor(...args) {
    if (args.length === 0) super(RealDate.now() + offset);
    else super(...args);
  }
  static now() {
    return RealDate.now() + offset;
  }
}
global.Date = FakeDate;

// --- casualità in coda ----------------------------------------------------------
const codes = [];
const bytes = [];
const realRandomInt = crypto.randomInt;
const realRandomBytes = crypto.randomBytes;
crypto.randomInt = (...args) => {
  if (codes.length && typeof args[args.length - 1] !== 'function') return Number(codes.shift());
  return realRandomInt(...args);
};
crypto.randomBytes = (n, cb) => {
  if (!cb && bytes.length && bytes[0].length / 2 === n) return Buffer.from(bytes.shift(), 'hex');
  return realRandomBytes(n, cb);
};

const nodemailer = fromBackend('nodemailer');
nodemailer.createTransport = () => ({
  sendMail: async () => {
    throw new Error('server1x: invio SMTP vietato');
  },
  close() {},
});

(async () => {
  process.chdir(backend);
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  const { buildApp } = require(path.join(backend, 'app'));
  const app = buildApp({ serveFrontend: false });
  const port = Number(process.env.PORT);
  http
    .createServer((req, res) => {
      if (req.method === 'POST' && req.url === '/__confronto') {
        let data = '';
        req.on('data', (c) => (data += c));
        req.on('end', () => {
          const cmd = JSON.parse(data || '{}');
          if (typeof cmd.offsetMs === 'number') offset = cmd.offsetMs;
          // Le code sono sostituite, non accodate: un caso non eredita i
          // valori non consumati dal precedente.
          codes.splice(0, codes.length, ...(cmd.codes || []));
          bytes.splice(0, bytes.length, ...(cmd.bytes || []));
          res.end('ok');
        });
        return;
      }
      app(req, res);
    })
    .listen(port, '127.0.0.1', () => console.log(`@@PRONTO ${port}`));
})().catch((err) => {
  console.error('server1x: avvio fallito', err);
  process.exit(1);
});
