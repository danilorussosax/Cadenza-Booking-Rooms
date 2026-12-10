'use strict';

/**
 * Regressione: una password che comincia con "$2" veniva scambiata per un
 * hash bcrypt e salvata in chiaro (hook beforeCreate/beforeUpdate di User).
 */
const bcrypt = require('bcryptjs');
const { User } = require('../../models');
const { createUser } = require('../factories');

describe('cifratura della password di User', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('una password che comincia con $2 viene cifrata alla creazione', async () => {
    const u = await createUser({ password: '$2Segreto123!' });
    const row = await User.findByPk(u.id);
    expect(row.passwordHash).not.toBe('$2Segreto123!');
    expect(row.passwordHash).toMatch(/^\$2[aby]\$\d{2}\$/);
    expect(await row.verifyPassword('$2Segreto123!')).toBe(true);
  });

  it('e anche al cambio password', async () => {
    const u = await createUser();
    await u.update({ passwordHash: '$2bNuova456!' });
    const row = await User.findByPk(u.id);
    expect(row.passwordHash).not.toBe('$2bNuova456!');
    expect(await row.verifyPassword('$2bNuova456!')).toBe(true);
  });

  it('un hash bcrypt completo (import, seed) resta com’è', async () => {
    const hash = await bcrypt.hash('Password1!', 4);
    // User.create diretto: la factory imposta sempre la password in chiaro.
    const u = await User.create({
      firstName: 'Imp',
      lastName: 'Ortato',
      email: 'import@test.invalid',
      passwordHash: hash,
    });
    const row = await User.findByPk(u.id);
    expect(row.passwordHash).toBe(hash);
    expect(await row.verifyPassword('Password1!')).toBe(true);
  });
});
