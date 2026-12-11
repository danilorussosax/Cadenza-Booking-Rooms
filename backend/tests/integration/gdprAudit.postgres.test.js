'use strict';

/**
 * Il rifiuto della cancellazione self-service di un admin resta nel registro
 * attività con l'azione GDPR_DEL_DENIED. Gira su entrambi i dialetti; su
 * PostgreSQL (job CI "Postgres-only") verifica anche che l'INSERT rispetti
 * `audit_log.action` VARCHAR(16): con il vecchio codice di 18 caratteri
 * l'INSERT falliva e il rifiuto non veniva mai registrato.
 */
const request = require('supertest');
const { buildApp } = require('../../app');
const { AuditLog } = require('../../models');
const { createAdmin } = require('../factories');

const app = buildApp({ serveFrontend: false });

beforeEach(() => globalThis.resetDatabase());

it('admin che chiede la cancellazione self-service: 403 e rifiuto registrato', async () => {
  const { user, authHeader } = await createAdmin();

  const res = await request(app)
    .post('/api/users/me/gdpr/delete-request')
    .set('Authorization', authHeader)
    .send({});

  expect(res.status).toBe(403);
  expect(res.body.code).toBe('ADMIN_SELF_DELETE_FORBIDDEN');
  const rows = await AuditLog.findAll({ where: { actorId: user.id, targetType: 'gdpr' } });
  expect(rows.map((r) => [r.action, r.statusCode])).toEqual([['GDPR_DEL_DENIED', 403]]);
});
