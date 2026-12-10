import { expect, test, type APIResponse } from '@playwright/test';
import { bearer, expectError, expectKeys, json, login, slot } from './_client';

/**
 * Contratto delle prenotazioni: forma delle risposte, codici d'errore,
 * permessi e garanzia di non sovrapposizione sotto concorrenza.
 *
 * Seed: Aula 101 (roomId 1, richiede check-in) e Sala concerti (roomId 2).
 * Ogni test usa un proprio giorno (slot(dayOffset, …)) per restare isolato.
 */

const AULA_101 = 1;
const SALA_CONCERTI = 2;

const BOOKING_FIELDS = [
  'id',
  'userId',
  'roomId',
  'startTime',
  'endTime',
  'type',
  'status',
  'purpose',
  'notes',
  'cancelledAt',
  'recurrenceId',
  'origin',
] as const;

type Booking = Record<string, unknown> & { id: number; status: string };

// Prenotazioni create dal test in corso: si cancellano alla fine, così la suite
// si può rieseguire sullo stesso server (anche il backend Go avviato a mano).
const created: { id: number; token: string }[] = [];
async function remember(res: APIResponse, token: string): Promise<Booking> {
  const { booking } = await json<{ booking: Booking }>(res);
  created.push({ id: booking.id, token });
  return booking;
}
test.afterEach(async ({ request }) => {
  for (const { id, token } of created.splice(0)) {
    await request.delete(`/api/bookings/${id}`, { headers: bearer(token) });
  }
});

test.describe('POST /api/bookings', () => {
  test('crea → 201 { booking } confermata, con user e room annidati', async ({ request }) => {
    const token = await login(request, 'studente');
    const s = slot(21, 10);
    const res = await request.post('/api/bookings', {
      headers: bearer(token),
      data: { roomId: AULA_101, ...s, type: 'studio_individuale' },
    });
    expect(res.status()).toBe(201);
    const booking = await remember(res, token);
    expectKeys(booking, [...BOOKING_FIELDS, 'user', 'room'], 'booking');
    expect(booking.status).toBe('confirmed');
    expect(booking.roomId).toBe(AULA_101);
    expect(booking.origin).toBe('manual');
    // gli istanti tornano in UTC ISO-8601, identici a quelli inviati
    expect(booking.startTime).toBe(s.startTime);
    expect(booking.endTime).toBe(s.endTime);
  });

  test('stessa aula e fascia già occupata → 400 BOOKING_CONFLICT con suggerimenti', async ({
    request,
  }) => {
    const s = slot(22, 11);
    const studente = await login(request, 'studente');
    const first = await request.post('/api/bookings', {
      headers: bearer(studente),
      data: { roomId: AULA_101, ...s, type: 'studio_individuale' },
    });
    expect(first.status()).toBe(201);
    await remember(first, studente);

    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'docente')),
      data: { roomId: AULA_101, ...s, type: 'lezione' },
    });
    const body = await expectError(res, 400, 'BOOKING_CONFLICT');
    expect(Array.isArray(body.issues)).toBe(true);
    expect(Array.isArray(body.suggestions)).toBe(true);
    for (const sug of body.suggestions as Record<string, unknown>[]) {
      expectKeys(sug, ['roomId', 'startTime', 'endTime', 'reason'], 'suggestion');
    }
  });

  test('fine prima dell’inizio → 400 BOOKING_INVALID con elenco issues', async ({ request }) => {
    const s = slot(23, 12);
    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'studente')),
      data: { roomId: AULA_101, startTime: s.endTime, endTime: s.startTime },
    });
    const body = await expectError(res, 400, 'BOOKING_INVALID');
    expect((body.issues as string[]).length).toBeGreaterThanOrEqual(1);
  });

  test('nel passato → 400 BOOKING_INVALID', async ({ request }) => {
    const s = slot(-2, 10);
    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'studente')),
      data: { roomId: SALA_CONCERTI, ...s },
    });
    await expectError(res, 400, 'BOOKING_INVALID');
  });

  test('aula inesistente → 400 BOOKING_INVALID', async ({ request }) => {
    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'studente')),
      data: { roomId: 999_999, ...slot(24, 10) },
    });
    await expectError(res, 400, 'BOOKING_INVALID');
  });

  test('campi obbligatori mancanti → 400 con details per campo', async ({ request }) => {
    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'studente')),
      data: {},
    });
    const body = await expectError(res, 400);
    const fields = (body.details as { path: string }[]).map((d) => d.path).sort();
    expect(fields).toEqual(['endTime', 'roomId', 'startTime']);
  });

  test('tipo non ammesso → 400', async ({ request }) => {
    const res = await request.post('/api/bookings', {
      headers: bearer(await login(request, 'studente')),
      data: { roomId: AULA_101, ...slot(25, 10), type: 'studio' },
    });
    await expectError(res, 400);
  });

  test('senza autenticazione → 401', async ({ request }) => {
    const res = await request.post('/api/bookings', {
      data: { roomId: AULA_101, ...slot(25, 12) },
    });
    await expectError(res, 401);
  });
});

