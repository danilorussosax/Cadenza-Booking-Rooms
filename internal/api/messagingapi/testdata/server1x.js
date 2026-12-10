'use strict';

/**
 * Lato 1.x del confronto di internal/api/messagingapi: avvia l'app Express
 * della 1.x (backend/app.js) su PostgreSQL, sul database del test già
 * migrato e popolato dal Go (nessun sync, nessun seed, nessuno scheduler).
 *
 * - fetch è sostituito prima del caricamento dell'app: le chiamate a
 *   api.telegram.org e graph.facebook.com vanno al provider finto del test
 *   (CONFRONTO_PROVIDER), con l'intestazione X-Confronto: 1x che le separa da
 *   quelle della 2.0. signal-cli ha già l'indirizzo del provider finto nelle
 *   credenziali.
 * - GET /__confronto/idle risponde quando non ci sono più messaggi in
 *   elaborazione né chiamate ai provider in corso: il webhook della 1.x
 *   risponde 200 prima di elaborare il messaggio.
 *
 * Uso: node server1x.js <cartella backend>   (PORT e DB_* nell'ambiente)
 */

const path = require('node:path');

const backend = path.resolve(process.argv[2]);
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));
const provider = process.env.CONFRONTO_PROVIDER;

let pendingFetch = 0;
const realFetch = globalThis.fetch;
globalThis.fetch = (input, init = {}) => {
  let url = String(input);
  url = url.replace('https://api.telegram.org', `${provider}/tg`);
  url = url.replace('https://graph.facebook.com/v21.0', `${provider}/meta`);
  const headers = new Headers(init.headers || {});
  headers.set('X-Confronto', '1x');
  pendingFetch += 1;
  return realFetch(url, { ...init, headers }).finally(() => {
    pendingFetch -= 1;
  });
};

(async () => {
  process.chdir(backend);
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();

  // Messaggi in elaborazione: il contatore scende un po' dopo la fine di
  // handleIncoming, così l'invio della risposta (subito dopo nella rotta)
  // è già partito e conta in pendingFetch.
  const messaging = require(path.join(backend, 'services/messaging'));
  let pending = 0;
  const original = messaging.handleIncoming;
  messaging.handleIncoming = async (...args) => {
    pending += 1;
    try {
      return await original(...args);
    } finally {
      setTimeout(() => {
        pending -= 1;
      }, 30);
    }
  };

  const express = fromBackend('express');
  const { buildApp } = require(path.join(backend, 'app'));
  const outer = express();
  outer.get('/__confronto/idle', async (_req, res) => {
    const start = Date.now();
    while ((pending > 0 || pendingFetch > 0) && Date.now() - start < 20000) {
      await new Promise((r) => setTimeout(r, 10));
    }
    res.json({ pending, pendingFetch });
  });
  outer.use(buildApp({ serveFrontend: false }));
  const port = Number(process.env.PORT);
  outer.listen(port, '127.0.0.1', () => {
    console.log(`@@PRONTO ${port}`);
  });
})().catch((err) => {
  console.error('server1x: avvio fallito', err);
  process.exit(1);
});
