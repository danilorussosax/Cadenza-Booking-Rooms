'use strict';

/** Regressione: tipo di attrezzatura fuori dall'enum → 400 INVALID_ENUM, non 500. */
const request = require('supertest');
const { buildApp } = require('../../app');
const { EquipmentTemplate } = require('../../models');
const { createAdmin, createRoom } = require('../factories');

const app = buildApp({ serveFrontend: false });

describe('tipo di attrezzatura non valido', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });

  it('attrezzatura: 400 INVALID_ENUM con il campo', async () => {
    const { authHeader } = await createAdmin();
    const room = await createRoom();
    const r = await request(app)
      .post('/api/structure/equipment')
      .set('Authorization', authHeader)
      .send({ roomId: room.id, name: 'Leggio', type: 'astronave' });
    expect(r.status).toBe(400);
    expect(r.body.code).toBe('INVALID_ENUM');
    expect(r.body.field).toBe('type');
  });

  it('modello di attrezzatura: 400 INVALID_ENUM alla creazione e alla modifica', async () => {
    const { authHeader } = await createAdmin();
    const created = await request(app)
      .post('/api/structure/equipment-templates')
      .set('Authorization', authHeader)
      .send({ name: 'Leggio', type: 'astronave' });
    expect(created.status).toBe(400);
    expect(created.body.code).toBe('INVALID_ENUM');

    const tpl = await EquipmentTemplate.create({ name: 'Sedia', type: 'altro' });
    const updated = await request(app)
      .put(`/api/structure/equipment-templates/${tpl.id}`)
      .set('Authorization', authHeader)
      .send({ type: 'astronave' });
    expect(updated.status).toBe(400);
    expect(updated.body.code).toBe('INVALID_ENUM');
    expect((await EquipmentTemplate.findByPk(tpl.id)).type).toBe('altro');
  });
});
