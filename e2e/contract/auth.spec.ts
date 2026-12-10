import { expect, test } from '@playwright/test';
import {
  PASSWORD,
  USERS,
  bearer,
  expectError,
  expectKeys,
  expectNoSecrets,
  json,
  login,
} from './_client';

/**
 * Contratto di autenticazione: login, sessione corrente, rifiuti.
 * Il backend Go deve accettare gli hash bcrypt e i JWT con tokenVersion
 * della 1.x (fase 2 del piano).
 */

const USER_FIELDS = [
  'id',
  'email',
  'firstName',
  'lastName',
  'role',
  'status',
  'matricola',
  'courseId',
  'isActive',
  'tokenVersion',
  'twoFaEnabled',
] as const;

test.describe('POST /api/auth/login', () => {
  test('credenziali valide → 200 con token JWT e utente senza segreti', async ({ request }) => {
    const res = await request.post('/api/auth/login', {
      data: { email: USERS.studente, password: PASSWORD },
    });
    expect(res.status()).toBe(200);
    const body = await json<{ token: string; user: Record<string, unknown> }>(res);
    expectKeys(body, ['token', 'user'], 'login');
    expect(body.token.split('.'), 'JWT in tre parti').toHaveLength(3);
    expectKeys(body.user, USER_FIELDS, 'login.user');
    expectNoSecrets(body.user, 'login.user');
    expect(body.user.email).toBe(USERS.studente);
    expect(body.user.role).toBe('studente');
  });

  test('password errata → 401 INVALID_CREDENTIALS', async ({ request }) => {
    const res = await request.post('/api/auth/login', {
      data: { email: USERS.admin, password: 'sbagliata' },
    });
    await expectError(res, 401, 'INVALID_CREDENTIALS');
  });

  test('utente inesistente → stessa risposta della password errata', async ({ request }) => {
    const res = await request.post('/api/auth/login', {
      data: { email: 'nessuno@test.local', password: PASSWORD },
    });
    await expectError(res, 401, 'INVALID_CREDENTIALS');
  });

  test('corpo vuoto → 401 INVALID_CREDENTIALS', async ({ request }) => {
    const res = await request.post('/api/auth/login', { data: {} });
    await expectError(res, 401, 'INVALID_CREDENTIALS');
  });
});

test.describe('GET /api/auth/me', () => {
  test('con token → 200 { user } coerente con il login', async ({ request }) => {
    const token = await login(request, 'docente');
    const res = await request.get('/api/auth/me', { headers: bearer(token) });
    expect(res.status()).toBe(200);
    const body = await json<{ user: Record<string, unknown> }>(res);
    expectKeys(body.user, USER_FIELDS, 'me.user');
    expectNoSecrets(body.user, 'me.user');
    expect(body.user.email).toBe(USERS.docente);
    expect(body.user.role).toBe('docente');
  });

  test('senza token → 401', async ({ request }) => {
    await expectError(await request.get('/api/auth/me'), 401);
  });

  test('token malformato → 401', async ({ request }) => {
    await expectError(await request.get('/api/auth/me', { headers: bearer('non-un-jwt') }), 401);
  });
});
