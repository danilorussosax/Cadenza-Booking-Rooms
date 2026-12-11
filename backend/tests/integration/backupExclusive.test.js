'use strict';

/**
 * Backup esclusivi e scritti in modo atomico:
 *  - un solo backup alla volta (POST /now contro scheduler/altro backup → 409);
 *  - due backup nello stesso minuto non si sovrascrivono (suffisso -2);
 *  - un tar che fallisce a metà non lascia un archivio troncato con nome valido.
 */

const request = require('supertest');
const fs = require('fs');
const os = require('os');
const path = require('path');
const { buildApp } = require('../../app');
const { createAdmin } = require('../factories');
const { performBackup, listBackups, FILENAME_REGEX } = require('../../scripts/backup');

const app = buildApp({ serveFrontend: false });
const BACKUP_DIR = process.env.BACKUP_DIR;

function clearBackupDir() {
  if (!fs.existsSync(BACKUP_DIR)) return;
  for (const f of fs.readdirSync(BACKUP_DIR)) fs.rmSync(path.join(BACKUP_DIR, f), { force: true });
}

beforeEach(async () => {
  await globalThis.resetDatabase();
  clearBackupDir();
});

afterEach(() => {
  vi.useRealTimers();
  clearBackupDir();
});

describe('backup esclusivo e atomico', () => {
  it('due backup contemporanei: uno solo parte, l’altro è rifiutato', async () => {
    const results = await Promise.allSettled([
      performBackup({ skipRotation: true }),
      performBackup({ skipRotation: true }),
    ]);
    const ok = results.filter((r) => r.status === 'fulfilled');
    const busy = results.filter((r) => r.status === 'rejected');
    expect(ok).toHaveLength(1);
    expect(busy).toHaveLength(1);
    expect(busy[0].reason.code).toBe('BACKUP_IN_PROGRESS');
  });

  it('POST /now durante un altro backup risponde 409 BACKUP_IN_PROGRESS', async () => {
    const { authHeader } = await createAdmin();
    const running = performBackup({ skipRotation: true });
    const res = await request(app).post('/api/admin/backups/now').set('Authorization', authHeader);
    await running;
    expect(res.status).toBe(409);
    expect(res.body.code).toBe('BACKUP_IN_PROGRESS');
  });

  it('due backup nello stesso minuto producono due archivi distinti', async () => {
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-03-10T10:15:05Z'));
    const first = await performBackup({ skipRotation: true });
    const second = await performBackup({ skipRotation: true });
    expect(first.file).toBe('backup-2026-03-10-1115.tar.gz');
    expect(second.file).toBe('backup-2026-03-10-1115-2.tar.gz');
    expect(FILENAME_REGEX.test(second.file)).toBe(true);
    expect(fs.existsSync(first.path) && fs.existsSync(second.path)).toBe(true);
    // il più recente è il primo della lista (lo usano verifica e pannello ops)
    expect(listBackups().map((b) => b.file)).toEqual([second.file, first.file]);
  });

  it('un tar interrotto non lascia un archivio con nome valido né file parziali', async () => {
    // tar finto: scrive qualche byte nel file di destinazione e fallisce.
    const binDir = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-faketar-'));
    fs.writeFileSync(
      path.join(binDir, 'tar'),
      '#!/bin/sh\nwhile [ "$#" -gt 0 ]; do\n  if [ "$1" = "-czf" ]; then printf partial > "$2"; fi\n  shift\ndone\nexit 1\n',
      { mode: 0o755 },
    );
    const originalPath = process.env.PATH;
    process.env.PATH = `${binDir}${path.delimiter}${originalPath}`;
    try {
      await expect(performBackup({ skipRotation: true })).rejects.toThrow(/tar/);
    } finally {
      process.env.PATH = originalPath;
      fs.rmSync(binDir, { recursive: true, force: true });
    }
    expect(listBackups()).toEqual([]);
    expect(fs.readdirSync(BACKUP_DIR)).toEqual([]);
  });
});
