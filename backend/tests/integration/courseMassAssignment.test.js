'use strict';

/** Regressione: POST/PUT /api/courses accettano solo i campi del corso. */
const request = require('supertest');
const { buildApp } = require('../../app');
const { Course } = require('../../models');
const { createAdmin } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('corsi: niente mass assignment', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('POST ignora id, timestamp e deletedAt', async () => {
    const { authHeader } = await createAdmin();
    const r = await request(app).post('/api/courses').set('Authorization', authHeader).send({
      code: 'MA1',
      name: 'Corso',
      id: 999,
      deletedAt: '2020-01-01T00:00:00Z',
      createdAt: '2000-01-01T00:00:00Z',
    });
    expect(r.status).toBe(201);
    expect(r.body.course.id).not.toBe(999);
    const row = await Course.findByPk(r.body.course.id, { paranoid: false });
    expect(row.deletedAt).toBeNull();
    expect(new Date(row.createdAt).getFullYear()).toBeGreaterThan(2000);
  });

  it('PUT non può cancellare né rinumerare il corso', async () => {
    const { authHeader } = await createAdmin();
    const c = await Course.create({ code: 'MA2', name: 'Prima' });
    const r = await request(app)
      .put(`/api/courses/${c.id}`)
      .set('Authorization', authHeader)
      .send({ name: 'Dopo', deletedAt: '2020-01-01T00:00:00Z' });
    expect(r.status).toBe(200);
    const row = await Course.findByPk(c.id, { paranoid: false });
    expect(row.name).toBe('Dopo');
    expect(row.deletedAt).toBeNull();
  });
});
