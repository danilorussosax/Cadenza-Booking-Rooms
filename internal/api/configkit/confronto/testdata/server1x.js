'use strict';

/**
 * Lato 1.x dei confronti di internal/api/{rulesapi,quotasapi,mailadminapi,
 * typesapi}: avvia l'app Express della 1.x (backend/app.js) su PostgreSQL,
 * sul database del test già migrato e popolato dal Go (nessun sync, nessun
 * seed, nessuno scheduler).
 *
 * nodemailer è sostituito prima del caricamento dell'app da un finto SMTP
 * con lo stesso comportamento del FakeSender Go (confronto.go):
 *   - verify() riesce solo con l'host CONFRONTO_OK_HOST, altrimenti
 *     "getaddrinfo ENOTFOUND <host>";
 *   - sendMail() registra il messaggio in CONFRONTO_MAIL_LOG (una riga JSON
 *     per mail) e fallisce con un errore di autenticazione se il
 *     destinatario contiene CONFRONTO_REJECT.
 *
 * Uso: node server1x.js <cartella backend>   (PORT e DB_* nell'ambiente)
 */

const fs = require('node:fs');
const path = require('node:path');

const backend = path.resolve(process.argv[2]);
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));

const okHost = process.env.CONFRONTO_OK_HOST;
const reject = process.env.CONFRONTO_REJECT;
const mailLog = process.env.CONFRONTO_MAIL_LOG;

const nodemailer = fromBackend('nodemailer');
nodemailer.createTransport = (opts) => ({
  verify: async () => {
    if (opts.host === okHost) return true;
    throw new Error(`getaddrinfo ENOTFOUND ${opts.host}`);
  },
  sendMail: async (msg) => {
    fs.appendFileSync(
      mailLog,
      JSON.stringify({
        host: opts.host,
        port: opts.port,
        secure: !!opts.secure,
        user: opts.auth?.user ?? '',
        pass: opts.auth?.pass ?? '',
        from: msg.from ?? '',
        to: String(msg.to),
        replyTo: msg.replyTo ?? '',
        subject: msg.subject ?? '',
        html: msg.html ?? '',
      }) + '\n',
    );
    if (String(msg.to).includes(reject)) {
      throw new Error('Invalid login: 535 Authentication failed');
    }
    return { messageId: 'confronto' };
  },
  close() {},
});

(async () => {
  process.chdir(backend);
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  // GET /__confronto/idle risponde quando il lavoro fire-and-forget della
  // 1.x (audit, lista d'attesa) è finito: il test lo chiama dopo ogni
  // richiesta, prima di leggere il database (vedi idle1x.js).
  const idle = require('./idle1x')(backend);
  const express = fromBackend('express');
  const { buildApp } = require(path.join(backend, 'app'));
  const app = express();
  app.get('/__confronto/idle', idle);
  app.use(buildApp({ serveFrontend: false }));
  const port = Number(process.env.PORT);
  app.listen(port, '127.0.0.1', () => {
    console.log(`@@PRONTO ${port}`);
  });
})().catch((err) => {
  console.error('server1x: avvio fallito', err);
  process.exit(1);
});
