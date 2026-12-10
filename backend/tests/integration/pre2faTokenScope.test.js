'use strict';

/**
 * Regressione di sicurezza: il token temporaneo emesso dopo la password
 * (claim `tfa: 'pre'`, 5 minuti, stesso segreto) serve SOLO a
 * /api/auth/2fa/verify e /resend. Non deve valere come sessione: altrimenti
 * la sola password basta a usare l'API e il secondo fattore è aggirato.
 */

const request = require('supertest');
const { buildApp } = require('../../app');
const twoFa = require('../../services/twoFa');
const { createAdmin, createAuthedUser } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('token pre-2FA: non è una sessione', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('rifiutato da authenticate (401) su rotte utente e admin', async () => {
    const { user } = await createAdmin({ twoFaEnabled: true, twoFaActivatedAt: new Date() });
    const pre = twoFa.signPre2faToken(user.id, user.tokenVersion);
    for (const path of ['/api/auth/me', '/api/admin/audit-log', '/api/bookings']) {
      const r = await request(app).get(path).set('Authorization', `Bearer ${pre}`);
      expect(`${path} → ${r.status}`).toBe(`${path} → 401`);
    }
  });

  it('rifiutato dall’export iCal con Bearer', async () => {
    const { user } = await createAuthedUser({ role: 'studente' });
    const pre = twoFa.signPre2faToken(user.id, user.tokenVersion);
    const r = await request(app).get('/api/bookings/ical').set('Authorization', `Bearer ${pre}`);
    expect(r.status).toBe(401);
  });

  it('il token di sessione completo continua a funzionare', async () => {
    const { authHeader } = await createAdmin({ twoFaEnabled: true, twoFaActivatedAt: new Date() });
    const r = await request(app).get('/api/auth/me').set('Authorization', authHeader);
    expect(r.status).toBe(200);
  });
});
