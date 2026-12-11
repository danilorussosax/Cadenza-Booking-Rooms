'use strict';

/**
 * Attesa del lavoro fire-and-forget che la 1.x fa dopo aver risposto, per i
 * server dei confronti (testdata/server1x.js di questo pacchetto e degli
 * altri): senza, il database letto subito dopo la risposta può non avere
 * ancora le scritture e il confronto fallisce a caso sotto carico.
 *
 * - righe del middleware di audit, scritte sull'evento "finish" (con
 *   NODE_ENV=test raccolte in global.__pendingAuditWrites);
 * - promozione della lista d'attesa dopo un annullo
 *   (dispatchWaitlistNotification in models/index.js, lanciata in
 *   afterCommit e non attesa dalla rotta), che legge notifyNextOnSlot
 *   dall'export del modulo a ogni chiamata.
 *
 * Uso, dopo sequelize.authenticate() e prima di buildApp:
 *
 *   const idle = require('…/configkit/confronto/testdata/idle1x.js')(backend);
 *   outer.get('/__confronto/idle', idle);
 */

const path = require('node:path');

module.exports = function installIdle(backend) {
  const background = new Set();
  const waitlist = require(path.join(backend, 'services/waitlistService'));
  const notifyNextOnSlot = waitlist.notifyNextOnSlot;
  waitlist.notifyNextOnSlot = (...args) => {
    const p = notifyNextOnSlot(...args);
    background.add(p);
    p.then(
      () => background.delete(p),
      () => background.delete(p),
    );
    return p;
  };
  return async function idle(_req, res) {
    const pending = () => [...(global.__pendingAuditWrites || []), ...background];
    for (let p = pending(); p.length > 0; p = pending()) {
      await Promise.allSettled(p);
    }
    res.json({ ok: true });
  };
};
