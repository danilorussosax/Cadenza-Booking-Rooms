'use strict';

/**
 * Anti-lockout: l'istituto non deve mai restare senza un amministratore
 * attivo e approvato.
 *
 * Conteggio e modifica devono stare nella STESSA transazione, serializzata da
 * un advisory lock: altrimenti due richieste concorrenti che tolgono un admin
 * ciascuna contano entrambe "c'è ancora un altro admin" e passano entrambe.
 * Con il lock la seconda attende il commit della prima e ne vede l'effetto.
 */
const { Op } = require('sequelize');
const { sequelize, User } = require('../models');
const { domainError } = require('../lib/domainError');

const ACTIVE_ADMIN = { role: 'admin', isActive: true, status: 'approved' };

/** Serializza le operazioni che possono togliere un admin (no-op su SQLite). */
async function lockAdmins(transaction) {
  if (sequelize.getDialect() !== 'postgres') return; // SQLite: un solo scrittore
  await sequelize.query("SELECT pg_advisory_xact_lock(hashtext('cadenza:admin-lockout'))", {
    transaction,
  });
}

/** Vero se `updates` toglierebbe a `target` lo stato di admin attivo. */
function wouldStripAdmin(target, updates) {
  return (
    target.role === 'admin' &&
    ((updates.role !== undefined && updates.role !== 'admin') ||
      updates.isActive === false ||
      updates.status === 'rejected')
  );
}

/**
 * Lancia LAST_ADMIN_LOCKOUT (409) se `updates` toglierebbe l'ultimo admin.
 * Va chiamata dopo lockAdmins(transaction), nella stessa transazione.
 */
async function assertNotLastAdmin(target, updates, transaction) {
  if (!wouldStripAdmin(target, updates)) return;
  const others = await User.count({
    where: { ...ACTIVE_ADMIN, id: { [Op.ne]: target.id } },
    transaction,
  });
  if (others === 0) {
    throw domainError(
      'LAST_ADMIN_LOCKOUT',
      "Operazione bloccata: questo è l'ultimo amministratore attivo. " +
        'Promuovi prima un altro utente ad admin.',
      { status: 409 },
    );
  }
}

/** Come assertNotLastAdmin, per la cancellazione in blocco di `ids`. */
async function assertSelectionKeepsAdmin(ids, transaction) {
  const inSelection = await User.count({
    where: { ...ACTIVE_ADMIN, id: { [Op.in]: ids } },
    transaction,
  });
  if (inSelection === 0) return;
  const total = await User.count({ where: ACTIVE_ADMIN, transaction });
  if (total - inSelection < 1) {
    throw domainError(
      'LAST_ADMIN_LOCKOUT',
      "Operazione bloccata: la selezione lascerebbe l'istituto senza amministratori. " +
        'Promuovi prima un altro utente ad admin o rimuovi gli admin dalla selezione.',
      { status: 409 },
    );
  }
}

module.exports = { lockAdmins, wouldStripAdmin, assertNotLastAdmin, assertSelectionKeepsAdmin };
