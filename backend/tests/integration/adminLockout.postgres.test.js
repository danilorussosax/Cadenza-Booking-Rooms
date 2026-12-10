'use strict';

/**
 * Anti-lockout sotto concorrenza (solo PostgreSQL): due admin che si
 * disattivano a vicenda nello stesso istante non devono lasciare l'istituto
 * senza amministratori. Prima conteggio e modifica non erano atomici e
 * passavano entrambe.
 */
const request = require('supertest');
const { buildApp } = require('../../app');
const { sequelize, User } = require('../../models');
const { createAdmin } = require('../factories');

const pg = sequelize.getDialect() === 'postgres';
const app = buildApp({ serveFrontend: false });

beforeEach(() => globalThis.resetDatabase());

it.skipIf(!pg)('due rimozioni incrociate degli ultimi due admin: ne passa una sola', async () => {
  for (let round = 0; round < 5; round++) {
    await globalThis.resetDatabase();
    const a = await createAdmin();
    const b = await createAdmin();
    const [ra, rb] = await Promise.all([
      request(app)
        .put(`/api/users/${b.user.id}`)
        .set('Authorization', a.authHeader)
        .send({ isActive: false }),
      request(app)
        .put(`/api/users/${a.user.id}`)
        .set('Authorization', b.authHeader)
        .send({ isActive: false }),
    ]);
    const statuses = [ra.status, rb.status].sort();
    expect(statuses, `giro ${round}`).toEqual([200, 409]);
    const active = await User.count({
      where: { role: 'admin', isActive: true, status: 'approved' },
    });
    expect(active, `giro ${round}`).toBe(1);
  }
});
