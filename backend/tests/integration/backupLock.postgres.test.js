'use strict';

/**
 * Su PostgreSQL il backup prende un advisory lock: mentre un'altra istanza
 * (altra connessione) sta facendo un backup, il nuovo è rifiutato con
 * BACKUP_IN_PROGRESS invece di partire in parallelo.
 */

const fs = require('fs');
const { sequelize } = require('../../models');
const { performBackup } = require('../../scripts/backup');

const isPostgres = sequelize.getDialect() === 'postgres';

describe.skipIf(!isPostgres)('backup PostgreSQL: advisory lock', () => {
  it('con il lock del backup tenuto da un’altra connessione il backup è rifiutato', async () => {
    const before = fs.existsSync(process.env.BACKUP_DIR)
      ? fs.readdirSync(process.env.BACKUP_DIR)
      : [];
    const t = await sequelize.transaction();
    try {
      // Stessa chiave del backup (0x4341, 0x424b): simula un'altra istanza.
      await sequelize.query('SELECT pg_advisory_xact_lock(17217, 16971)', { transaction: t });
      await expect(performBackup({ skipRotation: true })).rejects.toMatchObject({
        code: 'BACKUP_IN_PROGRESS',
      });
    } finally {
      await t.rollback();
    }
    expect(fs.readdirSync(process.env.BACKUP_DIR)).toEqual(before);
  });
});
