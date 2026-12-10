'use strict';

// Lato 1.x del confronto (TestIntegrazioneConfronto1x*): esegue la
// validateBooking e la findAlternatives vere della 1.x sul database tenant
// creato dal test Go e stampa i risultati in JSON.
//
//   node confronto1x.js <radice del repo>   < casi.json   > risultati.json
//
// L'ambiente (DB_DIALECT=postgres, DB_HOST, DB_PORT, DB_NAME, DB_USER,
// INSTITUTION_TZ, TZ) lo imposta il test. Non avvia server né scheduler:
// carica solo i modelli e i servizi.
//
// Ingresso: { mode: 'validate'|'suggest', batches: [{ cache: bool, cases: [caso] }] }
// caso: { now, user: {id, role, courseId}, roomId, start, end, type,
//         ignoreBookingId, bypassQuotas, bypassAdvance, bypassPastDates, bypassDuration }
// Uscita: un array per lotto, con per ogni caso
//   validate → { issues: [{message, code}] } | { error }
//   suggest  → { suggestions: [{roomId, startTime, endTime, reason}] } | { error }

const path = require('path');

const root = process.argv[2];
const req = (p) => require(path.join(root, 'backend', p));

async function main() {
  const input = JSON.parse(require('fs').readFileSync(0, 'utf8'));
  const institutionTime = req('lib/institutionTime');
  const { validateBooking, createValidationCache } = req('services/bookingValidator');
  const { findAlternatives } = req('services/bookingSuggestions');
  const { sequelize } = req('models');

  const out = [];
  try {
    for (const batch of input.batches) {
      const cache = batch.cache ? createValidationCache() : null;
      const results = [];
      for (const c of batch.cases) {
        institutionTime.setClock(new Date(c.now));
        try {
          if (input.mode === 'suggest') {
            const s = await findAlternatives({
              roomId: c.roomId,
              startTime: new Date(c.start),
              endTime: new Date(c.end),
              type: c.type,
              user: c.user,
            });
            results.push({ suggestions: s });
          } else {
            const r = await validateBooking({
              user: c.user,
              roomId: c.roomId,
              startTime: new Date(c.start),
              endTime: new Date(c.end),
              type: c.type,
              ignoreBookingId: c.ignoreBookingId,
              bypassQuotas: c.bypassQuotas,
              bypassAdvance: c.bypassAdvance,
              bypassPastDates: c.bypassPastDates,
              bypassDuration: c.bypassDuration,
              cache,
            });
            results.push({ issues: r.issues });
          }
        } catch (err) {
          results.push({ error: String(err && err.message) });
        }
      }
      out.push(results);
    }
  } finally {
    await sequelize.close();
  }
  process.stdout.write(JSON.stringify(out));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
