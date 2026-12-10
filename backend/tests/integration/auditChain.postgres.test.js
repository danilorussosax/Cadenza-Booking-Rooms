'use strict';

/**
 * Catena di audit sotto concorrenza (solo PostgreSQL): scritture contemporanee
 * devono agganciarsi una dopo l'altra. Prima lettura dell'ultimo rowHash e
 * inserimento non erano atomici e la verifica segnalava falsi chain_gap.
 */
const { sequelize, AuditLog } = require('../../models');
const { verifyAuditIntegrity } = require('../../services/auditIntegrity');

const pg = sequelize.getDialect() === 'postgres';

beforeEach(() => globalThis.resetDatabase());

it.skipIf(!pg)('30 scritture concorrenti formano una catena senza buchi', async () => {
  await Promise.all(
    Array.from({ length: 30 }, (_, i) =>
      AuditLog.appendChained({
        actorId: null,
        action: 'POST',
        targetType: 'course',
        targetId: i,
        path: `/api/courses/${i}`,
        statusCode: 201,
        payload: { i },
        response: null,
        ip: '127.0.0.1',
        userAgent: 'test',
      }),
    ),
  );
  expect(await AuditLog.count()).toBe(30);
  const result = await verifyAuditIntegrity({ AuditLog });
  expect(result.issues.filter((x) => x.type === 'chain_gap')).toEqual([]);
  expect(result.ok).toBe(true);
});
