'use strict';

/**
 * Anti-lockout dell'ultimo admin anche nel riallineamento M365
 * (POST /api/admin/users-overview/realign), che prima non lo controllava.
 */
const request = require('supertest');
const { buildApp } = require('../../app');
const { GroupRoleMap, User } = require('../../models');
const { createAdmin } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('ultimo admin: riallineamento dai gruppi M365', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('non può togliere il ruolo all’ultimo admin attivo (409 LAST_ADMIN_LOCKOUT)', async () => {
    await GroupRoleMap.create({ groupDisplayName: 'Docenti', role: 'docente', priority: 1 });
    const { user, authHeader } = await createAdmin({ m365Groups: ['Docenti'] });
    const r = await request(app)
      .post('/api/admin/users-overview/realign')
      .set('Authorization', authHeader)
      .send({ email: user.email });
    expect(r.status).toBe(409);
    expect(r.body.code).toBe('LAST_ADMIN_LOCKOUT');
    expect((await User.findByPk(user.id)).role).toBe('admin');
  });

  it('con un altro admin attivo il riallineamento procede', async () => {
    await GroupRoleMap.create({ groupDisplayName: 'Docenti', role: 'docente', priority: 1 });
    const { user, authHeader } = await createAdmin({ m365Groups: ['Docenti'] });
    await createAdmin();
    const r = await request(app)
      .post('/api/admin/users-overview/realign')
      .set('Authorization', authHeader)
      .send({ email: user.email });
    expect(r.status).toBe(200);
    expect((await User.findByPk(user.id)).role).toBe('docente');
  });
});
