'use strict';

/**
 * Integration test backup + restore.
 *
 * Coperture:
 *   1. POST /api/admin/backups/now → crea archivio, contiene database + manifest
 *   2. GET /api/admin/backups → lista include il file appena creato
 *   3. GET /scheduler-status → struttura corretta
 *   4. POST /:filename/restore senza confirm → 400 CONFIRMATION_REQUIRED
 *   5. POST /:filename/restore con confirm → ok + pre-restore snapshot + manifest
 *   6. DELETE /:filename → rimuove dal disco
 *
 * Nota: usa SQLite in-memory; il backup `VACUUM INTO` su :memory: scrive
 * davvero un file. Il restore round-trip su SQLite in-memory non è
 * realistico (non c'è file da sostituire), quindi il test #5 verifica
 * solo che la pipeline non esploda — il manifest è valido e il pre-backup
 * viene creato.
 *
 * Test "fail-soft": se sul sistema non c'è `tar` o `pg_dump` mockiamo /
 * skippiamo il subset rilevante.
 */

const request = require('supertest');
const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');
const { buildApp } = require('../../app');
const { createAdmin } = require('../factories');

// BACKUP_DIR è già impostato in tests/setup.js (deve essere fissato PRIMA che
// scripts/backup.js sia importato, perché lo cattura come costante a load-time).
const TMP_BACKUP_DIR = process.env.BACKUP_DIR;

const app = buildApp({ serveFrontend: false });

function hasTar() {
  try {
    execSync('tar --version', { stdio: 'ignore' });
    return true;
  } catch {
    return false;
  }
}

const TAR_AVAILABLE = hasTar();

afterAll(() => {
  try {
    fs.rmSync(TMP_BACKUP_DIR, { recursive: true, force: true });
  } catch {
    /* noop */
  }
});

