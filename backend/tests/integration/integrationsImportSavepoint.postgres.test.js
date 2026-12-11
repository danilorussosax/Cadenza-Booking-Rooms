'use strict';

/**
 * Import Isidata/ESSE3 su PostgreSQL: un errore del database su un singolo
 * utente non deve annullare in silenzio tutto l'import.
 *
 * Prima ogni utente era scritto direttamente nella transazione esterna: il
 * primo errore (qui l'email di un utente cancellato, vincolo unico) lasciava
 * la transazione PostgreSQL interrotta, il COMMIT diventava un ROLLBACK
 * silenzioso e la risposta dichiarava utenti creati che non esistevano.
 * Ora ogni utente ha il proprio SAVEPOINT: l'errore scarta solo quella riga.
 */
const request = require('supertest');
const ExcelJS = require('exceljs');
const { buildApp } = require('../../app');
const { sequelize, User, IntegrationSyncRun } = require('../../models');
const { createAdmin, createUser } = require('../factories');

const pg = sequelize.getDialect() === 'postgres';
const app = buildApp({ serveFrontend: false });

async function xlsx(rows) {
  const wb = new ExcelJS.Workbook();
  const ws = wb.addWorksheet('Export');
  rows.forEach((r) => ws.addRow(r));
  return Buffer.from(await wb.xlsx.writeBuffer());
}

async function previewAndApply(source, authHeader, buf) {
  const preview = await request(app)
    .post(`/api/admin/integrations/${source}-csv/preview`)
    .set('Authorization', authHeader)
    .attach('file', buf, `${source}.xlsx`);
  expect(preview.status).toBe(200);
  return request(app)
    .post(`/api/admin/integrations/${source}-csv/apply`)
    .set('Authorization', authHeader)
    .send({ token: preview.body.token, confirmedDiffHash: preview.body.hash });
}

beforeEach(() => globalThis.resetDatabase());

describe.skipIf(!pg)('import anagrafica su PostgreSQL: un SAVEPOINT per utente', () => {
  for (const source of ['isidata', 'esse3']) {
    it(`${source}: l'email di un utente cancellato scarta solo quella riga`, async () => {
      const { authHeader } = await createAdmin();
      // Utente cancellato (soft-delete): l'import non lo vede ma la sua email
      // occupa ancora il vincolo unico.
      const ghost = await createUser({ email: 'ghost@x.test', role: 'studente' });
      await ghost.destroy();
      // Utente già collegato da aggiornare.
      const linked = await createUser({
        email: 'linked@x.test',
        firstName: 'Old',
        lastName: 'Name',
        role: 'studente',
        matricola: 'M100',
        externalSource: source,
        externalId: 'M100',
      });

      const res = await previewAndApply(
        source,
        authHeader,
        await xlsx([
          ['Matricola', 'Cognome', 'Nome', 'Email', 'Ruolo'],
          ['M002', 'Bianchi', 'Anna', 'anna@x.test', 'studente'],
          ['M001', 'Fantasma', 'Riga', 'ghost@x.test', 'studente'],
          ['M100', 'Nuovo', 'Old', 'linked@x.test', 'studente'],
          ['M003', 'Verdi', 'Carla', 'carla@x.test', 'studente'],
        ]),
      );

      expect(res.status).toBe(201);
      // Ciò che la risposta dichiara esiste davvero (prima: Anna «creata»
      // nella risposta e nel run, ma assente dal database).
      for (const id of res.body.createdUserIds) expect(await User.findByPk(id)).not.toBeNull();
      expect(res.body.status).toBe('partial');
      expect(res.body.summary).toMatchObject({ created: 2, updated: 1, errors: 1 });
      const created = await User.findAll({ where: { matricola: ['M002', 'M003'] } });
      expect(created.map((u) => u.email).sort()).toEqual(['anna@x.test', 'carla@x.test']);
      expect(res.body.createdUserIds.sort()).toEqual(created.map((u) => u.id).sort());
      expect(await User.count({ where: { matricola: 'M001' }, paranoid: false })).toBe(0);
      expect((await User.findByPk(linked.id)).lastName).toBe('Nuovo');
      expect(res.body.rowErrors).toEqual([
        expect.objectContaining({ kind: 'create', matricola: 'M001', email: 'ghost@x.test' }),
      ]);

      const run = await IntegrationSyncRun.findByPk(res.body.runId);
      expect(run).toMatchObject({ status: 'partial', created: 2, updated: 1, errors: 1 });
      expect(run.diffSnapshot.toCreate.map((e) => e.matricola).sort()).toEqual(['M002', 'M003']);
    });
  }

  it("se tutte le righe falliscono il run è 'failed' e nessun utente risulta creato", async () => {
    const { authHeader } = await createAdmin();
    const ghost = await createUser({ email: 'ghost@x.test', role: 'studente' });
    await ghost.destroy();

    const res = await previewAndApply(
      'isidata',
      authHeader,
      await xlsx([
        ['Matricola', 'Cognome', 'Nome', 'Email', 'Ruolo'],
        ['M001', 'Fantasma', 'Riga', 'ghost@x.test', 'studente'],
      ]),
    );
    expect(res.status).toBe(201);
    expect(res.body.status).toBe('failed');
    expect(res.body.summary).toMatchObject({ created: 0, errors: 1 });
    expect(res.body.createdUserIds).toEqual([]);
  });
});
