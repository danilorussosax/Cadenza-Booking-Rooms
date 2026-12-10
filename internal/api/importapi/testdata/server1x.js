'use strict';

/**
 * Lato 1.x del confronto di internal/api/importapi (TestIntegrazioneConfronto1xImport):
 * avvia l'app Express della 1.x (backend/app.js) su PostgreSQL, sul database
 * del test già migrato e popolato dal Go (DB_DIALECT=postgres, nessun sync,
 * nessun seed), così le scritture della 1.x si possono confrontare riga per
 * riga con quelle del Go. Nessuno scheduler e nessun invio SMTP.
 *
 * Uso: node server1x.js <cartella backend>   (PORT, DB_* ed EXCEL_EXPORT_* nell'ambiente)
 */

const path = require('node:path');

const backend = path.resolve(
  process.argv[2] || path.join(__dirname, '..', '..', '..', '..', 'backend'),
);
const fromBackend = (m) => require(require.resolve(m, { paths: [backend] }));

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
  app.listen(port, '127.0.0.1', () => {
    console.log(`@@PRONTO ${port}`);
  });
})().catch((err) => {
  console.error('server1x: avvio fallito', err);
  process.exit(1);
});
