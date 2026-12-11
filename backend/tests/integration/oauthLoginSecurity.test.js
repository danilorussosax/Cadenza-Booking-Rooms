'use strict';

/**
 * Login OAuth (Google/Microsoft):
 * - parametro `state` legato al browser con un cookie HttpOnly: un callback
 *   avviato altrove (login CSRF) viene rifiutato prima di scambiare il code;
 * - chi ha attivato la 2FA la completa anche dopo OAuth (prima il callback
 *   emetteva subito il token di sessione).
 */
const request = require('supertest');
const passport = require('../../config/passport');
const { Strategy } = require('passport');
const { initOAuthStrategies } = require('../../config/passport');
const emailService = require('../../services/emailService');
const twoFa = require('../../services/twoFa');
const { buildApp } = require('../../app');
const { User } = require('../../models');
const {
  findOrCreateOAuthUser,
  isMultiTenantAuthority,
  OAuthEmailUntrustedError,
} = require('../../services/users/findOrCreate');
const { createUser } = require('../factories');

const app = buildApp({ serveFrontend: false });
const STATE_COOKIE = 'cadenza_oauth_state_google';

/** Strategia finta: il provider "restituisce" sempre l'utente indicato. */
class FakeOAuth extends Strategy {
  constructor(user) {
    super();
    this.name = 'google';
    this.user = user;
  }
  authenticate() {
    this.success(this.user);
  }
}

function hashParams(location) {
  return new URLSearchParams(location.split('#')[1] ?? '');
}

describe('login OAuth: parametro state', () => {
  const saved = {};
  beforeAll(async () => {
    await globalThis.resetDatabase();
    for (const k of ['GOOGLE_CLIENT_ID', 'GOOGLE_CLIENT_SECRET']) saved[k] = process.env[k];
    process.env.GOOGLE_CLIENT_ID = 'client-di-test';
    process.env.GOOGLE_CLIENT_SECRET = 'segreto-di-test';
    const status = await initOAuthStrategies();
    expect(status.google).toBe(true);
  });
  afterAll(() => {
    for (const [k, v] of Object.entries(saved)) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
    passport.unuse('google');
  });

  it("l'avvio manda al provider uno state legato a un cookie HttpOnly", async () => {
    const r = await request(app).get('/api/auth/google');
    expect(r.status).toBe(302);
    const state = new URL(r.headers.location).searchParams.get('state');
    expect(state).toMatch(/^[A-Za-z0-9_-]{32}$/);
    const cookie = (r.headers['set-cookie'] ?? []).find((c) => c.startsWith(`${STATE_COOKIE}=`));
    expect(cookie).toContain(`${STATE_COOKIE}=${state}`);
    expect(cookie).toMatch(/HttpOnly/i);
    expect(cookie).toMatch(/SameSite=Lax/i);
    expect(cookie).toMatch(/Path=\/api\/auth/);
  });

  it('un callback senza il cookie del browser che ha avviato il login è rifiutato', async () => {
    const r = await request(app).get('/api/auth/google/callback?code=code-altrui&state=qualunque');
    expect(r.status).toBe(302);
    expect(r.headers.location).toMatch(/\/login\?error=oauth_failed$/);
  });

  it('un callback con uno state diverso da quello del cookie è rifiutato', async () => {
    const r = await request(app)
      .get('/api/auth/google/callback?code=code-altrui&state=state-sbagliato')
      .set('Cookie', `${STATE_COOKIE}=state-del-browser`);
    expect(r.status).toBe(302);
    expect(r.headers.location).toMatch(/\/login\?error=oauth_failed$/);
    // Monouso: il cookie viene cancellato anche quando la verifica fallisce.
    expect((r.headers['set-cookie'] ?? []).join(';')).toMatch(
      new RegExp(`${STATE_COOKIE}=;.*Expires=Thu, 01 Jan 1970`),
    );
  });
});

