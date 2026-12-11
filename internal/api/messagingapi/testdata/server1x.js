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

  // Lavoro in corso dopo la risposta del webhook, contato senza attese a
  // tempo (sotto carico un margine fisso non basta):
  // - handleIncoming: il messaggio in elaborazione;
  // - adapter.send: la risposta, che la rotta chiama dopo handleIncoming
  //   (il contatore sale nella stessa catena di microtask in cui scende
  //   quello di handleIncoming, quindi l'attesa non vede mai zero in mezzo);
  // - AuditLog.appendChained: auditChatMessage è fire-and-forget, la riga
  //   di audit può arrivare dopo la risposta.
  const messaging = require(path.join(backend, 'services/messaging'));
  let pending = 0;
  const track = (fn) =>
    async function tracked(...args) {
      pending += 1;
      try {
        return await fn.apply(this, args);
      } finally {
        pending -= 1;
      }
    };
  messaging.handleIncoming = track(messaging.handleIncoming);
  const originalGetAdapter = messaging.getAdapter;
  const wrapped = new Map();
  messaging.getAdapter = (channel) => {
    const adapter = originalGetAdapter(channel);
    if (!adapter || typeof adapter.send !== 'function') return adapter;
    if (!wrapped.has(adapter)) wrapped.set(adapter, { ...adapter, send: track(adapter.send) });
    return wrapped.get(adapter);
  };
  const { AuditLog } = require(path.join(backend, 'models'));
  // Le righe "in" e "out" di un messaggio sono due auditChatMessage
  // fire-and-forget, ognuna nella sua transazione: sotto carico la risposta
  // può prendere il lock della catena prima del messaggio che l'ha causata e
  // l'ordine delle righe cambia a caso. Le scritture fuori transazione si
  // accodano nell'ordine di chiamata (quello del codice della 1.x); quelle
  // dentro una transazione passano subito (accodarle rischierebbe lo stallo
  // con il lock già preso).
  const appendChained = AuditLog.appendChained;
  let queue = Promise.resolve();
  AuditLog.appendChained = track(function ordered(entry, options = {}) {
    if (options.transaction) return appendChained.call(this, entry, options);
    const p = queue.then(() => appendChained.call(AuditLog, entry, options));
    queue = p.catch(() => {});
    return p;
  });
  // Promozione della lista d'attesa dopo un annullo dal bot: lanciata in
  // afterCommit senza attesa (models/index.js), letta dall'export.
  const waitlist = require(path.join(backend, 'services/waitlistService'));
  waitlist.notifyNextOnSlot = track(waitlist.notifyNextOnSlot);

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
