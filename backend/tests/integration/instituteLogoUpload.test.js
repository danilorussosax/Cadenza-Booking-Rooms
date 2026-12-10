'use strict';

/**
 * Regressione sul logo dell'istituto:
 *  - istituto inesistente: 404 senza lasciare il file su disco;
 *  - formato non ammesso o file troppo grande: 400 invece di 500.
 */
const fs = require('fs');
const request = require('supertest');
const { buildApp } = require('../../app');
const storage = require('../../services/storage');
const { createAdmin, createInstitute } = require('../factories');

const app = buildApp({ serveFrontend: false });
const PNG = Buffer.from(
  '89504e470d0a1a0a0000000d4948445200000001000000010806000000' +
    '1f15c4890000000d4944415478da63f8ffff3f0005fe02fea7d6a4ac0000000049454e44ae426082',
  'hex',
);
const logoFiles = () =>
  fs.readdirSync(storage.uploadsDir()).filter((f) => f.startsWith('institute-'));

describe('logo dell’istituto', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('istituto inesistente: 404 e nessun file scritto', async () => {
    const { authHeader } = await createAdmin();
    const before = logoFiles().length;
    const r = await request(app)
      .post('/api/structure/institutes/999999/logo')
      .set('Authorization', authHeader)
      .attach('file', PNG, { filename: 'logo.png', contentType: 'image/png' });
    expect(r.status).toBe(404);
    expect(logoFiles().length).toBe(before);
  });

  it('formato non ammesso: 400', async () => {
    const { authHeader } = await createAdmin();
    const inst = await createInstitute();
    const r = await request(app)
      .post(`/api/structure/institutes/${inst.id}/logo`)
      .set('Authorization', authHeader)
      .attach('file', Buffer.from('ciao'), { filename: 'logo.txt', contentType: 'text/plain' });
    expect(r.status).toBe(400);
  });

  it('file oltre 2 MB: 400', async () => {
    const { authHeader } = await createAdmin();
    const inst = await createInstitute();
    const r = await request(app)
      .post(`/api/structure/institutes/${inst.id}/logo`)
      .set('Authorization', authHeader)
      .attach('file', Buffer.alloc(2 * 1024 * 1024 + 10), {
        filename: 'big.png',
        contentType: 'image/png',
      });
    expect(r.status).toBe(400);
  });

  it('caricamento valido: 200 e logoUrl salvato', async () => {
    const { authHeader } = await createAdmin();
    const inst = await createInstitute();
    const r = await request(app)
      .post(`/api/structure/institutes/${inst.id}/logo`)
      .set('Authorization', authHeader)
      .attach('file', PNG, { filename: 'logo.png', contentType: 'image/png' });
    expect(r.status).toBe(200);
    expect(r.body.logoUrl).toMatch(/^\/storage\/institute-/);
  });
});
