'use strict';

/**
 * Lato 1.x del confronto di internal/api/backupsapi: avvia l'app Express
 * della 1.x (backend/app.js) su PostgreSQL, sul database del test già
 * migrato e popolato dal Go, e accende lo scheduler dei backup come fa
 * server.js in produzione (senza il quale getStatus() direbbe enabled=false).
 * BACKUP_DIR, DB_* e PG_DUMP_PATH arrivano dall'ambiente: il backup «adesso»
 * esegue il vero pg_dump della 1.x.
 *
 * Uso: node server1x.js <cartella backend>   (PORT e DB_* nell'ambiente)
 */

const path = require('node:path');

const backend = path.resolve(process.argv[2]);

(async () => {
  process.chdir(backend);
  const sequelize = require(path.join(backend, 'config/database'));
  await sequelize.authenticate();
  const { buildApp } = require(path.join(backend, 'app'));
  const app = buildApp({ serveFrontend: false });
  await require(path.join(backend, 'services/backupScheduler')).start();
  const port = Number(process.env.PORT);
  app.listen(port, '127.0.0.1', () => {
    console.log(`@@PRONTO ${port}`);
  });
})().catch((err) => {
  console.error('server1x: avvio fallito', err);
  process.exit(1);
});