describe('login OAuth: 2FA', () => {
  let sendSpy;
  beforeEach(async () => {
    await globalThis.resetDatabase();
    sendSpy = vi.spyOn(emailService, 'sendSecurityEmail').mockResolvedValue({ ok: true });
  });
  afterEach(() => {
    sendSpy.mockRestore();
    passport.unuse('google');
  });

  it('senza 2FA la sessione parte subito', async () => {
    const user = await createUser({ role: 'docente', status: 'approved' });
    passport.use(new FakeOAuth(user));
    const r = await request(app).get('/api/auth/google/callback');
    expect(r.status).toBe(302);
    const p = hashParams(r.headers.location);
    expect(p.get('token')).toBeTruthy();
    expect(p.get('twoFa')).toBeNull();
    expect(sendSpy).not.toHaveBeenCalled();
  });

  it('con la 2FA attiva serve il codice: niente token di sessione dal callback', async () => {
    const user = await createUser({
      role: 'docente',
      status: 'approved',
      twoFaEnabled: true,
      twoFaActivatedAt: new Date(),
    });
    passport.use(new FakeOAuth(user));
    const r = await request(app).get('/api/auth/google/callback');
    expect(r.status).toBe(302);
    expect(r.headers.location).toContain('/oauth-callback.html#');
    const p = hashParams(r.headers.location);
    expect(p.get('token')).toBeNull();
    expect(p.get('twoFa')).toBe('1');
    expect(p.get('sentTo')).toBe(twoFa.maskEmail(user.email));
    expect(Number(p.get('expiresInMinutes'))).toBeGreaterThan(0);

    // Il tempToken pre-2FA non vale come sessione…
    const tempToken = p.get('tempToken');
    const me = await request(app).get('/api/auth/me').set('Authorization', `Bearer ${tempToken}`);
    expect(me.status).toBe(401);

    // …e con il codice ricevuto per email si completa il login.
    expect(sendSpy).toHaveBeenCalledTimes(1);
    const code = /\b(\d{6})\b/.exec(sendSpy.mock.calls[0][0].html)?.[1];
    expect(code).toBeTruthy();
    const v = await request(app).post('/api/auth/2fa/verify').send({ tempToken, code });
    expect(v.status).toBe(200);
    expect(v.body.token).toBeTruthy();
    expect(v.body.user.id).toBe(user.id);
  });

  it('se la mail del codice non parte, nessun tempToken: si torna al login', async () => {
    sendSpy.mockResolvedValue({ ok: false, error: 'smtp giù' });
    const user = await createUser({
      role: 'docente',
      status: 'approved',
      twoFaEnabled: true,
      twoFaActivatedAt: new Date(),
    });
    passport.use(new FakeOAuth(user));
    const r = await request(app).get('/api/auth/google/callback');
    expect(r.status).toBe(302);
    expect(r.headers.location).toMatch(/\/login\?error=twofa_send_failed$/);
  });
});

describe('login OAuth: email non affidabile (nOAuth)', () => {
  beforeEach(async () => {
    await globalThis.resetDatabase();
  });
  afterEach(() => {
    passport.unuse('google');
  });

  it('authority Microsoft multi-tenant: solo i tenant specifici sono affidabili', () => {
    for (const t of ['common', 'organizations', 'consumers', ' Common ', undefined, null]) {
      expect(isMultiTenantAuthority(t)).toBe(true);
    }
    for (const t of ['0f6b1c2d-3e4f-4a5b-8c9d-0e1f2a3b4c5d', 'conservatorio.onmicrosoft.com']) {
      expect(isMultiTenantAuthority(t)).toBe(false);
    }
  });

  it('email non affidabile: non collega un account esistente', async () => {
    const victim = await createUser({ email: 'vittima@conservatorio.it', role: 'docente' });
    await expect(
      findOrCreateOAuthUser({
        provider: 'microsoft',
        providerUserId: 'oid-di-un-altro-tenant',
        email: 'vittima@conservatorio.it',
        allowedDomains: [],
        emailTrusted: false,
      }),
    ).rejects.toBeInstanceOf(OAuthEmailUntrustedError);
    await victim.reload();
    expect(victim.microsoftId).toBeNull();
  });

  it('email non affidabile: non crea un account nuovo', async () => {
    await expect(
      findOrCreateOAuthUser({
        provider: 'microsoft',
        providerUserId: 'oid-nuovo',
        email: 'nuovo@conservatorio.it',
        allowedDomains: [],
        emailTrusted: false,
      }),
    ).rejects.toBeInstanceOf(OAuthEmailUntrustedError);
    expect(await User.count({ where: { email: 'nuovo@conservatorio.it' } })).toBe(0);
  });

  it('email non affidabile: un account già collegato al suo ID entra', async () => {
    const linked = await createUser({ email: 'collegato@conservatorio.it', microsoftId: 'oid-1' });
    const user = await findOrCreateOAuthUser({
      provider: 'microsoft',
      providerUserId: 'oid-1',
      email: 'altra-email@altrove.it',
      allowedDomains: [],
      emailTrusted: false,
    });
    expect(user.id).toBe(linked.id);
  });

  it('il callback porta al login con un motivo dedicato', async () => {
    class Untrusted extends Strategy {
      constructor() {
        super();
        this.name = 'google';
      }
      authenticate() {
        this.error(new OAuthEmailUntrustedError('microsoft'));
      }
    }
    passport.use(new Untrusted());
    const r = await request(app).get('/api/auth/google/callback');
    expect(r.status).toBe(302);
    expect(r.headers.location).toMatch(/\/login\?error=oauth_email_untrusted$/);
  });
});
