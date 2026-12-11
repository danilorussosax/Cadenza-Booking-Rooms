'use strict';

/**
 * Anti-lockout al login M365 sotto concorrenza (solo PostgreSQL): gli ultimi
 * due admin che fanno login nello stesso istante con gruppi che li mappano a
 * docente non devono lasciare l'istituto senza amministratori. Il conteggio e
 * il salvataggio stanno nella stessa transazione, serializzata dal lock di
 * services/adminLockout (modello: adminLockout.postgres.test.js).
 */
const { sequelize, User } = require('../../models');
const { findOrCreateOAuthUser } = require('../../services/users/findOrCreate');

const pg = sequelize.getDialect() === 'postgres';
const ACTIVE_ADMIN = { role: 'admin', isActive: true, status: 'approved' };

function makeAdmin(n) {
  return User.create({
    email: `admin${n}@example.it`,
    microsoftId: `ms-admin-${n}`,
    firstName: 'Ad',
    lastName: `Min${n}`,
    role: 'admin',
    status: 'approved',
    isActive: true,
  });
}

function loginAsDocente(user) {
  return findOrCreateOAuthUser({
    provider: 'microsoft',
    providerUserId: user.microsoftId,
    email: user.email,
    groups: ['Docenti'],
  });
}

beforeEach(() => globalThis.resetDatabase());

it.skipIf(!pg)('login contemporanei degli ultimi due admin: ne resta uno', async () => {
  for (let round = 0; round < 5; round++) {
    await globalThis.resetDatabase();
    const a = await makeAdmin(1);
    const b = await makeAdmin(2);
    const [ua, ub] = await Promise.all([loginAsDocente(a), loginAsDocente(b)]);
    const roles = [ua.role, ub.role].sort();
    expect(roles, `giro ${round}`).toEqual(['admin', 'docente']);
    expect(await User.count({ where: ACTIVE_ADMIN }), `giro ${round}`).toBe(1);
  }
});
