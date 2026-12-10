'use strict';

/**
 * Regressioni (difetti 5 e 7 del piano 2.0, docs/v2/PIANO_V2.md):
 *  - il blocco "admin senza 2FA" deve lasciar passare solo le rotte di
 *    /api/auth necessarie al setup, non ogni rotta che si chiami /me;
 *  - un errore non previsto non deve esporre messaggio e codice interni in
 *    produzione.
 */

const request = require('supertest');
const { buildApp } = require('../../app');
const { Booking } = require('../../models');
const { createAdmin, createAuthedUser } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('admin con 2FA disattivato', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  async function adminWithout2fa() {
    // twoFaActivatedAt valorizzato + twoFaEnabled false = 2FA disattivato: blocco immediato
    return createAdmin({ twoFaEnabled: false, twoFaActivatedAt: new Date() });
  }

  it('le rotte di setup di /api/auth restano raggiungibili', async () => {
    const { authHeader } = await adminWithout2fa();
    for (const path of ['/api/auth/me', '/api/auth/2fa/status']) {
      const r = await request(app).get(path).set('Authorization', authHeader);
      expect(`${path} → ${r.status}`).toBe(`${path} → 200`);
    }
  });

  it('le altre rotte chiamate /me sono bloccate con TWO_FA_REQUIRED_FOR_ADMIN', async () => {
    const { authHeader } = await adminWithout2fa();
    for (const [method, path] of [
      ['get', '/api/monte-ore/me'],
      ['put', '/api/monte-ore/me'],
      ['get', '/api/bookings/waitlist/me'],
      ['get', '/api/admin/audit-log'],
    ]) {
      const r = await request(app)[method](path).set('Authorization', authHeader).send({});
      expect(`${method} ${path} → ${r.status} ${r.body.code}`).toBe(
        `${method} ${path} → 403 TWO_FA_REQUIRED_FOR_ADMIN`,
      );
    }
  });
});

describe('errori non previsti', () => {
  const SECRET_MSG = 'relation "segreto_interno" does not exist';

  beforeEach(async () => {
    await globalThis.resetDatabase();
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  async function failingRequest() {
    const { authHeader } = await createAuthedUser({ role: 'studente' });
    const boom = Object.assign(new Error(SECRET_MSG), { code: '42P01' });
    vi.spyOn(Booking, 'findAndCountAll').mockRejectedValue(boom);
    vi.spyOn(Booking, 'findAll').mockRejectedValue(boom);
    return request(app).get('/api/bookings').set('Authorization', authHeader);
  }

  it('in produzione: 500 con messaggio generico, senza code né stack interni', async () => {
    const prev = process.env.NODE_ENV;
    process.env.NODE_ENV = 'production';
    vi.spyOn(console, 'error').mockImplementation(() => {});
    try {
      const r = await failingRequest();
      expect(r.status).toBe(500);
      expect(r.body).toEqual({ error: 'Errore interno del server' });
    } finally {
      process.env.NODE_ENV = prev;
    }
  });

  it('in test/sviluppo il messaggio resta visibile per il debug', async () => {
    const r = await failingRequest();
    expect(r.status).toBe(500);
    expect(r.body.error).toBe(SECRET_MSG);
  });
});
