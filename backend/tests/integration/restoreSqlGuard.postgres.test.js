'use strict';

/**
 * Ripristino PostgreSQL: un database.sql con meta-comandi psql non arriva a
 * psql (nessun comando eseguito sull'host, nessuna modifica al DB), mentre un
 * dump vero di pg_dump (con \restrict, COPY e dati con barre e tabulazioni)
 * si ripristina come prima.
 */

const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const { sequelize } = require('../../models');
const { performRestore } = require('../../services/backupRestore');
const { resolvePgDump } = require('../../lib/pgBin');

const isPostgres = sequelize.getDialect() === 'postgres';

async function serverMajor() {
  const [rows] = await sequelize.query("SELECT current_setting('server_version_num')::int AS v");
  return Math.floor(rows[0].v / 10000);
}

/**
 * pg_dump della stessa versione principale del server: un pg_dump più
 * recente scrive parametri (es. transaction_timeout, dalla 17) che un server
 * più vecchio rifiuta al ripristino. Come in produzione, dove client e server
 * coincidono.
 */
function pgDumpForServer(major) {
  const resolved = resolvePgDump();
  const out = execFileSync(resolved, ['--version']).toString();
  const m = /(\d+)(?:\.\d+)?/.exec(out);
  if (m && Number(m[1]) === major) return resolved;
  for (const candidate of [
    `/usr/lib/postgresql/${major}/bin/pg_dump`,
    `/Library/PostgreSQL/${major}/bin/pg_dump`,
    `/opt/homebrew/opt/postgresql@${major}/bin/pg_dump`,
  ]) {
    if (fs.existsSync(candidate)) return candidate;
  }
  return resolved;
}

function makeArchive(dir, sql) {
  const src = fs.mkdtempSync(path.join(dir, 'src-'));
  fs.writeFileSync(path.join(src, 'manifest.json'), JSON.stringify({ dialect: 'postgres' }));
  fs.writeFileSync(path.join(src, 'database.sql'), sql);
  const archivePath = path.join(dir, `backup-${Date.now()}.tar.gz`);
  execFileSync('tar', ['-czf', archivePath, '-C', src, 'manifest.json', 'database.sql']);
  return archivePath;
}

describe.skipIf(!isPostgres)('restore PostgreSQL: controllo del dump', () => {
  let temp;
  beforeEach(() => {
    temp = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-pgsqlguard-'));
  });
  afterEach(async () => {
    await sequelize.query('DROP TABLE IF EXISTS sqlguard_probe, sqlguard_roundtrip');
    fs.rmSync(temp, { recursive: true, force: true });
  });

  it.each([
    ['a inizio riga', (m) => `\\! touch '${m}'\n`],
    ['a metà riga', (m) => `SELECT 1 \\! touch '${m}'\n;\n`],
  ])('un meta-comando %s non viene eseguito', async (_name, inject) => {
    const marker = path.join(temp, 'eseguito');
    const sql = `CREATE TABLE sqlguard_probe (id integer);\n${inject(marker)}`;
    const archivePath = makeArchive(temp, sql);
    await expect(performRestore({ archivePath, offline: true })).rejects.toMatchObject({
      code: 'BACKUP_UNSAFE_SQL',
    });
    expect(fs.existsSync(marker)).toBe(false);
    const [rows] = await sequelize.query("SELECT to_regclass('public.sqlguard_probe') AS t");
    expect(rows[0].t).toBeNull();
  });

  it('un dump di pg_dump si ripristina', async () => {
    await sequelize.query(
      "CREATE TABLE sqlguard_roundtrip (id integer PRIMARY KEY, note text DEFAULT 'x'::text)",
    );
    await sequelize.query(
      "INSERT INTO sqlguard_roundtrip VALUES (1, E'barra \\\\! id\\ttab'), (2, NULL), (3, '\\.')",
    );
    const cfg = sequelize.config;
    const sqlPath = path.join(temp, 'dump.sql');
    execFileSync(
      pgDumpForServer(await serverMajor()),
      [
        '-h',
        cfg.host,
        '-p',
        String(cfg.port),
        '-U',
        cfg.username,
        '-d',
        cfg.database,
        '-t',
        'sqlguard_roundtrip',
        '--no-owner',
        '--no-acl',
        '--clean',
        '--if-exists',
        '-f',
        sqlPath,
      ],
      { env: { ...process.env, PGPASSWORD: cfg.password || '' } },
    );
    const archivePath = makeArchive(temp, fs.readFileSync(sqlPath));
    await sequelize.query('DELETE FROM sqlguard_roundtrip');
    const result = await performRestore({ archivePath, offline: true });
    expect(result.restored.db).toBe(true);
    const [rows] = await sequelize.query('SELECT id, note FROM sqlguard_roundtrip ORDER BY id');
    expect(rows).toEqual([
      { id: 1, note: 'barra \\! id\ttab' },
      { id: 2, note: null },
      { id: 3, note: '\\.' },
    ]);
  });
});
