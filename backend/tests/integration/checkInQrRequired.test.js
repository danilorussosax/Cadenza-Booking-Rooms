'use strict';

/**
 * POST /api/bookings/:id/checkin — la presenza si prova con il QR dell'aula.
 *
 * Chi non è admin approvato conferma la presenza solo con il token valido del
 * QR affisso all'aula (`qrToken`): senza token → 403 CHECKIN_QR_REQUIRED, con
 * token sbagliato → 400 CHECKIN_INVALID_QR_TOKEN. Un admin approvato può
 * confermare senza QR; un admin in attesa di approvazione no.
 */

const request = require('supertest');
const { buildApp } = require('../../app');
const { createAuthedUser, createBooking, createRoom } = require('../factories');
const { Booking } = require('../../models');

const app = buildApp({ serveFrontend: false });
const QR = 'a1b2c3d4e5f60718293a4b5c6d7e8f90';

// Prenotazione già iniziata da 2 minuti: finestra di check-in aperta.
async function bookingInWindow(user) {
  const room = await createRoom({ requireCheckIn: true, qrToken: QR });
  const startTime = new Date(Date.now() - 2 * 60 * 1000);
  return createBooking({
    user,
    room,
    startTime,
    endTime: new Date(startTime.getTime() + 60 * 60 * 1000),
  });
}

function checkin(bookingId, authHeader, body) {
  return request(app)
    .post(`/api/bookings/${bookingId}/checkin`)
    .set('Authorization', authHeader)
    .send(body);
}

describe('check-in: prova di presenza con il QR dell’aula', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it.each([
    ['senza body', {}],
    ['token vuoto', { qrToken: '   ' }],
    ['token non stringa', { qrToken: 12345 }],
  ])('studente %s → 403 CHECKIN_QR_REQUIRED, presenza non registrata', async (_label, body) => {
    const { user, authHeader } = await createAuthedUser();
    const bk = await bookingInWindow(user);

    const res = await checkin(bk.id, authHeader, body);

    expect(res.status).toBe(403);
    expect(res.body.code).toBe('CHECKIN_QR_REQUIRED');
    await bk.reload();
    expect(bk.checkedInAt).toBeNull();
  });

  it('docente senza token → 403 CHECKIN_QR_REQUIRED', async () => {
    const { user, authHeader } = await createAuthedUser({ role: 'docente' });
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, {});
    expect(res.status).toBe(403);
    expect(res.body.code).toBe('CHECKIN_QR_REQUIRED');
  });

  it('admin non approvato senza token → 403 CHECKIN_QR_REQUIRED', async () => {
    const { user, authHeader } = await createAuthedUser({ role: 'admin', status: 'pending' });
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, {});
    expect(res.status).toBe(403);
    expect(res.body.code).toBe('CHECKIN_QR_REQUIRED');
  });

  it('token sbagliato → 400 CHECKIN_INVALID_QR_TOKEN', async () => {
    const { user, authHeader } = await createAuthedUser();
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, { qrToken: 'f'.repeat(32) });
    expect(res.status).toBe(400);
    expect(res.body.code).toBe('CHECKIN_INVALID_QR_TOKEN');
  });

  it('token del QR corretto → 200 e presenza registrata', async () => {
    const { user, authHeader } = await createAuthedUser();
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, { qrToken: QR });
    expect(res.status).toBe(200);
    const fresh = await Booking.findByPk(bk.id);
    expect(fresh.checkedInAt).not.toBeNull();
  });

  it('admin approvato può confermare senza QR', async () => {
    const { user, authHeader } = await createAuthedUser({ role: 'admin', status: 'approved' });
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, {});
    expect(res.status).toBe(200);
    expect(res.body.booking.checkedInAt).toBeTruthy();
  });

  it('admin approvato con token sbagliato → 400 CHECKIN_INVALID_QR_TOKEN', async () => {
    const { user, authHeader } = await createAuthedUser({ role: 'admin', status: 'approved' });
    const bk = await bookingInWindow(user);
    const res = await checkin(bk.id, authHeader, { qrToken: 'nope-nope-nope-nope' });
    expect(res.status).toBe(400);
    expect(res.body.code).toBe('CHECKIN_INVALID_QR_TOKEN');
  });
});