describe('Backup endpoints', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
    // Pulisci la dir tra un test e l'altro
    if (fs.existsSync(TMP_BACKUP_DIR)) {
      for (const f of fs.readdirSync(TMP_BACKUP_DIR)) {
        try {
          fs.unlinkSync(path.join(TMP_BACKUP_DIR, f));
        } catch {
          /* noop */
        }
      }
    }
  });

  it.skipIf(!TAR_AVAILABLE)('GET / restituisce lista backup + scheduler status', async () => {
    const { authHeader } = await createAdmin();
    const res = await request(app).get('/api/admin/backups').set('Authorization', authHeader);
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({ backups: expect.any(Array), backupDir: expect.any(String) });
    expect(res.body.scheduler).toMatchObject({
      enabled: expect.any(Boolean),
      scheduledHour: expect.any(Number),
      scheduledMinute: expect.any(Number),
      inProgress: false,
    });
  });

  it.skipIf(!TAR_AVAILABLE)('POST /now crea archivio e lo include nella lista', async () => {
    const { authHeader } = await createAdmin();
    const create = await request(app)
      .post('/api/admin/backups/now')
      .set('Authorization', authHeader);
    expect(create.status).toBe(201);
    expect(create.body.file).toMatch(/^backup-\d{4}-\d{2}-\d{2}-\d{4}\.tar\.gz$/);
    expect(create.body.sizeBytes).toBeGreaterThan(0);

    // File esiste su disco
    const fp = path.join(TMP_BACKUP_DIR, create.body.file);
    expect(fs.existsSync(fp)).toBe(true);

    // Lista lo include
    const list = await request(app).get('/api/admin/backups').set('Authorization', authHeader);
    expect(list.body.backups.some((b) => b.file === create.body.file)).toBe(true);
  });

  it.skipIf(!TAR_AVAILABLE)('POST /:filename/restore richiede confirm:RESTORE', async () => {
    const { authHeader } = await createAdmin();
    const create = await request(app)
      .post('/api/admin/backups/now')
      .set('Authorization', authHeader);
    const file = create.body.file;
    // Senza confirm
    const r1 = await request(app)
      .post(`/api/admin/backups/${file}/restore`)
      .set('Authorization', authHeader)
      .send({});
    expect(r1.status).toBe(400);
    expect(r1.body.code).toBe('CONFIRMATION_REQUIRED');
    // Con confirm errato
    const r2 = await request(app)
      .post(`/api/admin/backups/${file}/restore`)
      .set('Authorization', authHeader)
      .send({ confirm: 'maybe' });
    expect(r2.status).toBe(400);
  });

  it.skipIf(!TAR_AVAILABLE)('POST restore impedisce modifiche al database live', async () => {
    const { authHeader } = await createAdmin();
    const create = await request(app)
      .post('/api/admin/backups/now')
      .set('Authorization', authHeader);
    expect(create.status).toBe(201);
    const res = await request(app)
      .post(`/api/admin/backups/${create.body.file}/restore`)
      .set('Authorization', authHeader)
      .send({ confirm: 'RESTORE' });
    expect(res.status).toBe(409);
    expect(res.body.code).toBe('RESTORE_OFFLINE_REQUIRED');
  });

  it.skipIf(!TAR_AVAILABLE)('POST /:filename/restore 404 se file inesistente', async () => {
    const { authHeader } = await createAdmin();
    const fakeFile = 'backup-2099-12-31-2359.tar.gz';
    const res = await request(app)
      .post(`/api/admin/backups/${fakeFile}/restore`)
      .set('Authorization', authHeader)
      .send({ confirm: 'RESTORE' });
    expect(res.status).toBe(404);
  });

  it.skipIf(!TAR_AVAILABLE)('DELETE rimuove il file dal disco', async () => {
    const { authHeader } = await createAdmin();
    const create = await request(app)
      .post('/api/admin/backups/now')
      .set('Authorization', authHeader);
    const file = create.body.file;
    const fp = path.join(TMP_BACKUP_DIR, file);
    expect(fs.existsSync(fp)).toBe(true);
    const del = await request(app)
      .delete(`/api/admin/backups/${file}`)
      .set('Authorization', authHeader);
    expect(del.status).toBe(200);
    expect(fs.existsSync(fp)).toBe(false);
  });

  it('GET /scheduler-status risponde struttura attesa', async () => {
    const { authHeader } = await createAdmin();
    const res = await request(app)
      .get('/api/admin/backups/scheduler-status')
      .set('Authorization', authHeader);
    expect(res.status).toBe(200);
    expect(res.body).toMatchObject({
      enabled: expect.any(Boolean),
      scheduledHour: expect.any(Number),
      scheduledMinute: expect.any(Number),
      inProgress: false,
    });
  });

  it('POST /restart 503 se AUTO_RESTART_ENABLED non è true', async () => {
    const { authHeader } = await createAdmin();
    const prev = process.env.AUTO_RESTART_ENABLED;
    process.env.AUTO_RESTART_ENABLED = 'false';
    const res = await request(app)
      .post('/api/admin/backups/restart')
      .set('Authorization', authHeader);
    expect(res.status).toBe(503);
    expect(res.body.code).toBe('AUTO_RESTART_DISABLED');
    // Assegnare undefined a process.env produce la stringa "undefined".
    if (prev === undefined) delete process.env.AUTO_RESTART_ENABLED;
    else process.env.AUTO_RESTART_ENABLED = prev;
  });

  it('endpoint admin richiedono auth', async () => {
    const r1 = await request(app).get('/api/admin/backups');
    const r2 = await request(app).post('/api/admin/backups/now');
    const r3 = await request(app).post('/api/admin/backups/foo/restore');
    expect(r1.status).toBe(401);
    expect(r2.status).toBe(401);
    expect(r3.status).toBe(401);
  });

  describe('PUT /settings', () => {
    it('persiste la modifica e ricarica la cache (source=db)', async () => {
      const { authHeader } = await createAdmin();
      const res = await request(app)
        .put('/api/admin/backups/settings')
        .set('Authorization', authHeader)
        .send({
          autoEnabled: true,
          scheduledHour: 4,
          scheduledMinute: 15,
          keepDaily: 14,
          keepWeekly: 8,
          keepMonthly: 6,
          autoRestartEnabled: true,
        });
      expect(res.status).toBe(200);
      expect(res.body.scheduler.scheduledHour).toBe(4);
      expect(res.body.scheduler.scheduledMinute).toBe(15);
      expect(res.body.scheduler.config.keepDaily).toBe(14);
      expect(res.body.scheduler.config.autoRestartEnabled).toBe(true);
      expect(res.body.scheduler.config.source).toBe('db');
    });

    it('400 INVALID_FIELD se hour fuori range', async () => {
      const { authHeader } = await createAdmin();
      const res = await request(app)
        .put('/api/admin/backups/settings')
        .set('Authorization', authHeader)
        .send({ scheduledHour: 24 });
      expect(res.status).toBe(400);
      expect(res.body.code).toBe('INVALID_FIELD');
    });

    it('400 NO_UPDATES se body vuoto', async () => {
      const { authHeader } = await createAdmin();
      const res = await request(app)
        .put('/api/admin/backups/settings')
        .set('Authorization', authHeader)
        .send({});
      expect(res.status).toBe(400);
      expect(res.body.code).toBe('NO_UPDATES');
    });

    it('disabilitando autoEnabled, scheduler.enabled diventa false (timer fermato)', async () => {
      const { authHeader } = await createAdmin();
      const res = await request(app)
        .put('/api/admin/backups/settings')
        .set('Authorization', authHeader)
        .send({ autoEnabled: false });
      expect(res.status).toBe(200);
      expect(res.body.scheduler.enabled).toBe(false);
      expect(res.body.scheduler.nextRunAt).toBeNull();
    });

    it.skipIf(!TAR_AVAILABLE)(
      'POST /now ruota con le soglie salvate dall’admin, non con quelle env',
      async () => {
        const { authHeader } = await createAdmin();
        const old = [
          'backup-2025-01-06-0230.tar.gz',
          'backup-2025-02-10-0230.tar.gz',
          'backup-2025-03-17-0230.tar.gz',
        ];
        for (const f of old) fs.writeFileSync(path.join(TMP_BACKUP_DIR, f), 'vecchio');
        const put = await request(app)
          .put('/api/admin/backups/settings')
          .set('Authorization', authHeader)
          .send({ keepDaily: 1, keepWeekly: 1, keepMonthly: 1 });
        expect(put.status).toBe(200);
        const create = await request(app)
          .post('/api/admin/backups/now')
          .set('Authorization', authHeader);
        expect(create.status).toBe(201);
        expect(create.body.deleted.sort()).toEqual(old);
        expect(fs.readdirSync(TMP_BACKUP_DIR)).toEqual([create.body.file]);
      },
    );

    it('la prima PUT parte dalla configurazione env: salvare un campo non cambia gli altri', async () => {
      const { authHeader } = await createAdmin();
      const env = {
        BACKUP_AUTO_ENABLED: 'false',
        BACKUP_TICK_HOUR: '5',
        BACKUP_KEEP_DAILY: '7',
      };
      const prev = Object.fromEntries(Object.keys(env).map((k) => [k, process.env[k]]));
      Object.assign(process.env, env);
      try {
        const res = await request(app)
          .put('/api/admin/backups/settings')
          .set('Authorization', authHeader)
          .send({ keepWeekly: 3 });
        expect(res.status).toBe(200);
        const s = res.body.scheduler;
        expect(s.config.source).toBe('db');
        expect(s.autoEnabledEnv).toBe(false);
        expect(s.enabled).toBe(false);
        expect(s.scheduledHour).toBe(5);
        expect(s.config.keepDaily).toBe(7);
        expect(s.config.keepWeekly).toBe(3);
      } finally {
        for (const [k, v] of Object.entries(prev)) {
          if (v === undefined) delete process.env[k];
          else process.env[k] = v;
        }
      }
    });

    it('richiede admin (401 senza auth)', async () => {
      const res = await request(app).put('/api/admin/backups/settings').send({ scheduledHour: 5 });
      expect(res.status).toBe(401);
    });
  });

  describe('restore: rifiuto tarball malevoli', () => {
    if (!TAR_AVAILABLE) {
      it.skip('skipped: tar non disponibile', () => {});
      return;
    }
    const { performRestore } = require('../../services/backupRestore');
    const os = require('os');

    function makeMaliciousTarball({ withSymlink = false, withAbsolute = false } = {}) {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'cadenza-evil-'));
      // Manifest minimale + DB stub
      fs.writeFileSync(path.join(dir, 'manifest.json'), JSON.stringify({ dialect: 'sqlite' }));
      fs.writeFileSync(path.join(dir, 'conservatory.sqlite'), 'fake-db');
      if (withSymlink) {
        fs.symlinkSync('/etc/passwd', path.join(dir, 'evil-link'));
      }
      const tarPath = path.join(TMP_BACKUP_DIR, `backup-evil-${Date.now()}.tar.gz`);
      const args = withAbsolute
        ? ['-czPf', tarPath, '-C', dir, 'manifest.json', 'conservatory.sqlite']
        : ['-czf', tarPath, '-C', dir, '.'];
      execSync(`tar ${args.map((a) => `'${a}'`).join(' ')}`);
      // Cleanup: rimuovi il symlink dalla dir di staging (la presenza nel tar
      // basta) per evitare problemi di rmSync ricorsivo sul link
      if (withSymlink) {
        try {
          fs.unlinkSync(path.join(dir, 'evil-link'));
        } catch {
          /* noop */
        }
      }
      fs.rmSync(dir, { recursive: true, force: true });
      return tarPath;
    }

    it('rifiuta tarball con symlink', async () => {
      const tarPath = makeMaliciousTarball({ withSymlink: true });
      await expect(performRestore({ archivePath: tarPath })).rejects.toThrow(/symlink|hardlink/i);
      fs.rmSync(tarPath, { force: true });
    });
  });
});
