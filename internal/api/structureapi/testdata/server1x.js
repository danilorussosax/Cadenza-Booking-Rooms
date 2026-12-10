'use strict';

// Lato 1.x del confronto delle scritture (TestIntegrazioneConfronto1xScritture):
// avvia l'app Express vera della 1.x sul database tenant PostgreSQL creato dal
// test Go, senza sync né seed (i dati li carica il test, uguali per le due
// versioni) e con la cartella dei caricamenti indicata.
//
//   node server1x.js <radice del repo>
//
// L'ambiente (PORT, UPLOADS_DIR, DB_DIALECT=postgres, DB_HOST, DB_PORT,
// DB_NAME, DB_USER, DB_PASSWORD, JWT_SECRET, NODE_ENV=test, …) lo imposta il
// test. Nessuno scheduler: solo l'app HTTP.

const path = require('path');

const root = process.argv[2];
const backend = path.join(root, 'backend');
process.chdir(backend);

// storage.js punta a backend/uploads: si dirotta sulla cartella del test
// prima di caricare le rotte (multer legge uploadsDir() al require).
const storage = require(path.join(backend, 'services', 'storage'));
Object.assign(storage, storage.createStorage(process.env.UPLOADS_DIR));

const { buildApp } = require(path.join(backend, 'app'));

const app = buildApp({ serveFrontend: false });
app.listen(Number(process.env.PORT), '127.0.0.1', () => {
  // eslint-disable-next-line no-console
  console.log(`[confronto1x] 1.x in ascolto su :${process.env.PORT}`);
});
