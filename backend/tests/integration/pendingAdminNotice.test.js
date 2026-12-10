'use strict';

/**
 * Regressione: avviso agli admin per una prenotazione in attesa di approvazione.
 *  - deve arrivare a OGNI admin (la chiave di idempotenza era uguale per tutti:
 *    ne sopravviveva una sola riga, per un admin a caso);
 *  - il "richiedente" nella mail è chi ha prenotato, non l'admin destinatario.
 */

const dayjs = require('dayjs');
const { MailOutbox } = require('../../models');
const lifecycle = require('../../services/bookingLifecycle');
const { createAuthedUser, createCourse, createRoom, createBookingRule } = require('../factories');

describe('avviso agli admin: prenotazione da approvare', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('una riga per ciascun admin, con il richiedente vero nel testo', async () => {
    const course = await createCourse();
    const { user: student } = await createAuthedUser({
      role: 'studente',
      firstName: 'Giulia',
      lastName: 'Richiedente',
      courseId: course.id,
      matricola: 'PA-001',
    });
    await createBookingRule({ role: 'studente' });
    const admins = [];
    for (const [firstName, lastName] of [
      ['Anna', 'Coordinatrice'],
      ['Bruno', 'Segreteria'],
    ]) {
      admins.push((await createAuthedUser({ role: 'admin', firstName, lastName })).user);
    }
    const room = await createRoom({ requiresApproval: true });
    const start = dayjs().add(2, 'day').hour(10).minute(0).second(0).millisecond(0);

    const { status } = await lifecycle.book({
      actor: student,
      roomId: room.id,
      startTime: start.toDate(),
      endTime: start.add(1, 'hour').toDate(),
    });
    expect(status).toBe('pending_approval');

    const rows = await MailOutbox.findAll({ where: { kind: 'booking_pending_admin' } });
    expect(rows.map((r) => r.to).sort()).toEqual(admins.map((a) => a.email).sort());
    for (const row of rows) {
      expect(row.bodyHtml).toContain('Giulia Richiedente');
      expect(row.bodyHtml).toContain(student.email);
      for (const a of admins) expect(row.bodyHtml).not.toContain(a.lastName);
    }
  });
});
