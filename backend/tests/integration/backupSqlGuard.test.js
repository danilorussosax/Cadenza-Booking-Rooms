'use strict';

/**
 * Un archivio con meta-comandi psql nel database.sql viene rifiutato
 * all'upload (400 BACKUP_UNSAFE_SQL, nulla entra in BACKUP_DIR) e dal
 * ripristino già nella verifica (dry-run), prima di arrivare a psql.
 * Il ripristino reale su PostgreSQL è in restoreSqlGuard.postgres.test.js.
 */

const request = require('supertest');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { execFileSync } = require('child_process');
const { buildApp } = require('../../app');
const { createAdmin } = require('../factories');
const { performRestore } = require('../../services/backupRestore');

const app = buildApp({ serveFrontend: false });
const BACKUP_DIR = process.env.BACKUP_DIR;

const EVIL_SQL = [
  "SET client_encoding = 'UTF8';",
  'CREATE TABLE public.t (a text);',
  'SELECT 1 \\! true',
  ';',
  '',
].join('\n');

let temp;

function makeArchive(files) {
  const dir = fs.mkdtempSync(path.join(temp, 'src-'));
  for (const [name, body] of Object.entries(files)) fs.writeFileSync(path.join(dir, name), body);
  const archivePath = path.join(temp, `a-${Date.now()}-${Math.random()}.tar.gz`);
  execFileSync('tar', ['-czf', archivePath, '-C', dir, '.']);
  return archivePath;
}

beforeEach(async () => {
  await globalThis.resetDatabase();
  temp = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-sqlguard-int-'));
});

afterEach(() => {
  fs.rmSync(temp, { recursive: true, force: true });
});

describe('backup: dump con meta-comandi psql', () => {
  it('upload: 400 BACKUP_UNSAFE_SQL e il file non entra nella cartella dei backup', async () => {
    const { authHeader } = await createAdmin();
    const archive = makeArchive({
      'manifest.json': JSON.stringify({ dialect: 'postgres' }),
      'database.sql': EVIL_SQL,
    });
    const name = 'backup-2001-01-01-0101.tar.gz';
    const res = await request(app)
      .post('/api/admin/backups/upload')
      .set('Authorization', authHeader)
      .attach('file', archive, name);
    expect(res.status).toBe(400);
    expect(res.body.code).toBe('BACKUP_UNSAFE_SQL');
    expect(fs.existsSync(path.join(BACKUP_DIR, name))).toBe(false);
  });

  it('upload: un archivio illeggibile è rifiutato con BACKUP_INVALID_ARCHIVE', async () => {
    const { authHeader } = await createAdmin();
    const junk = path.join(temp, 'junk.tar.gz');
    fs.writeFileSync(junk, 'non è un tar.gz');
    const name = 'backup-2001-01-01-0102.tar.gz';
    const res = await request(app)
      .post('/api/admin/backups/upload')
      .set('Authorization', authHeader)
      .attach('file', junk, name);
    expect(res.status).toBe(400);
    expect(res.body.code).toBe('BACKUP_INVALID_ARCHIVE');
    expect(fs.existsSync(path.join(BACKUP_DIR, name))).toBe(false);
  });

  it('upload: un backup creato da Cadenza resta accettato', async () => {
    const { authHeader } = await createAdmin();
    const created = await request(app)
      .post('/api/admin/backups/now')
      .set('Authorization', authHeader);
    expect(created.status).toBe(201);
    const copy = path.join(temp, 'copy.tar.gz');
    fs.copyFileSync(created.body.path, copy);
    const name = 'backup-2001-01-01-0103.tar.gz';
    const res = await request(app)
      .post('/api/admin/backups/upload')
      .set('Authorization', authHeader)
      .attach('file', copy, name);
    expect(res.status).toBe(201);
    expect(fs.existsSync(path.join(BACKUP_DIR, name))).toBe(true);
    fs.rmSync(path.join(BACKUP_DIR, name), { force: true });
    fs.rmSync(created.body.path, { force: true });
  });

  it('ripristino: la verifica (dry-run) rifiuta il dump prima di psql', async () => {
    const archivePath = makeArchive({
      'manifest.json': JSON.stringify({ dialect: 'postgres' }),
      'database.sql': EVIL_SQL,
    });
    await expect(performRestore({ archivePath, dryRun: true })).rejects.toMatchObject({
      code: 'BACKUP_UNSAFE_SQL',
    });
  });
});
