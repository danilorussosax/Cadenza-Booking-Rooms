import { expect, test } from '@playwright/test';
import { bearer, expectError, expectKeys, json, login } from './_client';

/**
 * Contratto trasversale: sonde operative, controllo dei ruoli, endpoint
 * pubblici del kiosk e dati di struttura usati da tutte le schermate.
 */

test.describe('sonde operative', () => {
  test('GET /api/health → 200 status ok (liveness, senza DB)', async ({ request }) => {
    const res = await request.get('/api/health');
    expect(res.status()).toBe(200);
    expect((await json(res)).status).toBe('ok');
  });

  test('GET /api/ready → 200 status ready con il controllo del database', async ({ request }) => {
    // deploy.sh fa il rollback se questa sonda non risponde 200
    const res = await request.get('/api/ready');
    expect(res.status()).toBe(200);
    const body = await json<{ status: string; checks: Record<string, { ok: boolean }> }>(res);
    expect(body.status).toBe('ready');
    expect(body.checks.database.ok).toBe(true);
  });
});

test.describe('controllo dei ruoli', () => {
  const ADMIN_ONLY = [
    '/api/admin/audit-log',
    '/api/admin/quotas',
    '/api/admin/mail-outbox',
    '/api/admin/users-overview',
  ];

  for (const path of ADMIN_ONLY) {
    test(`${path}: anonimo 401, studente e docente 403`, async ({ request }) => {
      await expectError(await request.get(path), 401);
      for (const who of ['studente', 'docente'] as const) {
        const token = await login(request, who);
        await expectError(await request.get(path, { headers: bearer(token) }), 403);
      }
    });
  }

  test('le rotte admin rispondono 2xx all’admin', async ({ request }) => {
    const token = await login(request, 'admin');
    for (const path of ADMIN_ONLY) {
      const res = await request.get(path, { headers: bearer(token) });
      expect(res.status(), path).toBeLessThan(300);
    }
  });

  test('rotta API sconosciuta → 404', async ({ request }) => {
    // La 1.x risponde con la pagina HTML di default di Express: il contratto
    // fissa solo lo stato. Il backend Go può rispondere in JSON.
    const token = await login(request, 'studente');
    const res = await request.get('/api/rotta-che-non-esiste', { headers: bearer(token) });
    expect(res.status()).toBe(404);
  });
});

test.describe('struttura e kiosk', () => {
  test('GET /api/structure/rooms → { rooms } con edificio annidato', async ({ request }) => {
    const token = await login(request, 'studente');
    const res = await request.get('/api/structure/rooms', { headers: bearer(token) });
    expect(res.status()).toBe(200);
    const body = await json<{ rooms: Record<string, unknown>[] }>(res);
    expect(Array.isArray(body.rooms)).toBe(true);
    expect(body.rooms.length).toBeGreaterThanOrEqual(2);
    const room = body.rooms.find((r) => r.name === 'Aula 101');
    expectKeys(
      room,
      ['id', 'buildingId', 'name', 'capacity', 'type', 'isBookable', 'requireCheckIn', 'building'],
      'room',
    );
    expectKeys(room?.building, ['id', 'instituteId', 'name'], 'room.building');
  });

  test('GET /api/public/institute → dati minimi, senza autenticazione', async ({ request }) => {
    const res = await request.get('/api/public/institute');
    expect(res.status()).toBe(200);
    const body = await json<{ institute: Record<string, unknown> }>(res);
    expectKeys(body.institute, ['id', 'name', 'city', 'logoUrl'], 'institute');
    // il canale pubblico non deve esporre configurazioni interne
    expect(Object.keys(body.institute).length).toBeLessThanOrEqual(8);
  });

  test('GET /api/courses è pubblico (serve alla registrazione)', async ({ request }) => {
    const res = await request.get('/api/courses');
    expect(res.status()).toBe(200);
  });
});
