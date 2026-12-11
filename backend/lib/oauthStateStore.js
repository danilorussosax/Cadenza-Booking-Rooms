'use strict';

// Archivio del parametro `state` OAuth per passport-oauth2 senza sessioni.
//
// Senza `state` (NullStore, il default di passport con `session: false`) il
// callback accetta qualunque `code`: un sito esterno può far completare al
// browser della vittima un login con l'account dell'attaccante (login CSRF).
// Qui lo `state` è un valore casuale salvato in un cookie HttpOnly del
// browser che ha avviato il login e confrontato al ritorno dal provider: un
// callback avviato altrove non ha il cookie e viene rifiutato.

const crypto = require('crypto');

const MAX_AGE_MS = 10 * 60 * 1000;
const COOKIE_PATH = '/api/auth';

function readCookie(req, name) {
  const header = req.headers?.cookie;
  if (!header) return null;
  for (const part of header.split(';')) {
    const eq = part.indexOf('=');
    if (eq === -1) continue;
    if (part.slice(0, eq).trim() === name) {
      try {
        return decodeURIComponent(part.slice(eq + 1).trim());
      } catch {
        return null;
      }
    }
  }
  return null;
}

function sameString(a, b) {
  const x = Buffer.from(String(a));
  const y = Buffer.from(String(b));
  return x.length === y.length && crypto.timingSafeEqual(x, y);
}

class CookieStateStore {
  /** @param {string} provider es. 'google' | 'microsoft' (un cookie per provider) */
  constructor(provider) {
    this.cookieName = `cadenza_oauth_state_${provider}`;
  }

  cookieOptions() {
    return {
      httpOnly: true,
      // Lax: il ritorno dal provider è una navigazione top-level GET, che
      // porta il cookie; le richieste incrociate in background no.
      sameSite: 'lax',
      secure: process.env.NODE_ENV === 'production',
      path: COOKIE_PATH,
    };
  }

  // Arity 2: passport chiama store(req, callback).
  store(req, callback) {
    const state = crypto.randomBytes(24).toString('base64url');
    req.res.cookie(this.cookieName, state, { ...this.cookieOptions(), maxAge: MAX_AGE_MS });
    callback(null, state);
  }

  // Arity 3: passport chiama verify(req, providedState, callback).
  verify(req, providedState, callback) {
    const expected = readCookie(req, this.cookieName);
    // Monouso: il cookie si cancella sia in caso di successo sia di errore.
    req.res.clearCookie(this.cookieName, this.cookieOptions());
    if (!expected || !providedState || !sameString(expected, providedState)) {
      return callback(null, false, { message: 'Stato della richiesta OAuth non valido' });
    }
    return callback(null, true);
  }
}

module.exports = { CookieStateStore, readCookie };
