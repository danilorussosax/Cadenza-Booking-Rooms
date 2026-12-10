'use strict';

/**
 * Regressione di sicurezza: Room.qrToken è il segreto stampato nel QR della
 * porta dell'aula; il check-in lo richiede per provare la presenza fisica.
 * Se una risposta API lo espone, chiunque abbia fatto login può fare il
 * check-in da remoto e aggirare l'annullamento delle prenotazioni fantasma.
 * Nessuna risposta deve contenerlo, a nessuna profondità e per nessun ruolo;
 * il backend lo usa solo internamente (check-in, generazione del QR).
 */

const dayjs = require('dayjs');
const request = require('supertest');
const { buildApp } = require('../../app');
const { Room } = require('../../models');
const {
  createAuthedUser,
  createAdmin,
  createCourse,
  createRoom,
  createBooking,
  createBookingRule,
} = require('../factories');

const app = buildApp({ serveFrontend: false });
const TOKEN = 'f'.repeat(32);

function keysDeep(value, out = new Set()) {
  if (Array.isArray(value)) value.forEach((v) => keysDeep(v, out));
  else if (value && typeof value === 'object')
    for (const [k, v] of Object.entries(value)) {
      out.add(k);
      keysDeep(v, out);
    }
  return out;
}
const expectNoToken = (body, label) =>
  expect(keysDeep(body).has('qrToken'), `${label}: qrToken esposto`).toBe(false);

describe('Room.qrToken non esce mai dalle API', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('liste e dettagli di aule ed edifici, per studente, docente e admin', async () => {
    const room = await createRoom({ requireCheckIn: true, qrToken: TOKEN });
    for (const role of ['studente', 'docente', 'admin']) {
      const { authHeader } = await createAuthedUser({ role });
      for (const path of [
        '/api/structure/rooms',
        `/api/structure/rooms/${room.id}`,
        '/api/structure/buildings',
        `/api/structure/buildings/${room.buildingId}`,
      ]) {
        const r = await request(app).get(path).set('Authorization', authHeader);
        expect(r.status, `${role} ${path}`).toBe(200);
        expectNoToken(r.body, `${role} ${path}`);
      }
    }
  });

  it('aula annidata nelle prenotazioni (creazione, lista, dettaglio)', async () => {
    const course = await createCourse();
    const { user, authHeader } = await createAuthedUser({
      role: 'studente',
      courseId: course.id,
      matricola: 'QR-001',
    });
    await createBookingRule({ role: 'studente' });
    const room = await createRoom({ qrToken: TOKEN });
    const start = dayjs().add(2, 'day').hour(10).minute(0).second(0).millisecond(0);
    const created = await request(app)
      .post('/api/bookings')
      .set('Authorization', authHeader)
      .send({
        roomId: room.id,
        startTime: start.toISOString(),
        endTime: start.add(1, 'hour').toISOString(),
        type: 'studio_individuale',
      });
    expect(created.status).toBe(201);
    expectNoToken(created.body, 'POST /api/bookings');

    const other = await createBooking({ user, room, startTime: start.add(1, 'day').toDate() });
    for (const path of ['/api/bookings', `/api/bookings/${other.id}`]) {
      const r = await request(app).get(path).set('Authorization', authHeader);
      expect(r.status, path).toBe(200);
      expectNoToken(r.body, path);
    }
  });

  it('il QR resta stabile: generarlo non ruota il token salvato', async () => {
    const { authHeader } = await createAdmin();
    const room = await createRoom({ requireCheckIn: true, qrToken: TOKEN });
    for (let i = 0; i < 2; i++) {
      const r = await request(app)
        .get(`/api/structure/rooms/${room.id}/qr`)
        .set('Authorization', authHeader);
      expect(r.status).toBe(200);
    }
    const stored = await Room.scope('withQrToken').findByPk(room.id);
    expect(stored.qrToken).toBe(TOKEN);
  });
});