test.describe('lettura e cancellazione', () => {
  test('GET /api/bookings → { bookings } con X-Total-Count', async ({ request }) => {
    const res = await request.get('/api/bookings?limit=5', {
      headers: bearer(await login(request, 'studente')),
    });
    expect(res.status()).toBe(200);
    const body = await json<{ bookings: Booking[] }>(res);
    expect(Array.isArray(body.bookings)).toBe(true);
    expect(body.bookings.length).toBeLessThanOrEqual(5);
    expect(Number(res.headers()['x-total-count'])).toBeGreaterThanOrEqual(body.bookings.length);
  });

  test('ciclo completo: crea, leggi, rifiuto altrui, cancella, slot di nuovo libero', async ({
    request,
  }) => {
    const owner = await login(request, 'studente');
    const other = await login(request, 'docente');
    const s = slot(26, 15);

    const first = await request.post('/api/bookings', {
      headers: bearer(owner),
      data: { roomId: AULA_101, ...s, type: 'studio_individuale' },
    });
    expect(first.status()).toBe(201);
    const booking = await remember(first, owner);

    const read = await request.get(`/api/bookings/${booking.id}`, { headers: bearer(owner) });
    expect(read.status()).toBe(200);
    expect((await json<{ booking: Booking }>(read)).booking.id).toBe(booking.id);

    // Un altro utente non la vede (403 FORBIDDEN; un id inesistente dà 404 NOT_FOUND)…
    await expectError(
      await request.get(`/api/bookings/${booking.id}`, { headers: bearer(other) }),
      403,
      'FORBIDDEN',
    );
    await expectError(
      await request.get('/api/bookings/999999', { headers: bearer(other) }),
      404,
      'NOT_FOUND',
    );
    // …e non può cancellarla. Nota 1.x: qui risponde 403 senza code.
    await expectError(
      await request.delete(`/api/bookings/${booking.id}`, { headers: bearer(other) }),
      403,
    );

    const cancelled = await request.delete(`/api/bookings/${booking.id}`, {
      headers: bearer(owner),
    });
    expect(cancelled.status()).toBe(200);
    const cancelBody = await json<{ message: string; booking: Booking }>(cancelled);
    expect(cancelBody.booking.status).toBe('cancelled');
    expect(cancelBody.booking.cancelledAt).toBeTruthy();

    // la fascia liberata è di nuovo prenotabile
    const rebooked = await request.post('/api/bookings', {
      headers: bearer(other),
      data: { roomId: AULA_101, ...s, type: 'lezione' },
    });
    expect(rebooked.status()).toBe(201);
    await remember(rebooked, other);
  });
});

test.describe('integrità sotto concorrenza', () => {
  test('12 richieste parallele sullo stesso slot → esattamente una 201', async ({ request }) => {
    const tokens = await Promise.all(
      (['studente', 'docente', 'admin'] as const).map((who) => login(request, who)),
    );
    const s = slot(27, 9);
    const results = await Promise.all(
      Array.from({ length: 12 }, (_, i) =>
        request.post('/api/bookings', {
          headers: bearer(tokens[i % tokens.length]),
          data: { roomId: SALA_CONCERTI, ...s, type: 'prova' },
        }),
      ),
    );
    const statuses = results.map((r) => r.status());
    expect(statuses.filter((st) => st === 201)).toHaveLength(1);
    const winner = statuses.indexOf(201);
    await remember(results[winner], tokens[winner % tokens.length]);
    for (const r of results.filter((x) => x.status() !== 201)) {
      await expectError(r, 400, 'BOOKING_CONFLICT');
    }
  });
});
