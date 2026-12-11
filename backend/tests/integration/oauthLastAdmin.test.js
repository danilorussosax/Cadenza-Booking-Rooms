'use strict';

/**
 * Login Microsoft con riallineamento del ruolo dai gruppi M365
 * (services/users/findOrCreate.syncExistingOAuthUser): non deve mai togliere
 * il ruolo all'ultimo admin attivo e approvato. In quel caso il ruolo resta
 * admin, il login prosegue e resta un log di avviso. Stessa regola di
 * PUT /api/users/:id e del «Forza riallineamento» (services/adminLockout).
 */

const { findOrCreateOAuthUser } = require('../../services/users/findOrCreate');
const logger = require('../../lib/logger');
const { User } = require('../../models');

const ACTIVE_ADMIN = { role: 'admin', isActive: true, status: 'approved' };
let seq = 0;

function makeAdmin(overrides = {}) {
  seq += 1;
  return User.create({
    email: `admin${seq}@example.it`,
    microsoftId: `ms-admin-${seq}`,
    firstName: 'Ad',
    lastName: `Min${seq}`,
    role: 'admin',
    status: 'approved',
    isActive: true,
    ...overrides,
  });
}

function loginAsDocente(user) {
  return findOrCreateOAuthUser({
    provider: 'microsoft',
    providerUserId: user.microsoftId,
    email: user.email,
    groups: ['Docenti'], // mapping di default → docente
  });
}

describe('login M365: anti-lockout dell’ultimo admin', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('l’ultimo admin resta admin, il login prosegue e lascia un avviso', async () => {
    const warn = vi.spyOn(logger, 'warn');
    const admin = await makeAdmin();

    const u = await loginAsDocente(admin);

    expect(u.id).toBe(admin.id);
    expect(u.role).toBe('admin');
    await admin.reload();
    expect(admin.role).toBe('admin');
    expect(admin.m365Groups).toEqual(['docenti']); // lo snapshot si aggiorna comunque
    expect(await User.count({ where: ACTIVE_ADMIN })).toBe(1);
    expect(warn).toHaveBeenCalledWith(
      expect.objectContaining({ userId: admin.id, from: 'admin', to: 'docente' }),
      expect.stringContaining('ultimo amministratore'),
    );
  });

  it('admin disattivati o in attesa non contano: l’ultimo attivo resta admin', async () => {
    await makeAdmin({ isActive: false });
    await makeAdmin({ status: 'pending' });
    const admin = await makeAdmin();

    const u = await loginAsDocente(admin);

    expect(u.role).toBe('admin');
    await admin.reload();
    expect(admin.role).toBe('admin');
  });

  it('con un altro admin attivo il riallineamento procede', async () => {
    await makeAdmin();
    const admin = await makeAdmin();

    const u = await loginAsDocente(admin);

    expect(u.role).toBe('docente');
    await admin.reload();
    expect(admin.role).toBe('docente');
    expect(await User.count({ where: ACTIVE_ADMIN })).toBe(1);
  });

  it('i due ultimi admin che fanno login uno dopo l’altro: ne resta uno', async () => {
    const a = await makeAdmin();
    const b = await makeAdmin();

    expect((await loginAsDocente(a)).role).toBe('docente');
    expect((await loginAsDocente(b)).role).toBe('admin');
    expect(await User.count({ where: ACTIVE_ADMIN })).toBe(1);
  });
});
