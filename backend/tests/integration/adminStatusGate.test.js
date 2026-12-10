'use strict';

/**
 * Decisione del 10/12/2026: un admin "in attesa" o "rifiutato" non usa le API
 * admin né i poteri di admin nelle altre rotte (prima requireRole guardava
 * solo il ruolo e isAdmin ignorava lo stato).
 */
const dayjs = require('dayjs');
const request = require('supertest');
const { buildApp } = require('../../app');
const { createAdmin, createAuthedUser, createRoom, createBookingRule } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('admin non approvato', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  for (const [status, code] of [
    ['pending', 'ACCOUNT_PENDING'],
    ['rejected', 'ACCOUNT_REJECTED'],
  ]) {
    it(`${status}: 403 ${code} sulle API admin`, async () => {
      await createAdmin(); // un admin approvato resta, come in un istituto reale
      const { authHeader } = await createAdmin({ status });
      for (const path of ['/api/users', '/api/admin/audit-log', '/api/admin/quotas']) {
        const r = await request(app).get(path).set('Authorization', authHeader);
        expect(`${path} → ${r.status} ${r.body.code}`).toBe(`${path} → 403 ${code}`);
      }
    });
  }

  it('pending: non prenota per conto di altri come farebbe un admin', async () => {
    await createAdmin();
    const { authHeader } = await createAdmin({ status: 'pending' });
    const { user: student } = await createAuthedUser({ role: 'studente' });
    await createBookingRule({ role: 'admin' });
    const room = await createRoom();
    const start = dayjs().add(2, 'day').hour(10).minute(0).second(0).millisecond(0);
    const r = await request(app)
      .post('/api/bookings')
      .set('Authorization', authHeader)
      .send({
        roomId: room.id,
        startTime: start.toISOString(),
        endTime: start.add(1, 'hour').toISOString(),
        onBehalfOfUserId: student.id,
      });
    expect(r.status).toBe(403);
    expect(r.body.code).toBe('ACCOUNT_PENDING');
  });

  it('admin approvato: invariato', async () => {
    const { authHeader } = await createAdmin();
    const r = await request(app).get('/api/users').set('Authorization', authHeader);
    expect(r.status).toBe(200);
  });
});
