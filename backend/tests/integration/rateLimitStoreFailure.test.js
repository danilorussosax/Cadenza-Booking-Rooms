'use strict';

/**
 * Regressione: se l'archivio del rate limit fallisce, le richieste passano
 * (passOnStoreError) invece di rispondere 500 su tutte le /api.
 */
const express = require('express');
const request = require('supertest');
const rateLimit = require('express-rate-limit');
const { _internal } = require('../../middleware/rateLimit');

const brokenStore = {
  init() {},
  async increment() {
    throw new Error('database irraggiungibile');
  },
  async decrement() {},
  async resetKey() {},
};

it('archivio del rate limit in errore: la richiesta passa', async () => {
  const app = express();
  app.use(rateLimit({ ..._internal.baseOptions, windowMs: 60_000, limit: 5, store: brokenStore }));
  app.get('/api/x', (_req, res) => res.json({ ok: true }));
  const r = await request(app).get('/api/x');
  expect(r.status).toBe(200);
  expect(r.body).toEqual({ ok: true });
});
